package httpapi

import (
	"context"
	"net/http"
	"sort"
	"sync"

	"s3ctl/internal/driftengine"
	"s3ctl/internal/model"
	"s3ctl/internal/provider"
)

const overviewConcurrency = 8

// overviewItem résume l'état de sync d'une cible (par kind).
type overviewItem struct {
	Target      string            `json:"target"`
	Description string            `json:"description,omitempty"`
	Sync        map[string]string `json:"sync"` // kind -> DriftStatus
}

// driftStatus calcule le statut de drift pour un (target, kind) donné.
func (s *Server) driftStatus(ctx context.Context, p provider.Provider, acct, target string, kind model.Kind) (model.DriftStatus, error) {
	live, livePresent, err := p.Get(ctx, target, kind)
	if err != nil {
		return "", err
	}
	desired, desiredPresent, err := s.git.ReadDesired(acct, p.TargetGroup(), target, kind)
	if err != nil {
		return "", err
	}
	dr, err := driftengine.Compute(driftengine.Input{
		Account: acct, Target: target, Kind: kind,
		LiveRaw:    nilIfAbsent(live, livePresent),
		DesiredRaw: nilIfAbsent(desired, desiredPresent),
	}, p.NormalizeOptions())
	if err != nil {
		return "", err
	}
	return dr.Status, nil
}

// handleOverview renvoie, pour chaque cible du compte, l'état de sync par kind.
// Les cibles sont traitées en parallèle (borné) car chaque calcul fait un appel
// live + une lecture git.
func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	acct := r.PathValue("acct")
	p, ok := s.providerFor(w, acct)
	if !ok {
		return
	}
	targets, err := p.ListTargets(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "ListTargets: "+err.Error())
		return
	}
	s.freshenGit(r.Context())

	items := make([]overviewItem, len(targets))
	sem := make(chan struct{}, overviewConcurrency)
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func(i int, t provider.Target) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			item := overviewItem{Target: t.Name, Description: t.Description, Sync: map[string]string{}}
			for _, kind := range p.Kinds() {
				status, err := s.driftStatus(r.Context(), p, acct, t.Name, kind)
				if err != nil {
					item.Sync[string(kind)] = "error"
					continue
				}
				item.Sync[string(kind)] = string(status)
			}
			items[i] = item
		}(i, t)
	}
	wg.Wait()

	sort.Slice(items, func(i, j int) bool { return items[i].Target < items[j].Target })
	writeJSON(w, http.StatusOK, map[string]any{
		"targetGroup": p.TargetGroup(),
		"kinds":       kindsToStrings(p.Kinds()),
		"items":       items,
	})
}
