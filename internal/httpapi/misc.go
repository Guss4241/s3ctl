package httpapi

import (
	"net/http"
	"strconv"

	"s3ctl/internal/gitsvc"
	"s3ctl/internal/model"
	"s3ctl/internal/provider"
)

type accountDTO struct {
	ID          string   `json:"id"`
	Type        string   `json:"type"`
	Label       string   `json:"label"`       // endpoint (s3) ou serviceName (ovhapi)
	TargetGroup string   `json:"targetGroup"` // "buckets" | "users"
	Kinds       []string `json:"kinds"`       // policy [, cors]
}

func kindsToStrings(kinds []model.Kind) []string {
	out := make([]string, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, string(k))
	}
	return out
}

// handleAccounts liste les comptes configurés (sans aucun secret) + leurs capacités.
func (s *Server) handleAccounts(w http.ResponseWriter, _ *http.Request) {
	out := make([]accountDTO, 0, len(s.cfg.Accounts))
	for _, a := range s.cfg.Accounts {
		p, ok := s.providers.Get(a.ID)
		if !ok {
			continue
		}
		label := a.Endpoint
		if a.EffectiveType() == "ovhapi" {
			label = a.ServiceName
		}
		out = append(out, accountDTO{
			ID:          a.ID,
			Type:        a.EffectiveType(),
			Label:       label,
			TargetGroup: p.TargetGroup(),
			Kinds:       kindsToStrings(p.Kinds()),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleTargets liste les cibles live du compte (buckets ou utilisateurs).
func (s *Server) handleTargets(w http.ResponseWriter, r *http.Request) {
	p, ok := s.providerFor(w, r.PathValue("acct"))
	if !ok {
		return
	}
	targets, err := p.ListTargets(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "ListTargets: "+err.Error())
		return
	}
	if targets == nil {
		targets = []provider.Target{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"targetGroup": p.TargetGroup(),
		"kinds":       kindsToStrings(p.Kinds()),
		"targets":     targets,
	})
}

// handleManaged liste les cibles déclarées dans le dépôt git.
func (s *Server) handleManaged(w http.ResponseWriter, _ *http.Request) {
	managed, err := s.git.ListManaged()
	if err != nil {
		writeError(w, http.StatusBadGateway, "ListManaged: "+err.Error())
		return
	}
	if managed == nil {
		managed = []gitsvc.ManagedTarget{}
	}
	writeJSON(w, http.StatusOK, managed)
}

// handleGitRefresh fait un pull et renvoie le SHA de HEAD.
func (s *Server) handleGitRefresh(w http.ResponseWriter, r *http.Request) {
	if !s.git.Enabled() {
		writeError(w, http.StatusBadRequest, "aucun dépôt git configuré")
		return
	}
	sha, err := s.git.Pull(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "git pull: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"head": sha})
}

// handleAudit renvoie les dernières entrées d'audit.
func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	entries, err := s.audit.Recent(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "audit: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, entries)
}
