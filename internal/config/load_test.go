package config

import (
	"os"
	"path/filepath"
	"testing"
)

const validYAML = `
server:
  addr: ":9090"
auth:
  username: "kevin"
  passwordEnv: "TEST_ADMIN_PASSWORD"
session:
  secretEnv: "TEST_SESSION_SECRET"
git:
  repoUrl: "https://example.com/repo.git"
  tokenEnv: "TEST_GIT_TOKEN"
  cacheDir: "/tmp/s3ctl-repo"
accounts:
  - id: "ovh-gra"
    endpoint: "https://s3.gra.io.cloud.ovh.net"
    region: "gra"
    pathStyle: true
    accessKeyEnv: "TEST_OVH_AK"
    secretKeyEnv: "TEST_OVH_SK"
    normalize:
      ignoreSid: true
`

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadResolvesSecrets(t *testing.T) {
	t.Setenv("TEST_ADMIN_PASSWORD", "s3cr3t")
	t.Setenv("TEST_SESSION_SECRET", "sess")
	t.Setenv("TEST_GIT_TOKEN", "ghp_x")
	t.Setenv("TEST_OVH_AK", "AKIA")
	t.Setenv("TEST_OVH_SK", "SECRET")

	c, err := Load(writeConfig(t, validYAML))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Server.Addr != ":9090" {
		t.Errorf("addr = %q", c.Server.Addr)
	}
	if c.Auth.Password != "s3cr3t" {
		t.Errorf("password non résolu: %q", c.Auth.Password)
	}
	if c.Git.Token != "ghp_x" {
		t.Errorf("token git non résolu: %q", c.Git.Token)
	}
	a, ok := c.Account("ovh-gra")
	if !ok {
		t.Fatal("compte ovh-gra introuvable")
	}
	if a.AccessKey != "AKIA" || a.SecretKey != "SECRET" {
		t.Errorf("clés non résolues: %q / %q", a.AccessKey, a.SecretKey)
	}
	if !a.Normalize.Options().IgnoreSid {
		t.Error("ignoreSid devrait être true")
	}
}

func TestLoadMissingEnvFails(t *testing.T) {
	// TEST_ADMIN_PASSWORD volontairement non défini.
	t.Setenv("TEST_SESSION_SECRET", "sess")
	t.Setenv("TEST_OVH_AK", "AKIA")
	t.Setenv("TEST_OVH_SK", "SECRET")
	if _, err := Load(writeConfig(t, validYAML)); err == nil {
		t.Error("attendu échec quand un secret référencé est absent de l'env")
	}
}

func TestLoadRejectsUnknownField(t *testing.T) {
	bad := validYAML + "\nunknownTopLevel: 42\n"
	t.Setenv("TEST_ADMIN_PASSWORD", "x")
	t.Setenv("TEST_SESSION_SECRET", "x")
	t.Setenv("TEST_GIT_TOKEN", "x")
	t.Setenv("TEST_OVH_AK", "x")
	t.Setenv("TEST_OVH_SK", "x")
	if _, err := Load(writeConfig(t, bad)); err == nil {
		t.Error("attendu échec sur clé inconnue (typo)")
	}
}

func TestLoadRejectsDuplicateAccountID(t *testing.T) {
	dup := `
auth: {passwordEnv: "TEST_ADMIN_PASSWORD"}
session: {secretEnv: "TEST_SESSION_SECRET"}
accounts:
  - {id: "a", endpoint: "http://x", region: "r", accessKeyEnv: "TEST_OVH_AK", secretKeyEnv: "TEST_OVH_SK"}
  - {id: "a", endpoint: "http://y", region: "r", accessKeyEnv: "TEST_OVH_AK", secretKeyEnv: "TEST_OVH_SK"}
`
	t.Setenv("TEST_ADMIN_PASSWORD", "x")
	t.Setenv("TEST_SESSION_SECRET", "x")
	t.Setenv("TEST_OVH_AK", "x")
	t.Setenv("TEST_OVH_SK", "x")
	if _, err := Load(writeConfig(t, dup)); err == nil {
		t.Error("attendu échec sur id de compte dupliqué")
	}
}
