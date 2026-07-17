package config

import "testing"

const oidcBaseAccounts = `
accounts:
  - {id: "a", endpoint: "http://x", region: "r", accessKeyEnv: "TEST_OVH_AK", secretKeyEnv: "TEST_OVH_SK"}
`

func setOIDCEnv(t *testing.T) {
	t.Setenv("TEST_ADMIN_PASSWORD", "x")
	t.Setenv("TEST_SESSION_SECRET", "x")
	t.Setenv("TEST_OVH_AK", "x")
	t.Setenv("TEST_OVH_SK", "x")
}

func TestLocalOnDefaultsTrue(t *testing.T) {
	if !(AuthConfig{}).LocalOn() {
		t.Error("LocalOn devrait être true par défaut (LocalEnabled nil)")
	}
	f := false
	if (AuthConfig{LocalEnabled: &f}).LocalOn() {
		t.Error("LocalOn devrait être false quand LocalEnabled=false")
	}
}

func TestOIDCEnabledAppliesDefaults(t *testing.T) {
	setOIDCEnv(t)
	yml := `
auth:
  passwordEnv: "TEST_ADMIN_PASSWORD"
  oidc:
    enabled: true
    issuer: "https://kc.example.com/realms/demo"
    clientId: "s3ctl"
    redirectUrl: "https://s3ctl.example.com/api/auth/oidc/callback"
session: {secretEnv: "TEST_SESSION_SECRET"}
` + oidcBaseAccounts
	c, err := Load(writeConfig(t, yml))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := c.Auth.OIDC.Scopes; len(got) != 3 || got[0] != "openid" {
		t.Errorf("scopes par défaut incorrects: %v", got)
	}
	if c.Auth.OIDC.GroupsClaim != "groups" {
		t.Errorf("groupsClaim par défaut = %q", c.Auth.OIDC.GroupsClaim)
	}
	if got := c.Auth.OIDC.DisplayName(); got != "demo" {
		t.Errorf("DisplayName dérivé de l'issuer = %q, attendu \"demo\"", got)
	}
}

func TestOIDCEnabledRequiresIssuerClientRedirect(t *testing.T) {
	setOIDCEnv(t)
	yml := `
auth:
  passwordEnv: "TEST_ADMIN_PASSWORD"
  oidc: {enabled: true, clientId: "s3ctl", redirectUrl: "https://x/cb"}
session: {secretEnv: "TEST_SESSION_SECRET"}
` + oidcBaseAccounts
	if _, err := Load(writeConfig(t, yml)); err == nil {
		t.Error("attendu échec : oidc.enabled sans issuer")
	}
}

func TestNoAuthMethodFails(t *testing.T) {
	setOIDCEnv(t)
	yml := `
auth:
  passwordEnv: "TEST_ADMIN_PASSWORD"
  localEnabled: false
session: {secretEnv: "TEST_SESSION_SECRET"}
` + oidcBaseAccounts
	if _, err := Load(writeConfig(t, yml)); err == nil {
		t.Error("attendu échec : ni local ni OIDC actifs")
	}
}

func TestLocalDisabledDoesNotRequirePassword(t *testing.T) {
	// localEnabled=false + OIDC actif : le mot de passe admin n'est plus requis.
	t.Setenv("TEST_SESSION_SECRET", "x")
	t.Setenv("TEST_OVH_AK", "x")
	t.Setenv("TEST_OVH_SK", "x")
	// TEST_ADMIN_PASSWORD volontairement absent.
	yml := `
auth:
  localEnabled: false
  oidc:
    enabled: true
    issuer: "https://kc.example.com/realms/demo"
    clientId: "s3ctl"
    redirectUrl: "https://s3ctl.example.com/api/auth/oidc/callback"
session: {secretEnv: "TEST_SESSION_SECRET"}
` + oidcBaseAccounts
	if _, err := Load(writeConfig(t, yml)); err != nil {
		t.Errorf("Load ne devrait pas exiger le mot de passe admin quand local est désactivé: %v", err)
	}
}
