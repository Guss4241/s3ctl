package httpapi

import (
	"fmt"
	"net/http"

	"s3ctl/internal/gitsvc"
	"s3ctl/internal/model"
)

type saveAllRequest struct {
	Branch  string `json:"branch,omitempty"`
	Message string `json:"message,omitempty"`
	OpenPR  bool   `json:"openPR,omitempty"`
	PRTitle string `json:"prTitle,omitempty"`
	PRBody  string `json:"prBody,omitempty"`
}

// handleGitSaveAll écrit l'état live de TOUTES les cibles du compte dans le
// dépôt, en un seul commit (branche dédiée), puis push + PR best-effort.
func (s *Server) handleGitSaveAll(w http.ResponseWriter, r *http.Request) {
	if !s.git.Enabled() {
		writeError(w, http.StatusBadRequest, "aucun dépôt git configuré")
		return
	}
	acct := r.PathValue("acct")
	p, ok := s.providerFor(w, acct)
	if !ok {
		return
	}
	var req saveAllRequest
	if !readJSON(w, r, &req) {
		return
	}
	targets, err := p.ListTargets(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "ListTargets: "+err.Error())
		return
	}

	var files []gitsvc.DesiredFile
	for _, t := range targets {
		for _, kind := range p.Kinds() {
			raw, present, err := p.Get(r.Context(), t.Name, kind)
			if err != nil {
				writeError(w, http.StatusBadGateway, fmt.Sprintf("live %s/%s: %s", t.Name, kind, err))
				return
			}
			if !present {
				continue
			}
			files = append(files, gitsvc.DesiredFile{
				Account: acct, Group: p.TargetGroup(), Target: t.Name, Kind: kind, Doc: raw,
			})
		}
	}
	if len(files) == 0 {
		writeError(w, http.StatusBadRequest, "aucune policy live à enregistrer")
		return
	}

	branch := req.Branch
	if branch == "" {
		branch = fmt.Sprintf("s3ctl/%s-snapshot-%d", slug(acct), s.now().Unix())
	}
	msg := req.Message
	if msg == "" {
		msg = fmt.Sprintf("s3ctl: snapshot %s (%d documents)", acct, len(files))
	}
	res, err := s.git.SaveMany(r.Context(), files, branch, msg, req.OpenPR, req.PRTitle, req.PRBody)
	if err != nil {
		writeError(w, http.StatusBadGateway, "git save-all: "+err.Error())
		return
	}
	s.record(actorOf(r), acct, fmt.Sprintf("(%d cibles)", len(files)), "", "git-save-all", "", "", "git:"+res.Branch, res.PRURL != "", nil)
	writeJSON(w, http.StatusOK, map[string]any{"saved": len(files), "result": res})
}

type applyAllRequest struct {
	Confirm bool `json:"confirm"`
}

type applyAllItem struct {
	Target string `json:"target"`
	Kind   string `json:"kind"`
	Status string `json:"status"` // "applied" | "skipped" | "error"
	Detail string `json:"detail,omitempty"`
}

// handleApplyAllFromGit applique l'état désiré (git) vers le live pour toutes
// les cibles qui divergent. Nécessite confirm=true (l'UI montre l'aperçu avant).
func (s *Server) handleApplyAllFromGit(w http.ResponseWriter, r *http.Request) {
	acct := r.PathValue("acct")
	p, ok := s.providerFor(w, acct)
	if !ok {
		return
	}
	var req applyAllRequest
	if !readJSON(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "confirmation requise (confirm=true)")
		return
	}
	targets, err := p.ListTargets(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "ListTargets: "+err.Error())
		return
	}

	actor := actorOf(r)
	var results []applyAllItem
	applied := 0
	for _, t := range targets {
		for _, kind := range p.Kinds() {
			desired, present, err := s.git.ReadDesired(acct, p.TargetGroup(), t.Name, kind)
			if err != nil {
				results = append(results, applyAllItem{Target: t.Name, Kind: string(kind), Status: "error", Detail: err.Error()})
				continue
			}
			if !present {
				continue // rien de déclaré : on ne touche pas
			}
			status, err := s.driftStatus(r.Context(), p, acct, t.Name, kind)
			if err != nil {
				results = append(results, applyAllItem{Target: t.Name, Kind: string(kind), Status: "error", Detail: err.Error()})
				continue
			}
			if status == model.StatusInSync {
				results = append(results, applyAllItem{Target: t.Name, Kind: string(kind), Status: "skipped", Detail: "déjà aligné"})
				continue
			}
			if err := p.Put(r.Context(), t.Name, kind, desired); err != nil {
				s.record(actor, acct, t.Name, kind, "put", "", "", "git-bulk", false, err)
				results = append(results, applyAllItem{Target: t.Name, Kind: string(kind), Status: "error", Detail: err.Error()})
				continue
			}
			s.record(actor, acct, t.Name, kind, "put", "", "", "git-bulk", true, nil)
			results = append(results, applyAllItem{Target: t.Name, Kind: string(kind), Status: "applied"})
			applied++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"applied": applied, "results": results})
}
