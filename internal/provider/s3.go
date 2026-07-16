package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"s3ctl/internal/model"
	"s3ctl/internal/normalize"
	"s3ctl/internal/s3svc"
)

// s3Provider adapte s3svc.Service : cibles = buckets, kinds = policy + cors.
type s3Provider struct {
	account string
	svc     *s3svc.Service
	opts    normalize.Options
}

func (p *s3Provider) Type() string                        { return "s3" }
func (p *s3Provider) Kinds() []model.Kind                 { return []model.Kind{model.KindPolicy, model.KindCORS} }
func (p *s3Provider) TargetGroup() string                 { return "buckets" }
func (p *s3Provider) SupportsDelete() bool                { return true }
func (p *s3Provider) NormalizeOptions() normalize.Options { return p.opts }

func (p *s3Provider) ListTargets(ctx context.Context) ([]Target, error) {
	names, err := p.svc.ListBuckets(ctx, p.account)
	if err != nil {
		return nil, err
	}
	out := make([]Target, 0, len(names))
	for _, n := range names {
		out = append(out, Target{ID: n, Name: n})
	}
	return out, nil
}

func (p *s3Provider) Get(ctx context.Context, target string, kind model.Kind) ([]byte, bool, error) {
	switch kind {
	case model.KindPolicy:
		return p.svc.GetPolicy(ctx, p.account, target)
	case model.KindCORS:
		return p.svc.GetCORS(ctx, p.account, target)
	default:
		return nil, false, fmt.Errorf("s3: kind non supporté: %s", kind)
	}
}

func (p *s3Provider) Put(ctx context.Context, target string, kind model.Kind, doc []byte) error {
	switch kind {
	case model.KindPolicy:
		return p.svc.PutPolicy(ctx, p.account, target, doc)
	case model.KindCORS:
		return p.svc.PutCORS(ctx, p.account, target, doc)
	default:
		return fmt.Errorf("s3: kind non supporté: %s", kind)
	}
}

func (p *s3Provider) Delete(ctx context.Context, target string, kind model.Kind) error {
	switch kind {
	case model.KindPolicy:
		return p.svc.DeletePolicy(ctx, p.account, target)
	case model.KindCORS:
		return p.svc.DeleteCORS(ctx, p.account, target)
	default:
		return fmt.Errorf("s3: kind non supporté: %s", kind)
	}
}

// Buckets : pour s3, les buckets sont les cibles réelles listées.
func (p *s3Provider) Buckets(ctx context.Context) ([]Bucket, error) {
	names, err := p.svc.ListBuckets(ctx, p.account)
	if err != nil {
		return nil, err
	}
	out := make([]Bucket, 0, len(names))
	for _, n := range names {
		out = append(out, Bucket{Name: n, Real: true})
	}
	return out, nil
}

// BucketAccess : pour s3, les accès viennent de la bucket policy elle-même.
func (p *s3Provider) BucketAccess(ctx context.Context, bucket string) ([]AccessEntry, error) {
	raw, present, err := p.svc.GetPolicy(ctx, p.account, bucket)
	if err != nil {
		return nil, err
	}
	if !present {
		return nil, nil
	}
	var pol model.Policy
	if err := json.Unmarshal(raw, &pol); err != nil {
		return nil, fmt.Errorf("s3: parse bucket policy: %w", err)
	}
	var entries []AccessEntry
	for _, st := range pol.Statement {
		if !statementRefsBucket(st, bucket) {
			continue
		}
		for _, pr := range principalStrings(st.Principal) {
			entries = append(entries, AccessEntry{Principal: pr, Effect: st.Effect, Actions: []string(st.Action), Sid: st.Sid})
		}
	}
	return entries, nil
}
