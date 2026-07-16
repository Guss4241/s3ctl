package gitsvc

import (
	"context"
	"os"
	"path/filepath"
	"sort"

	"s3ctl/internal/model"
)

// ReadDesired lit le document désiré pour (account, group, target, kind) depuis
// le worktree. present=false si le fichier est absent ou si aucun dépôt n'est
// configuré (mode inline).
func (r *Repo) ReadDesired(account, group, target string, kind model.Kind) (data []byte, present bool, err error) {
	if !r.enabled {
		return nil, false, nil
	}
	rel, err := DesiredPath(account, group, target, kind)
	if err != nil {
		return nil, false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.ensureLocked(context.Background()); err != nil {
		return nil, false, err
	}
	return r.readFile(rel)
}

// ManagedTarget décrit une entrée déclarée dans le dépôt.
type ManagedTarget struct {
	Account   string `json:"account"`
	Group     string `json:"group"`
	Target    string `json:"target"`
	HasPolicy bool   `json:"hasPolicy"`
	HasCORS   bool   `json:"hasCors"`
}

// ListManaged parcourt le dépôt (accounts/<account>/<group>/<target>/) et renvoie
// les cibles déclarées. Lecture seule ; liste vide si pas de dépôt.
func (r *Repo) ListManaged() ([]ManagedTarget, error) {
	if !r.enabled {
		return nil, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.ensureLocked(context.Background()); err != nil {
		return nil, err
	}

	var out []ManagedTarget
	accountsRoot := filepath.Join(r.dir, accountsDir)
	accounts, err := os.ReadDir(accountsRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	for _, acc := range accounts {
		if !acc.IsDir() {
			continue
		}
		groups, err := os.ReadDir(filepath.Join(accountsRoot, acc.Name()))
		if err != nil {
			continue
		}
		for _, grp := range groups {
			if !grp.IsDir() {
				continue
			}
			groupRoot := filepath.Join(accountsRoot, acc.Name(), grp.Name())
			targets, err := os.ReadDir(groupRoot)
			if err != nil {
				continue
			}
			for _, tg := range targets {
				if !tg.IsDir() {
					continue
				}
				dir := filepath.Join(groupRoot, tg.Name())
				out = append(out, ManagedTarget{
					Account:   acc.Name(),
					Group:     grp.Name(),
					Target:    tg.Name(),
					HasPolicy: fileExists(filepath.Join(dir, policyFile)),
					HasCORS:   fileExists(filepath.Join(dir, corsFile)),
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Account != out[j].Account {
			return out[i].Account < out[j].Account
		}
		if out[i].Group != out[j].Group {
			return out[i].Group < out[j].Group
		}
		return out[i].Target < out[j].Target
	})
	return out, nil
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}
