package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type gitSaveRequest struct {
	Kind     string          `json:"kind"`
	Source   string          `json:"source"` // "live" | "inline"
	Document json.RawMessage `json:"document,omitempty"`
	Branch   string          `json:"branch,omitempty"`
	Message  string          `json:"message,omitempty"`
	OpenPR   bool            `json:"openPR,omitempty"`
	PRTitle  string          `json:"prTitle,omitempty"`
	PRBody   string          `json:"prBody,omitempty"`
}

// handleGitSave écrit l'état (live ou édité) dans le dépôt git : commit sur une
// branche dédiée, puis push + PR best-effort.
func (s *Server) handleGitSave(w http.ResponseWriter, r *http.Request) {
	if !s.git.Enabled() {
		writeError(w, http.StatusBadRequest, "aucun dépôt git configuré")
		return
	}
	acct := r.PathValue("acct")
	target := r.PathValue("target")
	p, ok := s.providerFor(w, acct)
	if !ok {
		return
	}
	var req gitSaveRequest
	if !readJSON(w, r, &req) {
		return
	}
	kind, ok := s.resolveKind(w, p, req.Kind)
	if !ok {
		return
	}

	// Résolution du document à enregistrer.
	var doc []byte
	switch req.Source {
	case "live":
		raw, present, err := p.Get(r.Context(), target, kind)
		if err != nil {
			writeError(w, http.StatusBadGateway, "live: "+err.Error())
			return
		}
		if !present {
			writeError(w, http.StatusBadRequest, "aucun document live à enregistrer")
			return
		}
		doc = raw
	case "inline":
		if len(req.Document) == 0 {
			writeError(w, http.StatusBadRequest, "document requis pour source=inline")
			return
		}
		doc = []byte(req.Document)
	default:
		writeError(w, http.StatusBadRequest, "source invalide: attendu live|inline")
		return
	}

	// Valide que le document parse (évite d'écrire du JSON invalide dans git).
	if _, err := normalizeDoc(kind, doc, p.NormalizeOptions()); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "document invalide: "+err.Error())
		return
	}

	branch := req.Branch
	if branch == "" {
		branch = defaultBranchName(acct, p.TargetGroup(), target, string(kind), s.now())
	}

	res, err := s.git.SaveDesired(r.Context(), acct, p.TargetGroup(), target, kind, doc, branch, req.Message, req.OpenPR, req.PRTitle, req.PRBody)
	if err != nil {
		writeError(w, http.StatusBadGateway, "git save: "+err.Error())
		return
	}
	s.record(actorOf(r), acct, target, kind, "git-save", "", "", "git:"+res.Branch, res.PRURL != "", nil)
	writeJSON(w, http.StatusOK, res)
}

// slug rend une chaîne sûre pour un nom de branche/segment.
func slug(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// defaultBranchName construit un nom de branche déterministe et sûr.
func defaultBranchName(acct, group, target, kind string, now time.Time) string {
	return fmt.Sprintf("s3ctl/%s-%s-%s-%s-%d", slug(acct), slug(group), slug(target), slug(kind), now.Unix())
}
