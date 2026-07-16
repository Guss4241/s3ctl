package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"

	"s3ctl/internal/driftengine"
	"s3ctl/internal/model"
	"s3ctl/internal/normalize"
	"s3ctl/internal/provider"
)

func parseKind(s string) (model.Kind, error) {
	switch s {
	case "policy":
		return model.KindPolicy, nil
	case "cors":
		return model.KindCORS, nil
	default:
		return "", fmt.Errorf("kind invalide: %q (attendu policy|cors)", s)
	}
}

// documentDTO décrit un document (live ou désiré) et sa forme normalisée.
type documentDTO struct {
	Present    bool            `json:"present"`
	Raw        json.RawMessage `json:"raw,omitempty"`
	Normalized string          `json:"normalized,omitempty"`
}

// buildDocDTO normalise (si présent) et construit la réponse.
func buildDocDTO(kind model.Kind, raw []byte, present bool, opts normalize.Options) (documentDTO, error) {
	if !present {
		return documentDTO{Present: false}, nil
	}
	var canon string
	var err error
	switch kind {
	case model.KindPolicy:
		_, canon, err = normalize.Policy(raw, opts)
	case model.KindCORS:
		_, canon, err = normalize.CORS(raw, opts)
	}
	if err != nil {
		return documentDTO{}, err
	}
	return documentDTO{Present: true, Raw: json.RawMessage(raw), Normalized: canon}, nil
}

// resolveKind valide le kind du path ET son support par le provider.
func (s *Server) resolveKind(w http.ResponseWriter, p provider.Provider, kindStr string) (model.Kind, bool) {
	kind, err := parseKind(kindStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return "", false
	}
	if !provider.SupportsKind(p, kind) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("le backend %q ne gère pas le kind %q", p.Type(), kind))
		return "", false
	}
	return kind, true
}

func (s *Server) handleLive(w http.ResponseWriter, r *http.Request) {
	p, ok := s.providerFor(w, r.PathValue("acct"))
	if !ok {
		return
	}
	kind, ok := s.resolveKind(w, p, r.PathValue("kind"))
	if !ok {
		return
	}
	target := r.PathValue("target")
	raw, present, err := p.Get(r.Context(), target, kind)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	dto, err := buildDocDTO(kind, raw, present, p.NormalizeOptions())
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "normalisation live: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleDesired(w http.ResponseWriter, r *http.Request) {
	p, ok := s.providerFor(w, r.PathValue("acct"))
	if !ok {
		return
	}
	kind, ok := s.resolveKind(w, p, r.PathValue("kind"))
	if !ok {
		return
	}
	target := r.PathValue("target")
	raw, present, err := s.git.ReadDesired(r.PathValue("acct"), p.TargetGroup(), target, kind)
	if err != nil {
		writeError(w, http.StatusBadGateway, "lecture désiré: "+err.Error())
		return
	}
	dto, err := buildDocDTO(kind, raw, present, p.NormalizeOptions())
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "normalisation désiré: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

// handleDrift calcule le drift pour tous les kinds gérés par le provider.
func (s *Server) handleDrift(w http.ResponseWriter, r *http.Request) {
	acct := r.PathValue("acct")
	p, ok := s.providerFor(w, acct)
	if !ok {
		return
	}
	target := r.PathValue("target")
	s.freshenGit(r.Context())
	opts := p.NormalizeOptions()
	result := make(map[string]model.DriftResult, len(p.Kinds()))
	for _, kind := range p.Kinds() {
		live, livePresent, err := p.Get(r.Context(), target, kind)
		if err != nil {
			writeError(w, http.StatusBadGateway, fmt.Sprintf("live %s: %s", kind, err))
			return
		}
		desired, desiredPresent, err := s.git.ReadDesired(acct, p.TargetGroup(), target, kind)
		if err != nil {
			writeError(w, http.StatusBadGateway, fmt.Sprintf("désiré %s: %s", kind, err))
			return
		}
		dr, err := driftengine.Compute(driftengine.Input{
			Account: acct, Target: target, Kind: kind,
			LiveRaw:    nilIfAbsent(live, livePresent),
			DesiredRaw: nilIfAbsent(desired, desiredPresent),
		}, opts)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("drift %s: %s", kind, err))
			return
		}
		result[string(kind)] = dr
	}
	writeJSON(w, http.StatusOK, result)
}

// nilIfAbsent garantit que raw==nil quand le document est absent.
func nilIfAbsent(raw []byte, present bool) []byte {
	if !present {
		return nil
	}
	return raw
}
