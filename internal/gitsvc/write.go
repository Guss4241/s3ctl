package gitsvc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/go-git/go-git/v5"
	gogitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"s3ctl/internal/model"
)

// SaveResult décrit l'issue d'un write-back.
type SaveResult struct {
	Branch    string `json:"branch"`
	CommitSHA string `json:"commitSha"`
	Pushed    bool   `json:"pushed"`
	PushError string `json:"pushError,omitempty"`
	PRURL     string `json:"prUrl,omitempty"`
	PRError   string `json:"prError,omitempty"`
}

// DesiredFile est un document à écrire dans le dépôt.
type DesiredFile struct {
	Account string
	Group   string
	Target  string
	Kind    model.Kind
	Doc     []byte
}

// SaveDesired écrit un unique document (raccourci sur SaveMany).
func (r *Repo) SaveDesired(ctx context.Context, account, group, target string, kind model.Kind, doc []byte, branch, message string, openPR bool, prTitle, prBody string) (SaveResult, error) {
	return r.SaveMany(ctx, []DesiredFile{{Account: account, Group: group, Target: target, Kind: kind, Doc: doc}}, branch, message, openPR, prTitle, prBody)
}

// SaveMany écrit plusieurs documents en UN commit sur une nouvelle branche,
// revient sur la branche de base, puis tente push + PR (best-effort).
func (r *Repo) SaveMany(ctx context.Context, files []DesiredFile, branch, message string, openPR bool, prTitle, prBody string) (SaveResult, error) {
	if !r.enabled {
		return SaveResult{}, errors.New("gitsvc: aucun dépôt configuré")
	}
	if len(files) == 0 {
		return SaveResult{}, errors.New("gitsvc: aucun fichier à enregistrer")
	}
	if branch == "" {
		return SaveResult{}, errors.New("gitsvc: nom de branche requis")
	}
	if message == "" {
		message = fmt.Sprintf("s3ctl: mise à jour de %d document(s)", len(files))
	}

	// Résout tous les chemins avant toute écriture.
	rels := make([]string, len(files))
	for i, f := range files {
		rel, err := DesiredPath(f.Account, f.Group, f.Target, f.Kind)
		if err != nil {
			return SaveResult{}, err
		}
		rels[i] = rel
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.ensureLocked(ctx); err != nil {
		return SaveResult{}, err
	}

	wt, err := r.repo.Worktree()
	if err != nil {
		return SaveResult{}, fmt.Errorf("worktree: %w", err)
	}
	baseRef := plumbing.NewBranchReferenceName(r.branch)
	defer func() { _ = wt.Checkout(&git.CheckoutOptions{Branch: baseRef}) }()

	head, err := r.repo.Head()
	if err != nil {
		return SaveResult{}, fmt.Errorf("head: %w", err)
	}
	if err := wt.Checkout(&git.CheckoutOptions{
		Branch: plumbing.NewBranchReferenceName(branch),
		Hash:   head.Hash(),
		Create: true,
	}); err != nil {
		return SaveResult{}, fmt.Errorf("checkout branche %s: %w", branch, err)
	}

	for i, f := range files {
		abs := filepath.Join(r.dir, filepath.FromSlash(rels[i]))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return SaveResult{}, fmt.Errorf("mkdir: %w", err)
		}
		content := f.Doc
		if len(content) == 0 || content[len(content)-1] != '\n' {
			content = append(append([]byte{}, f.Doc...), '\n')
		}
		if err := os.WriteFile(abs, content, 0o644); err != nil {
			return SaveResult{}, fmt.Errorf("écriture %s: %w", rels[i], err)
		}
		if _, err := wt.Add(rels[i]); err != nil {
			return SaveResult{}, fmt.Errorf("git add %s: %w", rels[i], err)
		}
	}

	sha, err := wt.Commit(message, &git.CommitOptions{
		Author: &object.Signature{Name: r.authorName, Email: r.authorEmail, When: time.Now()},
	})
	if err != nil {
		return SaveResult{}, fmt.Errorf("commit: %w", err)
	}
	res := SaveResult{Branch: branch, CommitSHA: sha.String()}

	if err := r.pushLocked(ctx, branch); err != nil {
		res.PushError = err.Error()
	} else {
		res.Pushed = true
	}
	if openPR && res.Pushed {
		url, err := r.openPR(ctx, branch, prTitle, prBody)
		if err != nil {
			res.PRError = err.Error()
		} else {
			res.PRURL = url
		}
	}
	return res, nil
}

func (r *Repo) pushLocked(ctx context.Context, branch string) error {
	spec := fmt.Sprintf("refs/heads/%s:refs/heads/%s", branch, branch)
	err := r.repo.PushContext(ctx, &git.PushOptions{
		Auth:     r.auth(),
		RefSpecs: []gogitconfig.RefSpec{gogitconfig.RefSpec(spec)},
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return err
	}
	return nil
}
