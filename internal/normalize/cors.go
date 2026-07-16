package normalize

import (
	"encoding/json"
	"fmt"
	"sort"

	"s3ctl/internal/model"
)

// CORS parse une configuration CORS S3 et renvoie sa forme canonique (règles et
// slices triés) ainsi que son rendu JSON pretty-printé déterministe.
func CORS(raw []byte, opts Options) (model.CORSConfig, string, error) {
	var c model.CORSConfig
	if err := json.Unmarshal(raw, &c); err != nil {
		return model.CORSConfig{}, "", fmt.Errorf("parse cors: %w", err)
	}

	for i := range c.Rules {
		normalizeCORSRule(&c.Rules[i], opts)
	}

	sort.SliceStable(c.Rules, func(i, j int) bool {
		return compactKey(c.Rules[i]) < compactKey(c.Rules[j])
	})

	canon, err := canonicalMarshal(c)
	if err != nil {
		return model.CORSConfig{}, "", fmt.Errorf("marshal cors canonique: %w", err)
	}
	return c, canon, nil
}

func normalizeCORSRule(r *model.CORSRule, opts Options) {
	if opts.IgnoreCORSID {
		r.ID = ""
	}
	// Le wildcard "*" dans AllowedHeaders est littéral : sortDedup ne le plie pas.
	r.AllowedHeaders = dedupSlice(r.AllowedHeaders)
	r.AllowedMethods = dedupSlice(r.AllowedMethods)
	r.AllowedOrigins = dedupSlice(r.AllowedOrigins)
	r.ExposeHeaders = dedupSlice(r.ExposeHeaders)
}

func dedupSlice(in []string) []string {
	if in == nil {
		return nil
	}
	out, _ := sortDedup(in)
	return out
}
