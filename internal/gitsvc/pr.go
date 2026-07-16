package gitsvc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// openPR ouvre une pull request pour `branch` vers la branche de base, selon le
// provider configuré. Actuellement : GitHub. Renvoie l'URL de la PR.
func (r *Repo) openPR(ctx context.Context, branch, title, body string) (string, error) {
	switch r.provider {
	case "github":
		return r.openGitHubPR(ctx, branch, title, body)
	case "", "none":
		return "", fmt.Errorf("aucun provider de PR configuré (git.provider)")
	default:
		return "", fmt.Errorf("provider de PR non supporté: %q", r.provider)
	}
}

// ghOwnerRepo déduit owner/repo de la config ou de l'URL du dépôt.
func (r *Repo) ghOwnerRepo() (owner, repo string, err error) {
	if r.owner != "" && r.repoName != "" {
		return r.owner, r.repoName, nil
	}
	// Parse d'une URL type https://github.com/<owner>/<repo>(.git)
	u := r.url
	u = strings.TrimSuffix(u, ".git")
	i := strings.Index(u, "github.com")
	if i < 0 {
		return "", "", fmt.Errorf("owner/repo introuvables (configurer git.repoOwner/repoName)")
	}
	parts := strings.Split(strings.Trim(u[i+len("github.com"):], "/:"), "/")
	if len(parts) < 2 {
		return "", "", fmt.Errorf("URL GitHub inattendue: %q", r.url)
	}
	return parts[0], parts[1], nil
}

func (r *Repo) openGitHubPR(ctx context.Context, branch, title, body string) (string, error) {
	if r.token == "" {
		return "", fmt.Errorf("token git requis pour ouvrir une PR")
	}
	owner, repo, err := r.ghOwnerRepo()
	if err != nil {
		return "", err
	}
	if title == "" {
		title = "s3ctl: mise à jour ACL (" + branch + ")"
	}
	payload := map[string]string{"title": title, "head": branch, "base": r.branch, "body": body}
	buf, _ := json.Marshal(payload)

	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/pulls", owner, repo)
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("GitHub PR HTTP %d: %s", resp.StatusCode, string(respBody))
	}
	var pr struct {
		HTMLURL string `json:"html_url"`
	}
	if err := json.Unmarshal(respBody, &pr); err != nil {
		return "", fmt.Errorf("réponse PR illisible: %w", err)
	}
	return pr.HTMLURL, nil
}
