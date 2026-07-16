package normalize

import (
	"encoding/json"
	"fmt"
	"sort"

	"s3ctl/internal/model"
)

// Policy parse un document de bucket policy S3 et renvoie sa forme canonique
// (modèle trié/dédoublonné) ainsi que son rendu JSON pretty-printé déterministe.
//
// L'ordre des Statement est sans effet sur la sémantique S3 (un Deny l'emporte
// quelle que soit sa position) : on les trie donc par contenu canonique, si
// bien qu'un simple réordonnancement ne produit aucun drift.
func Policy(raw []byte, opts Options) (model.Policy, string, error) {
	var p model.Policy
	if err := json.Unmarshal(raw, &p); err != nil {
		return model.Policy{}, "", fmt.Errorf("parse policy: %w", err)
	}

	// Version absente == "2012-10-17" : l'omission ne doit pas créer de drift.
	if p.Version == "" {
		p.Version = "2012-10-17"
	}

	for i := range p.Statement {
		normalizeStatement(&p.Statement[i], opts)
	}

	// Tri total et déterministe : la clé est le JSON compact du statement déjà
	// normalisé, ce qui fait office de hash de contenu (tiebreaker inclus).
	sort.SliceStable(p.Statement, func(i, j int) bool {
		return compactKey(p.Statement[i]) < compactKey(p.Statement[j])
	})

	canon, err := canonicalMarshal(p)
	if err != nil {
		return model.Policy{}, "", fmt.Errorf("marshal policy canonique: %w", err)
	}
	return p, canon, nil
}

func normalizeStatement(s *model.Statement, opts Options) {
	if opts.IgnoreSid {
		s.Sid = ""
	}
	s.Action = normSlice(s.Action)
	s.NotAction = normSlice(s.NotAction)
	s.Resource = normSlice(s.Resource)
	s.NotResource = normSlice(s.NotResource)
	normalizePrincipal(s.Principal, opts)
	normalizePrincipal(s.NotPrincipal, opts)
	normalizeCondition(s.Condition)
}

func normSlice(in model.StringOrSlice) model.StringOrSlice {
	if in == nil {
		return nil
	}
	out, _ := sortDedup(in)
	return model.StringOrSlice(out)
}

func normalizePrincipal(p *model.Principal, opts Options) {
	if p == nil {
		return
	}
	for k, v := range p.Map {
		p.Map[k] = normSlice(v)
	}
	if opts.FoldWildcardPrincipal {
		// Replie {"AWS":["*"]} et "*" vers la forme bare "*".
		if p.Wildcard {
			p.Map = nil
			return
		}
		if len(p.Map) == 1 {
			if v, ok := p.Map["AWS"]; ok && len(v) == 1 && v[0] == "*" {
				p.Wildcard = true
				p.Map = nil
			}
		}
	}
}

func normalizeCondition(c model.Condition) {
	for _, keys := range c {
		for k, v := range keys {
			keys[k] = normSlice(v) // keys est la map interne : mutation en place
		}
	}
}
