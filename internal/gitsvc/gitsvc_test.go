package gitsvc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"s3ctl/internal/config"
	"s3ctl/internal/model"
)

func TestDesiredPath(t *testing.T) {
	got, err := DesiredPath("ovh-gra", "buckets", "my-bucket", model.KindPolicy)
	if err != nil {
		t.Fatal(err)
	}
	if want := "accounts/ovh-gra/buckets/my-bucket/policy.json"; got != want {
		t.Errorf("got %q want %q", got, want)
	}

	// Tentatives d'évasion de répertoire refusées.
	for _, bad := range []string{"..", "../x", "a/b", "a\\b", ""} {
		if _, err := DesiredPath(bad, "buckets", "b", model.KindPolicy); err == nil {
			t.Errorf("segment %q aurait dû être rejeté", bad)
		}
	}
}

// initRepo crée un dépôt git local avec l'arborescence déclarative fournie.
func initRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := git.PlainInit(dir, false); err != nil {
		t.Fatal(err)
	}
	for rel, content := range files {
		abs := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestReadDesiredAndListManaged(t *testing.T) {
	dir := initRepo(t, map[string]string{
		"accounts/ovh-gra/buckets/assets/policy.json":  `{"Version":"2012-10-17","Statement":[]}`,
		"accounts/ovh-gra/buckets/assets/cors.json":    `{"CORSRules":[]}`,
		"accounts/ovh-gra/buckets/backups/policy.json": `{"Version":"2012-10-17","Statement":[]}`,
	})
	r := NewRepo(config.GitConfig{RepoURL: "local", Branch: "master", CacheDir: dir})

	// Lecture présente.
	data, present, err := r.ReadDesired("ovh-gra", "buckets", "assets", model.KindPolicy)
	if err != nil || !present {
		t.Fatalf("ReadDesired assets/policy: present=%v err=%v", present, err)
	}
	if len(data) == 0 {
		t.Error("contenu vide")
	}

	// Lecture absente (backups n'a pas de cors.json).
	if _, present, err := r.ReadDesired("ovh-gra", "buckets", "backups", model.KindCORS); err != nil || present {
		t.Errorf("attendu absent pour backups/cors: present=%v err=%v", present, err)
	}

	// Énumération.
	managed, err := r.ListManaged()
	if err != nil {
		t.Fatal(err)
	}
	if len(managed) != 2 {
		t.Fatalf("attendu 2 cibles gérées, obtenu %d: %+v", len(managed), managed)
	}
	// Trié : assets avant backups.
	if managed[0].Target != "assets" || managed[0].Group != "buckets" || !managed[0].HasPolicy || !managed[0].HasCORS {
		t.Errorf("assets mal décrit: %+v", managed[0])
	}
	if managed[1].Target != "backups" || !managed[1].HasPolicy || managed[1].HasCORS {
		t.Errorf("backups mal décrit: %+v", managed[1])
	}
}

func TestSaveDesiredCommitsOnBranch(t *testing.T) {
	dir := initRepo(t, map[string]string{
		"accounts/ovh/users/kevin/policy.json": `{"Statement":[]}`,
	})
	// Un commit initial est nécessaire pour avoir un HEAD.
	repo, _ := git.PlainOpen(dir)
	wt, _ := repo.Worktree()
	_, _ = wt.Add(".")
	if _, err := wt.Commit("init", &git.CommitOptions{Author: &object.Signature{Name: "t", Email: "t@t", When: time.Unix(1700000000, 0)}}); err != nil {
		t.Fatal(err)
	}

	r := NewRepo(config.GitConfig{
		RepoURL: "local", Branch: "master", CacheDir: dir,
		AuthorName: "s3ctl", AuthorEmail: "s3ctl@localhost",
	})

	doc := []byte(`{"Version":"2012-10-17","Statement":[{"Sid":"X","Effect":"Allow","Action":["s3:GetObject"],"Resource":["arn:aws:s3:::b/*"]}]}`)
	res, err := r.SaveDesired(context.Background(), "ovh", "users", "kevin", model.KindPolicy, doc, "s3ctl/test-branch", "maj policy kevin", false, "", "")
	if err != nil {
		t.Fatalf("SaveDesired: %v", err)
	}
	if res.Branch != "s3ctl/test-branch" || res.CommitSHA == "" {
		t.Errorf("résultat inattendu: %+v", res)
	}

	// Le contenu doit être sur la branche créée (pas sur master).
	if err := wt.Checkout(&git.CheckoutOptions{Branch: plumbing.NewBranchReferenceName("s3ctl/test-branch")}); err != nil {
		t.Fatalf("checkout branche: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "accounts/ovh/users/kevin/policy.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `"Sid": "X"`) && !strings.Contains(string(got), `"Sid":"X"`) {
		t.Errorf("le fichier commité ne contient pas la nouvelle policy:\n%s", got)
	}
}

func TestDisabledRepoReadsAbsent(t *testing.T) {
	r := NewRepo(config.GitConfig{}) // pas de repoUrl
	if r.Enabled() {
		t.Error("repo sans url devrait être désactivé")
	}
	if _, present, err := r.ReadDesired("a", "buckets", "b", model.KindPolicy); err != nil || present {
		t.Errorf("repo désactivé devrait renvoyer absent: present=%v err=%v", present, err)
	}
}
