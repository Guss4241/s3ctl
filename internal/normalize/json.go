// Package normalize canonicalise les documents de policy et de CORS S3 pour que
// deux documents *sémantiquement* identiques produisent des octets identiques,
// et puissent donc être comparés fiablement (drift) sans faux positifs dus à
// l'ordre des clés, aux espaces, ou à la forme scalaire-vs-tableau.
//
// Toutes les fonctions du package sont pures (aucune I/O) : c'est le cœur de
// correction de s3ctl, verrouillé par des golden tests.
package normalize

import (
	"encoding/json"
	"sort"
)

// Options règle le degré d'agressivité de la canonicalisation. Les valeurs par
// défaut (zéro-value) sont conservatrices : on ne masque rien qui pourrait être
// un vrai drift.
type Options struct {
	// IgnoreSid retire le Sid des statements avant comparaison. Par défaut le
	// Sid est significatif (affiché au diff).
	IgnoreSid bool
	// IgnoreCORSID retire l'ID des règles CORS avant comparaison.
	IgnoreCORSID bool
	// FoldWildcardPrincipal replie {"AWS":["*"]} et "*" vers une seule forme.
	// Désactivé par défaut : sur certains backends (dont OVH) l'équivalence
	// n'est pas garantie, et replier masquerait un vrai écart.
	FoldWildcardPrincipal bool
}

// canonicalMarshal produit un JSON indenté (2 espaces) et déterministe.
// encoding/json trie les clés de map ; les slices sont, eux, triés en amont.
func canonicalMarshal(v any) (string, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// compactKey sérialise v en JSON compact pour servir de clé de tri stable.
func compactKey(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		// v est toujours issu de nos propres types : une erreur ici est un bug.
		return ""
	}
	return string(b)
}

// sortDedup trie et dédoublonne un slice de chaînes. Renvoie aussi le nombre
// d'éléments retirés par dédoublonnage, pour permettre à l'appelant de tracer
// les entrées inhabituelles (un doublon dans un Action/Resource est suspect).
func sortDedup(in []string) (out []string, removed int) {
	if len(in) == 0 {
		return in, 0
	}
	cp := make([]string, len(in))
	copy(cp, in)
	sort.Strings(cp)
	out = cp[:0]
	var prev string
	for i, s := range cp {
		if i > 0 && s == prev {
			removed++
			continue
		}
		out = append(out, s)
		prev = s
	}
	return out, removed
}
