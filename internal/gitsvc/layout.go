// Package gitsvc gère le dépôt git déclaratif de l'état désiré : clone/pull,
// lecture des documents de policy/CORS, et (v1) écriture + PR.
//
// La convention de layout du dépôt est confinée à ce fichier, de sorte qu'elle
// puisse évoluer sans toucher au reste du code.
package gitsvc

import (
	"fmt"
	"path"
	"strings"

	"s3ctl/internal/model"
)

// Convention (le segment <group> dépend du provider : "buckets" pour s3,
// "users" pour ovhapi) :
//
//	accounts/<account>/<group>/<target>/policy.json   -> (account, group, target, KindPolicy)
//	accounts/<account>/<group>/<target>/cors.json     -> (account, group, target, KindCORS)
const (
	accountsDir = "accounts"
	policyFile  = "policy.json"
	corsFile    = "cors.json"
)

// fileForKind renvoie le nom de fichier associé à un kind.
func fileForKind(kind model.Kind) (string, error) {
	switch kind {
	case model.KindPolicy:
		return policyFile, nil
	case model.KindCORS:
		return corsFile, nil
	default:
		return "", fmt.Errorf("kind inconnu: %q", kind)
	}
}

// DesiredPath calcule le chemin (relatif au repo) du document désiré. Les
// segments sont validés pour interdire toute évasion de répertoire.
func DesiredPath(account, group, target string, kind model.Kind) (string, error) {
	if err := validSegment("account", account); err != nil {
		return "", err
	}
	if err := validSegment("group", group); err != nil {
		return "", err
	}
	if err := validSegment("target", target); err != nil {
		return "", err
	}
	file, err := fileForKind(kind)
	if err != nil {
		return "", err
	}
	return path.Join(accountsDir, account, group, target, file), nil
}

// validSegment interdit les segments vides ou contenant '/', '\' ou '..', qui
// permettraient de sortir de l'arborescence du dépôt.
func validSegment(kind, s string) error {
	if s == "" {
		return fmt.Errorf("gitsvc: %s vide", kind)
	}
	if strings.ContainsAny(s, "/\\") || s == "." || s == ".." || strings.Contains(s, "..") {
		return fmt.Errorf("gitsvc: %s invalide: %q", kind, s)
	}
	return nil
}
