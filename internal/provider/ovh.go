package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"

	"s3ctl/internal/model"
	"s3ctl/internal/normalize"
	"s3ctl/internal/ovhapi"
)

const policyScanConcurrency = 8

// ovhProvider adapte l'API OVH : cibles = utilisateurs (par nom lisible),
// kind = policy uniquement. L'API OVH n'expose pas de suppression de policy.
type ovhProvider struct {
	account string
	c       *ovhapi.Client
	opts    normalize.Options

	mu       sync.Mutex
	nameToID map[string]int // nom lisible -> userId
}

func (p *ovhProvider) Type() string                        { return "ovhapi" }
func (p *ovhProvider) Kinds() []model.Kind                 { return []model.Kind{model.KindPolicy} }
func (p *ovhProvider) TargetGroup() string                 { return "users" }
func (p *ovhProvider) SupportsDelete() bool                { return false }
func (p *ovhProvider) NormalizeOptions() normalize.Options { return p.opts }

// humanName choisit un identifiant lisible : la description si présente, sinon
// le username technique.
func humanName(u ovhapi.User) string {
	if u.Description != "" {
		return u.Description
	}
	return u.Username
}

func (p *ovhProvider) ListTargets(ctx context.Context) ([]Target, error) {
	users, err := p.c.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	nameToID := make(map[string]int, len(users))
	seen := make(map[string]int, len(users))
	out := make([]Target, 0, len(users))
	for _, u := range users {
		name := humanName(u)
		// Désambiguïsation en cas de descriptions dupliquées.
		if _, dup := seen[name]; dup {
			name = fmt.Sprintf("%s [%s]", name, u.Username)
		}
		seen[name] = u.ID
		nameToID[name] = u.ID
		out = append(out, Target{ID: fmt.Sprintf("%d", u.ID), Name: name, Description: u.Description})
	}
	p.mu.Lock()
	p.nameToID = nameToID
	p.mu.Unlock()
	return out, nil
}

// resolve traduit un nom lisible en userId, en rafraîchissant le cache si besoin.
func (p *ovhProvider) resolve(ctx context.Context, name string) (int, error) {
	p.mu.Lock()
	id, ok := p.nameToID[name]
	p.mu.Unlock()
	if ok {
		return id, nil
	}
	if _, err := p.ListTargets(ctx); err != nil { // rafraîchit le cache
		return 0, err
	}
	p.mu.Lock()
	id, ok = p.nameToID[name]
	p.mu.Unlock()
	if !ok {
		return 0, fmt.Errorf("ovhapi: utilisateur introuvable: %q", name)
	}
	return id, nil
}

func (p *ovhProvider) Get(ctx context.Context, target string, kind model.Kind) ([]byte, bool, error) {
	if kind != model.KindPolicy {
		return nil, false, fmt.Errorf("ovhapi: kind non supporté: %s", kind)
	}
	id, err := p.resolve(ctx, target)
	if err != nil {
		return nil, false, err
	}
	return p.c.GetUserPolicy(ctx, id)
}

func (p *ovhProvider) Put(ctx context.Context, target string, kind model.Kind, doc []byte) error {
	if kind != model.KindPolicy {
		return fmt.Errorf("ovhapi: kind non supporté: %s", kind)
	}
	id, err := p.resolve(ctx, target)
	if err != nil {
		return err
	}
	return p.c.PutUserPolicy(ctx, id, doc)
}

func (p *ovhProvider) Delete(ctx context.Context, target string, kind model.Kind) error {
	return fmt.Errorf("ovhapi: la suppression de policy n'est pas supportée par l'API OVH")
}

// userPol : policy parsée d'un utilisateur.
type userPol struct {
	name    string
	present bool
	pol     model.Policy
}

// allUserPolicies lit et parse les policies de tous les users (parallèle borné).
func (p *ovhProvider) allUserPolicies(ctx context.Context) ([]userPol, error) {
	users, err := p.c.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]userPol, len(users))
	sem := make(chan struct{}, policyScanConcurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	for i, u := range users {
		wg.Add(1)
		go func(i int, u ovhapi.User) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			raw, present, err := p.c.GetUserPolicy(ctx, u.ID)
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
				return
			}
			up := userPol{name: humanName(u), present: present}
			if present {
				_ = json.Unmarshal(raw, &up.pol)
			}
			out[i] = up
		}(i, u)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// Buckets : union des buckets réels du projet (API OVH) et de ceux référencés
// dans les policies des users. Les deux scans tournent en parallèle.
func (p *ovhProvider) Buckets(ctx context.Context) ([]Bucket, error) {
	var real []ovhapi.Bucket
	var pols []userPol
	var e1, e2 error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); real, e1 = p.c.ListBuckets(ctx) }()
	go func() { defer wg.Done(); pols, e2 = p.allUserPolicies(ctx) }()
	wg.Wait()
	if e1 != nil {
		return nil, e1
	}

	ref := map[string]bool{}
	if e2 == nil { // dégradation gracieuse : si le scan échoue, on garde les buckets réels
		for _, up := range pols {
			if !up.present {
				continue
			}
			for _, st := range up.pol.Statement {
				for _, res := range st.Resource {
					if b := bucketOfARN(res); b != "" {
						ref[b] = true
					}
				}
			}
		}
	}

	m := map[string]*Bucket{}
	for _, b := range real {
		m[b.Name] = &Bucket{Name: b.Name, Region: b.Region, Real: true, Referenced: ref[b.Name]}
	}
	for name := range ref {
		if _, ok := m[name]; !ok {
			m[name] = &Bucket{Name: name, Referenced: true}
		}
	}
	out := make([]Bucket, 0, len(m))
	for _, b := range m {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// BucketAccess : parcourt les policies des users et renvoie qui accède au bucket.
func (p *ovhProvider) BucketAccess(ctx context.Context, bucket string) ([]AccessEntry, error) {
	pols, err := p.allUserPolicies(ctx)
	if err != nil {
		return nil, err
	}
	var entries []AccessEntry
	for _, up := range pols {
		if !up.present {
			continue
		}
		for _, st := range up.pol.Statement {
			if !statementRefsBucket(st, bucket) {
				continue
			}
			entries = append(entries, AccessEntry{
				Principal: up.name, Effect: st.Effect, Actions: []string(st.Action), Sid: st.Sid,
			})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Principal < entries[j].Principal })
	return entries, nil
}
