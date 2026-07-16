// Package model contient les types canoniques manipulés par s3ctl :
// bucket policy, configuration CORS et résultat de drift.
//
// Les types de ce package savent décoder les formes hétérogènes que produisent
// les backends S3 (un champ tantôt string, tantôt tableau ; un Principal tantôt
// "*", tantôt objet). La *canonicalisation* (tri, dédoublonnage, ordre stable)
// vit dans le package normalize, pas ici : ce package ne fait que fixer la forme.
package model

import (
	"encoding/json"
	"fmt"
)

// StringOrSlice représente un champ de policy S3 qui, dans le JSON source, peut
// être soit une chaîne unique, soit un tableau de chaînes (Action, Resource,
// Principal[*], valeurs de Condition, …). Au décodage on ramène toujours à un
// slice ; l'encodage produit donc toujours un tableau JSON, ce qui élimine la
// source n°1 de faux drift (scalaire vs tableau).
type StringOrSlice []string

// UnmarshalJSON accepte aussi bien "x" que ["x","y"].
func (s *StringOrSlice) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		*s = StringOrSlice{single}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return fmt.Errorf("StringOrSlice: attendu string ou []string: %w", err)
	}
	*s = many
	return nil
}

// Principal (ou NotPrincipal) d'un statement. Peut être le wildcard bare "*"
// ou un objet {"AWS": ...}, {"Service": ...}, etc. dont les valeurs sont
// elles-mêmes string-ou-array.
type Principal struct {
	// Wildcard vaut true pour le principal bare "*".
	Wildcard bool
	// Map porte la forme objet, ex. {"AWS": ["arn:...", "*"]}.
	Map map[string]StringOrSlice
}

// UnmarshalJSON accepte "*" ou un objet clé -> string|[]string.
func (p *Principal) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		if single == "*" {
			p.Wildcard = true
			p.Map = nil
			return nil
		}
		return fmt.Errorf("Principal: chaîne inattendue %q (seul \"*\" est valide)", single)
	}
	var m map[string]StringOrSlice
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("Principal: attendu \"*\" ou objet: %w", err)
	}
	p.Wildcard = false
	p.Map = m
	return nil
}

// MarshalJSON réémet la forme d'origine : "*" pour le wildcard, sinon l'objet.
func (p Principal) MarshalJSON() ([]byte, error) {
	if p.Wildcard && len(p.Map) == 0 {
		return []byte(`"*"`), nil
	}
	return json.Marshal(p.Map)
}

// Condition : opérateur -> clé de condition -> valeurs (string-ou-array).
// Ex. {"StringEquals": {"s3:prefix": ["EPT/"]}}.
type Condition map[string]map[string]StringOrSlice

// Statement est une instruction d'une bucket policy.
type Statement struct {
	Sid          string        `json:"Sid,omitempty"`
	Effect       string        `json:"Effect"`
	Principal    *Principal    `json:"Principal,omitempty"`
	NotPrincipal *Principal    `json:"NotPrincipal,omitempty"`
	Action       StringOrSlice `json:"Action,omitempty"`
	NotAction    StringOrSlice `json:"NotAction,omitempty"`
	Resource     StringOrSlice `json:"Resource,omitempty"`
	NotResource  StringOrSlice `json:"NotResource,omitempty"`
	Condition    Condition     `json:"Condition,omitempty"`
}

// Policy est un document de bucket policy S3.
type Policy struct {
	Version   string      `json:"Version,omitempty"`
	ID        string      `json:"Id,omitempty"`
	Statement []Statement `json:"Statement"`
}
