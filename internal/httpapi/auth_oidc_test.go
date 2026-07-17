package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"s3ctl/internal/auth"
	"s3ctl/internal/config"
)

// newAuthTestServer construit un serveur avec une config d'auth donnée (sans OIDC
// provider réel : on teste les gardes et l'endpoint /config, pas la découverte).
func newAuthTestServer(authCfg config.AuthConfig) *Server {
	cfg := &config.Config{
		Auth:     authCfg,
		Accounts: []config.AccountConfig{{ID: "acct", Type: "s3", Endpoint: "http://x", Region: "r"}},
	}
	return NewServer(Deps{
		Config:    cfg,
		Providers: fakeRegistry{p: newFakeProvider()},
		Git:       &fakeGit{},
		Audit:     &memAudit{},
		Authn:     auth.NewLocal("admin", "pw"),
		Sessions:  auth.NewSessionManager("test-secret", time.Hour, false),
		Secret:    "test-secret",
		Version:   "test",
	})
}

func TestAuthConfigLocalOnly(t *testing.T) {
	h := newAuthTestServer(config.AuthConfig{}).Handler()
	rec := do(h, http.MethodGet, "/api/auth/config", nil, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code %d", rec.Code)
	}
	var resp authConfigResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Local || resp.OIDC {
		t.Errorf("attendu local=true oidc=false, obtenu %+v", resp)
	}
}

func TestLoginDisabledWhenLocalOff(t *testing.T) {
	f := false
	h := newAuthTestServer(config.AuthConfig{LocalEnabled: &f}).Handler()
	rec := do(h, http.MethodPost, "/api/auth/login", nil, "", loginRequest{Username: "admin", Password: "pw"})
	if rec.Code != http.StatusForbidden {
		t.Errorf("attendu 403 quand l'auth locale est désactivée, obtenu %d", rec.Code)
	}
	// L'endpoint /config doit refléter local=false.
	rec = do(h, http.MethodGet, "/api/auth/config", nil, "", nil)
	var resp authConfigResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Local {
		t.Error("config devrait indiquer local=false")
	}
}

func TestOIDCRoutesAbsentWhenDisabled(t *testing.T) {
	// Sans OIDC provider, les routes /oidc/* ne sont pas enregistrées :
	// le fallback SPA/"/" répond, pas une redirection vers un IdP.
	h := newAuthTestServer(config.AuthConfig{}).Handler()
	rec := do(h, http.MethodGet, "/api/auth/oidc/login", nil, "", nil)
	if rec.Code == http.StatusFound {
		t.Errorf("aucune redirection OIDC ne devrait exister quand OIDC est désactivé (code %d)", rec.Code)
	}
}
