package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"s3ctl/internal/audit"
	"s3ctl/internal/auth"
	"s3ctl/internal/config"
	"s3ctl/internal/gitsvc"
	"s3ctl/internal/model"
	"s3ctl/internal/normalize"
	"s3ctl/internal/provider"
)

// --- fakes ---

// fakeProvider implémente provider.Provider avec un stockage en mémoire.
type fakeProvider struct {
	policy map[string][]byte
	cors   map[string][]byte
}

func newFakeProvider() *fakeProvider {
	return &fakeProvider{policy: map[string][]byte{}, cors: map[string][]byte{}}
}

func (p *fakeProvider) Type() string                        { return "s3" }
func (p *fakeProvider) Kinds() []model.Kind                 { return []model.Kind{model.KindPolicy, model.KindCORS} }
func (p *fakeProvider) TargetGroup() string                 { return "buckets" }
func (p *fakeProvider) SupportsDelete() bool                { return true }
func (p *fakeProvider) NormalizeOptions() normalize.Options { return normalize.Options{} }
func (p *fakeProvider) ListTargets(_ context.Context) ([]provider.Target, error) {
	return []provider.Target{{ID: "bucket-a", Name: "bucket-a"}}, nil
}
func (p *fakeProvider) store(kind model.Kind) map[string][]byte {
	if kind == model.KindCORS {
		return p.cors
	}
	return p.policy
}
func (p *fakeProvider) Get(_ context.Context, target string, kind model.Kind) ([]byte, bool, error) {
	v, ok := p.store(kind)[target]
	return v, ok, nil
}
func (p *fakeProvider) Put(_ context.Context, target string, kind model.Kind, doc []byte) error {
	p.store(kind)[target] = doc
	return nil
}
func (p *fakeProvider) Delete(_ context.Context, target string, kind model.Kind) error {
	delete(p.store(kind), target)
	return nil
}
func (p *fakeProvider) Buckets(_ context.Context) ([]provider.Bucket, error) {
	return []provider.Bucket{{Name: "bucket-a", Real: true}}, nil
}
func (p *fakeProvider) BucketAccess(_ context.Context, bucket string) ([]provider.AccessEntry, error) {
	return nil, nil
}

type fakeRegistry struct{ p provider.Provider }

func (r fakeRegistry) Get(account string) (provider.Provider, bool) {
	if account != "acct" {
		return nil, false
	}
	return r.p, true
}

type fakeGit struct {
	desired map[string][]byte // "acct/group/target/kind"
}

func (g *fakeGit) Enabled() bool                          { return true }
func (g *fakeGit) Pull(_ context.Context) (string, error)        { return "deadbeef", nil }
func (g *fakeGit) EnsureFresh(_ context.Context) error           { return nil }
func (g *fakeGit) Head() (string, error)                  { return "deadbeef", nil }
func (g *fakeGit) ReadDesired(a, grp, t string, k model.Kind) ([]byte, bool, error) {
	v, ok := g.desired[a+"/"+grp+"/"+t+"/"+string(k)]
	return v, ok, nil
}
func (g *fakeGit) ListManaged() ([]gitsvc.ManagedTarget, error) { return nil, nil }
func (g *fakeGit) SaveDesired(_ context.Context, _, _, _ string, _ model.Kind, _ []byte, branch, _ string, _ bool, _, _ string) (gitsvc.SaveResult, error) {
	return gitsvc.SaveResult{Branch: branch, CommitSHA: "cafe1234", Pushed: false}, nil
}
func (g *fakeGit) SaveMany(_ context.Context, files []gitsvc.DesiredFile, branch, _ string, _ bool, _, _ string) (gitsvc.SaveResult, error) {
	return gitsvc.SaveResult{Branch: branch, CommitSHA: "cafe5678", Pushed: false}, nil
}

type memAudit struct{ entries []audit.Entry }

func (m *memAudit) Record(e audit.Entry) error        { m.entries = append(m.entries, e); return nil }
func (m *memAudit) Recent(int) ([]audit.Entry, error) { return m.entries, nil }

// --- harness ---

func newTestServer(p provider.Provider, git Git, aud audit.Recorder) *Server {
	cfg := &config.Config{
		Accounts: []config.AccountConfig{{ID: "acct", Type: "s3", Endpoint: "http://x", Region: "r"}},
	}
	return NewServer(Deps{
		Config:    cfg,
		Providers: fakeRegistry{p: p},
		Git:       git,
		Audit:     aud,
		Authn:     auth.NewLocal("admin", "pw"),
		Sessions:  auth.NewSessionManager("test-secret", time.Hour, false),
		Secret:    "test-secret",
		Version:   "test",
	})
}

// login effectue le login et renvoie le cookie de session et le token CSRF.
func login(t *testing.T, h http.Handler) (*http.Cookie, string) {
	t.Helper()
	body, _ := json.Marshal(loginRequest{Username: "admin", Password: "pw"})
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login: code %d (%s)", rec.Code, rec.Body.String())
	}
	var me meResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	if len(rec.Result().Cookies()) == 0 {
		t.Fatal("login: pas de cookie de session")
	}
	return rec.Result().Cookies()[0], me.CSRFToken
}

func do(h http.Handler, method, path string, cookie *http.Cookie, csrf string, body any) *httptest.ResponseRecorder {
	var r *http.Request
	if body != nil {
		b, _ := json.Marshal(body)
		r = httptest.NewRequest(method, path, bytes.NewReader(b))
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	if csrf != "" {
		r.Header.Set("X-CSRF-Token", csrf)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// --- tests ---

func TestAuthRequired(t *testing.T) {
	h := newTestServer(newFakeProvider(), &fakeGit{}, &memAudit{}).Handler()
	rec := do(h, http.MethodGet, "/api/accounts", nil, "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("attendu 401 sans session, obtenu %d", rec.Code)
	}
}

func TestCSRFRequiredOnMutation(t *testing.T) {
	h := newTestServer(newFakeProvider(), &fakeGit{}, &memAudit{}).Handler()
	cookie, _ := login(t, h)
	// POST sans header CSRF -> 403.
	rec := do(h, http.MethodPost, "/api/accounts/acct/targets/bucket-a/apply/preview", cookie, "", previewRequest{Kind: "policy", Source: "inline", Document: json.RawMessage(`{"Statement":[]}`)})
	if rec.Code != http.StatusForbidden {
		t.Errorf("attendu 403 sans CSRF, obtenu %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestAccountsListing(t *testing.T) {
	h := newTestServer(newFakeProvider(), &fakeGit{}, &memAudit{}).Handler()
	cookie, _ := login(t, h)
	rec := do(h, http.MethodGet, "/api/accounts", cookie, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d", rec.Code)
	}
	var accts []accountDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &accts); err != nil {
		t.Fatal(err)
	}
	if len(accts) != 1 || accts[0].ID != "acct" {
		t.Errorf("comptes inattendus: %+v", accts)
	}
}

func TestApplyFlowInline(t *testing.T) {
	s3 := newFakeProvider()
	aud := &memAudit{}
	h := newTestServer(s3, &fakeGit{}, aud).Handler()
	cookie, csrf := login(t, h)

	doc := json.RawMessage(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["*"]},"Action":"s3:GetObject","Resource":"arn:aws:s3:::bucket-a/*"}]}`)

	// Preview.
	rec := do(h, http.MethodPost, "/api/accounts/acct/targets/bucket-a/apply/preview", cookie, csrf, previewRequest{Kind: "policy", Source: "inline", Document: doc})
	if rec.Code != http.StatusOK {
		t.Fatalf("preview code %d (%s)", rec.Code, rec.Body.String())
	}
	var pv previewResponse
	json.Unmarshal(rec.Body.Bytes(), &pv)
	if pv.ConfirmToken == "" {
		t.Fatal("pas de confirmToken")
	}
	if pv.Drift.Status != model.StatusLiveAbsent {
		t.Errorf("drift attendu live_absent (rien en live), obtenu %q", pv.Drift.Status)
	}

	// Apply.
	rec = do(h, http.MethodPost, "/api/accounts/acct/targets/bucket-a/apply", cookie, csrf, applyRequest{Kind: "policy", Source: "inline", Document: doc, ConfirmToken: pv.ConfirmToken})
	if rec.Code != http.StatusOK {
		t.Fatalf("apply code %d (%s)", rec.Code, rec.Body.String())
	}
	var ar applyResponse
	json.Unmarshal(rec.Body.Bytes(), &ar)
	if !ar.Applied || !ar.ReadBackMatched {
		t.Errorf("apply: applied=%v matched=%v", ar.Applied, ar.ReadBackMatched)
	}
	if _, ok := s3.policy["bucket-a"]; !ok {
		t.Error("la policy n'a pas été écrite dans le backend")
	}
	if len(aud.entries) == 0 || aud.entries[len(aud.entries)-1].Result != "ok" {
		t.Errorf("entrée d'audit ok manquante: %+v", aud.entries)
	}
}

func TestApplyConflictWhenLiveChanged(t *testing.T) {
	s3 := newFakeProvider()
	h := newTestServer(s3, &fakeGit{}, &memAudit{}).Handler()
	cookie, csrf := login(t, h)
	doc := json.RawMessage(`{"Statement":[{"Effect":"Allow","Principal":{"AWS":["*"]},"Action":"s3:GetObject","Resource":"arn:aws:s3:::bucket-a/*"}]}`)

	rec := do(h, http.MethodPost, "/api/accounts/acct/targets/bucket-a/apply/preview", cookie, csrf, previewRequest{Kind: "policy", Source: "inline", Document: doc})
	var pv previewResponse
	json.Unmarshal(rec.Body.Bytes(), &pv)

	// Le live change entre preview et apply.
	s3.policy["bucket-a"] = []byte(`{"Statement":[{"Effect":"Deny","Principal":{"AWS":["*"]},"Action":"s3:*","Resource":"arn:aws:s3:::bucket-a/*"}]}`)

	rec = do(h, http.MethodPost, "/api/accounts/acct/targets/bucket-a/apply", cookie, csrf, applyRequest{Kind: "policy", Source: "inline", Document: doc, ConfirmToken: pv.ConfirmToken})
	if rec.Code != http.StatusConflict {
		t.Errorf("attendu 409 quand le live a changé, obtenu %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestApplyRejectsTamperedDocument(t *testing.T) {
	h := newTestServer(newFakeProvider(), &fakeGit{}, &memAudit{}).Handler()
	cookie, csrf := login(t, h)
	doc := json.RawMessage(`{"Statement":[{"Effect":"Allow","Principal":{"AWS":["*"]},"Action":"s3:GetObject","Resource":"arn:aws:s3:::bucket-a/*"}]}`)

	rec := do(h, http.MethodPost, "/api/accounts/acct/targets/bucket-a/apply/preview", cookie, csrf, previewRequest{Kind: "policy", Source: "inline", Document: doc})
	var pv previewResponse
	json.Unmarshal(rec.Body.Bytes(), &pv)

	// Document différent au moment de l'apply.
	tampered := json.RawMessage(`{"Statement":[{"Effect":"Allow","Principal":{"AWS":["*"]},"Action":"s3:DeleteObject","Resource":"arn:aws:s3:::bucket-a/*"}]}`)
	rec = do(h, http.MethodPost, "/api/accounts/acct/targets/bucket-a/apply", cookie, csrf, applyRequest{Kind: "policy", Source: "inline", Document: tampered, ConfirmToken: pv.ConfirmToken})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("attendu 400 quand le document a changé, obtenu %d (%s)", rec.Code, rec.Body.String())
	}
}
