package gitsvc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"

	"s3ctl/internal/config"
)

// Repo encapsule un clone local du dépôt déclaratif. Toutes les opérations git
// sont sérialisées par un mutex : le worktree est une ressource partagée.
type Repo struct {
	url         string
	branch      string
	dir         string
	token       string
	enabled     bool
	authorName  string
	authorEmail string
	provider    string
	owner       string
	repoName    string

	mu   sync.Mutex
	repo *git.Repository
}

// NewRepo construit un Repo depuis la config git. Si aucun repoUrl n'est
// configuré, le Repo est « désactivé » : les lectures renvoient simplement
// « absent » (mode injection inline uniquement).
func NewRepo(cfg config.GitConfig) *Repo {
	return &Repo{
		url:         cfg.RepoURL,
		branch:      cfg.Branch,
		dir:         cfg.CacheDir,
		token:       cfg.Token,
		enabled:     cfg.RepoURL != "",
		authorName:  cfg.AuthorName,
		authorEmail: cfg.AuthorEmail,
		provider:    cfg.Provider,
		owner:       cfg.RepoOwner,
		repoName:    cfg.RepoName,
	}
}

// Enabled indique si un dépôt est configuré.
func (r *Repo) Enabled() bool { return r.enabled }

func (r *Repo) auth() *githttp.BasicAuth {
	if r.token == "" {
		return nil
	}
	// Convention GitHub/GitLab : le token va dans le mot de passe, l'utilisateur
	// est arbitraire mais non vide.
	return &githttp.BasicAuth{Username: "s3ctl", Password: r.token}
}

// Ensure clone le dépôt s'il est absent, sinon l'ouvre. Idempotent.
func (r *Repo) Ensure(ctx context.Context) error {
	if !r.enabled {
		return errors.New("gitsvc: aucun dépôt configuré")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ensureLocked(ctx)
}

func (r *Repo) ensureLocked(ctx context.Context) error {
	if r.repo != nil {
		return nil
	}
	if _, err := os.Stat(filepath.Join(r.dir, ".git")); err == nil {
		repo, err := git.PlainOpen(r.dir)
		if err != nil {
			return fmt.Errorf("ouverture repo %s: %w", r.dir, err)
		}
		r.repo = repo
		return nil
	}
	repo, err := git.PlainCloneContext(ctx, r.dir, false, &git.CloneOptions{
		URL:           r.url,
		Auth:          r.auth(),
		ReferenceName: plumbing.NewBranchReferenceName(r.branch),
		SingleBranch:  true,
	})
	if err != nil {
		return fmt.Errorf("clone %s: %w", r.url, err)
	}
	r.repo = repo
	return nil
}

// Pull met à jour le worktree et renvoie le SHA de HEAD. Idempotent.
func (r *Repo) Pull(ctx context.Context) (headSHA string, err error) {
	if !r.enabled {
		return "", errors.New("gitsvc: aucun dépôt configuré")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.ensureLocked(ctx); err != nil {
		return "", err
	}
	wt, err := r.repo.Worktree()
	if err != nil {
		return "", fmt.Errorf("worktree: %w", err)
	}
	err = wt.PullContext(ctx, &git.PullOptions{
		Auth:          r.auth(),
		ReferenceName: plumbing.NewBranchReferenceName(r.branch),
		SingleBranch:  true,
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return "", fmt.Errorf("pull: %w", err)
	}
	return r.headLocked()
}

// Head renvoie le SHA de HEAD du clone local.
func (r *Repo) Head() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.ensureLocked(context.Background()); err != nil {
		return "", err
	}
	return r.headLocked()
}

func (r *Repo) headLocked() (string, error) {
	ref, err := r.repo.Head()
	if err != nil {
		return "", fmt.Errorf("head: %w", err)
	}
	return ref.Hash().String(), nil
}

// readFile lit un fichier du worktree (chemin relatif au repo).
// present=false si le fichier n'existe pas.
func (r *Repo) readFile(rel string) (data []byte, present bool, err error) {
	abs := filepath.Join(r.dir, filepath.FromSlash(rel))
	b, err := os.ReadFile(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("lecture %s: %w", rel, err)
	}
	return b, true, nil
}
