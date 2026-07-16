package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"s3ctl/internal/audit"
	"s3ctl/internal/driftengine"
	"s3ctl/internal/model"
	"s3ctl/internal/normalize"
	"s3ctl/internal/provider"
)

const confirmTTL = 5 * time.Minute

// confirmPayload est le contenu signé d'un confirmToken. Il lie l'action à un
// état précis (candidat + live au moment du preview) et à une échéance.
type confirmPayload struct {
	Account  string `json:"a"`
	Target   string `json:"t"`
	Kind     string `json:"k"`
	Action   string `json:"act"` // "put" | "delete"
	CandHash string `json:"c"`   // hash du candidat normalisé ("" pour delete)
	LiveHash string `json:"l"`   // hash du live normalisé au preview ("" si absent)
	Exp      int64  `json:"e"`
}

func (s *Server) makeConfirmToken(p confirmPayload) string {
	body, _ := json.Marshal(p)
	mac := hmac.New(sha256.New, s.secret)
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))
	return base64.RawURLEncoding.EncodeToString(body) + "." + sig
}

func (s *Server) parseConfirmToken(tok string) (confirmPayload, bool) {
	parts := strings.SplitN(tok, ".", 2)
	if len(parts) != 2 {
		return confirmPayload{}, false
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return confirmPayload{}, false
	}
	mac := hmac.New(sha256.New, s.secret)
	mac.Write(body)
	expSig := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[1]), []byte(expSig)) {
		return confirmPayload{}, false
	}
	var p confirmPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return confirmPayload{}, false
	}
	return p, true
}

func hashCanon(canon string) string {
	h := sha256.Sum256([]byte(canon))
	return hex.EncodeToString(h[:])
}

func normalizeDoc(kind model.Kind, raw []byte, opts normalize.Options) (string, error) {
	switch kind {
	case model.KindPolicy:
		_, c, err := normalize.Policy(raw, opts)
		return c, err
	case model.KindCORS:
		_, c, err := normalize.CORS(raw, opts)
		return c, err
	default:
		return "", fmt.Errorf("kind inconnu")
	}
}

// resolveCandidate charge le document candidat depuis la source (inline ou git).
func (s *Server) resolveCandidate(p provider.Provider, acct, target string, kind model.Kind, source string, doc json.RawMessage) ([]byte, string, error) {
	switch source {
	case "inline":
		if len(doc) == 0 {
			return nil, "", fmt.Errorf("document requis pour source=inline")
		}
		return []byte(doc), "inline", nil
	case "git":
		raw, present, err := s.git.ReadDesired(acct, p.TargetGroup(), target, kind)
		if err != nil {
			return nil, "", err
		}
		if !present {
			return nil, "", fmt.Errorf("aucun document désiré dans git pour %s/%s/%s/%s", acct, p.TargetGroup(), target, kind)
		}
		sha, _ := s.git.Head()
		return raw, "git@" + sha, nil
	default:
		return nil, "", fmt.Errorf("source invalide: %q (attendu git|inline)", source)
	}
}

// --- DTO ---

type previewRequest struct {
	Kind     string          `json:"kind"`
	Action   string          `json:"action"` // "put" (défaut) | "delete"
	Source   string          `json:"source"` // "git" | "inline" (put uniquement)
	Document json.RawMessage `json:"document,omitempty"`
}

type previewResponse struct {
	Drift        model.DriftResult `json:"drift"`
	ConfirmToken string            `json:"confirmToken"`
	ExpiresAt    string            `json:"expiresAt"`
}

type applyRequest struct {
	Kind         string          `json:"kind"`
	Source       string          `json:"source"`
	Document     json.RawMessage `json:"document,omitempty"`
	ConfirmToken string          `json:"confirmToken"`
}

type deleteRequest struct {
	Kind         string `json:"kind"`
	ConfirmToken string `json:"confirmToken"`
}

type applyResponse struct {
	Applied         bool   `json:"applied"`
	ReadBackMatched bool   `json:"readBackMatched"`
	DesiredSource   string `json:"desiredSource,omitempty"`
}

// handleApplyPreview calcule le diff et émet un confirmToken lié à l'état courant.
func (s *Server) handleApplyPreview(w http.ResponseWriter, r *http.Request) {
	acct := r.PathValue("acct")
	target := r.PathValue("target")
	p, ok := s.providerFor(w, acct)
	if !ok {
		return
	}
	var req previewRequest
	if !readJSON(w, r, &req) {
		return
	}
	kind, ok := s.resolveKind(w, p, req.Kind)
	if !ok {
		return
	}
	action := req.Action
	if action == "" {
		action = "put"
	}
	if action == "delete" && !p.SupportsDelete() {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("le backend %q ne supporte pas la suppression", p.Type()))
		return
	}
	opts := p.NormalizeOptions()

	// Live actuel.
	liveRaw, livePresent, err := p.Get(r.Context(), target, kind)
	if err != nil {
		writeError(w, http.StatusBadGateway, "live: "+err.Error())
		return
	}
	var liveCanon string
	if livePresent {
		if liveCanon, err = normalizeDoc(kind, liveRaw, opts); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "normalisation live: "+err.Error())
			return
		}
	}

	// Candidat (absent pour delete).
	var candRaw []byte
	var candPresent bool
	var candCanon, candHash string
	if action == "put" {
		candRaw, _, err = s.resolveCandidate(p, acct, target, kind, req.Source, req.Document)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		candPresent = true
		if candCanon, err = normalizeDoc(kind, candRaw, opts); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "candidat invalide: "+err.Error())
			return
		}
		candHash = hashCanon(candCanon)
	}

	dr, err := driftengine.Compute(driftengine.Input{
		Account: acct, Target: target, Kind: kind,
		LiveRaw:    nilIfAbsent(liveRaw, livePresent),
		DesiredRaw: nilIfAbsent(candRaw, candPresent),
	}, opts)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "drift: "+err.Error())
		return
	}

	exp := s.now().Add(confirmTTL)
	token := s.makeConfirmToken(confirmPayload{
		Account: acct, Target: target, Kind: string(kind), Action: action,
		CandHash: candHash, LiveHash: hashCanon(liveCanon), Exp: exp.Unix(),
	})
	writeJSON(w, http.StatusOK, previewResponse{
		Drift:        dr,
		ConfirmToken: token,
		ExpiresAt:    exp.UTC().Format(time.RFC3339),
	})
}

// verifyConfirm valide le token contre l'état courant. Renvoie (0,"") si OK.
func (s *Server) verifyConfirm(ctx context.Context, p provider.Provider, pay confirmPayload, ok bool, acct, target string, kind model.Kind, action, candHash string, opts normalize.Options) (int, string) {
	if !ok {
		return http.StatusBadRequest, "confirmToken invalide"
	}
	if s.now().Unix() > pay.Exp {
		return http.StatusBadRequest, "confirmToken expiré, relancer un preview"
	}
	if pay.Account != acct || pay.Target != target || pay.Kind != string(kind) || pay.Action != action {
		return http.StatusBadRequest, "confirmToken ne correspond pas à la requête"
	}
	if pay.CandHash != candHash {
		return http.StatusBadRequest, "le document a changé depuis le preview, relancer un preview"
	}
	liveRaw, livePresent, err := p.Get(ctx, target, kind)
	if err != nil {
		return http.StatusBadGateway, "live: " + err.Error()
	}
	var liveCanon string
	if livePresent {
		if liveCanon, err = normalizeDoc(kind, liveRaw, opts); err != nil {
			return http.StatusUnprocessableEntity, "normalisation live: " + err.Error()
		}
	}
	if pay.LiveHash != hashCanon(liveCanon) {
		return http.StatusConflict, "le live a changé depuis le preview, relancer un preview"
	}
	return 0, ""
}

// handleApply applique le candidat après vérification du confirmToken.
func (s *Server) handleApply(w http.ResponseWriter, r *http.Request) {
	acct := r.PathValue("acct")
	target := r.PathValue("target")
	p, ok := s.providerFor(w, acct)
	if !ok {
		return
	}
	var req applyRequest
	if !readJSON(w, r, &req) {
		return
	}
	kind, ok := s.resolveKind(w, p, req.Kind)
	if !ok {
		return
	}
	opts := p.NormalizeOptions()

	candRaw, source, err := s.resolveCandidate(p, acct, target, kind, req.Source, req.Document)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	candCanon, err := normalizeDoc(kind, candRaw, opts)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "candidat invalide: "+err.Error())
		return
	}
	candHash := hashCanon(candCanon)

	pay, valid := s.parseConfirmToken(req.ConfirmToken)
	if code, msg := s.verifyConfirm(r.Context(), p, pay, valid, acct, target, kind, "put", candHash, opts); code != 0 {
		writeError(w, code, msg)
		return
	}

	beforeHash := pay.LiveHash
	actor := actorOf(r)
	if err := p.Put(r.Context(), target, kind, candRaw); err != nil {
		s.record(actor, acct, target, kind, "put", beforeHash, candHash, source, false, err)
		writeError(w, http.StatusBadGateway, "écriture: "+err.Error())
		return
	}

	matched := s.readBack(r.Context(), p, target, kind, candCanon, opts)
	s.record(actor, acct, target, kind, "put", beforeHash, candHash, source, matched, nil)
	writeJSON(w, http.StatusOK, applyResponse{Applied: true, ReadBackMatched: matched, DesiredSource: source})
}

// handleApplyDelete supprime le document après vérification du confirmToken.
func (s *Server) handleApplyDelete(w http.ResponseWriter, r *http.Request) {
	acct := r.PathValue("acct")
	target := r.PathValue("target")
	p, ok := s.providerFor(w, acct)
	if !ok {
		return
	}
	if !p.SupportsDelete() {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("le backend %q ne supporte pas la suppression", p.Type()))
		return
	}
	var req deleteRequest
	if !readJSON(w, r, &req) {
		return
	}
	kind, ok := s.resolveKind(w, p, req.Kind)
	if !ok {
		return
	}
	opts := p.NormalizeOptions()

	pay, valid := s.parseConfirmToken(req.ConfirmToken)
	if code, msg := s.verifyConfirm(r.Context(), p, pay, valid, acct, target, kind, "delete", "", opts); code != 0 {
		writeError(w, code, msg)
		return
	}

	actor := actorOf(r)
	if err := p.Delete(r.Context(), target, kind); err != nil {
		s.record(actor, acct, target, kind, "delete", pay.LiveHash, "", "", false, err)
		writeError(w, http.StatusBadGateway, "suppression: "+err.Error())
		return
	}
	s.record(actor, acct, target, kind, "delete", pay.LiveHash, "", "", true, nil)
	writeJSON(w, http.StatusOK, applyResponse{Applied: true, ReadBackMatched: true})
}

// readBack relit le live et indique s'il correspond au candidat normalisé.
func (s *Server) readBack(ctx context.Context, p provider.Provider, target string, kind model.Kind, candCanon string, opts normalize.Options) bool {
	raw, present, err := p.Get(ctx, target, kind)
	if err != nil || !present {
		return false
	}
	canon, err := normalizeDoc(kind, raw, opts)
	if err != nil {
		return false
	}
	return canon == candCanon
}

// record écrit une entrée d'audit (les erreurs d'audit sont seulement logguées).
func (s *Server) record(actor, acct, target string, kind model.Kind, action, beforeHash, afterHash, source string, matched bool, actionErr error) {
	e := audit.Entry{
		Actor:   actor,
		Account: acct, Target: target, Kind: kind, Action: action,
		BeforeHash: beforeHash, AfterHash: afterHash, DesiredSource: source,
		ReadBackMatched: matched,
	}
	if actionErr != nil {
		e.Result = "error"
		e.Error = actionErr.Error()
	} else {
		e.Result = "ok"
	}
	if err := s.audit.Record(e); err != nil {
		fmt.Printf("httpapi: audit record: %v\n", err)
	}
}
