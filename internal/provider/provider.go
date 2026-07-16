// Package provider abstrait les backends gérés par s3ctl derrière une interface
// unique. Un backend expose des « cibles » (targets) qui portent des documents
// (policy, éventuellement cors) :
//
//   - s3      : cibles = buckets, kinds = policy + cors
//   - ovhapi  : cibles = utilisateurs OVH (par nom lisible), kind = policy
//
// Chaque Provider est lié à un compte ; le Registry route compte -> Provider.
package provider

import (
	"context"
	"fmt"

	"s3ctl/internal/config"
	"s3ctl/internal/model"
	"s3ctl/internal/normalize"
	"s3ctl/internal/ovhapi"
	"s3ctl/internal/s3svc"
)

// Target est une cible gérée (bucket ou utilisateur). Name est l'identifiant
// lisible utilisé partout (API, git) ; ID est l'identifiant technique.
type Target struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Bucket est un conteneur de stockage (ressource référencée par les policies).
type Bucket struct {
	Name       string `json:"name"`
	Region     string `json:"region,omitempty"`
	Real       bool   `json:"real"`       // existe réellement dans le backend
	Referenced bool   `json:"referenced"` // référencé dans au moins une policy
}

// AccessEntry décrit un accès accordé sur un bucket (issu d'une policy).
// Principal = l'utilisateur (ovhapi) ou le principal S3 (s3).
type AccessEntry struct {
	Principal string   `json:"principal"`
	Effect    string   `json:"effect"`
	Actions   []string `json:"actions"`
	Sid       string   `json:"sid,omitempty"`
}

// Provider est un backend lié à un compte.
type Provider interface {
	Type() string
	Kinds() []model.Kind
	// TargetGroup est le segment de layout git ("buckets" | "users").
	TargetGroup() string
	SupportsDelete() bool
	NormalizeOptions() normalize.Options
	ListTargets(ctx context.Context) ([]Target, error)
	Get(ctx context.Context, target string, kind model.Kind) (raw []byte, present bool, err error)
	Put(ctx context.Context, target string, kind model.Kind, doc []byte) error
	Delete(ctx context.Context, target string, kind model.Kind) error

	// Vue orientée ressource (onglet Buckets).
	Buckets(ctx context.Context) ([]Bucket, error)
	BucketAccess(ctx context.Context, bucket string) ([]AccessEntry, error)
}

// statementRefsBucket indique si un statement cible le bucket donné (via ses Resource).
func statementRefsBucket(st model.Statement, bucket string) bool {
	for _, res := range st.Resource {
		if bucketOfARN(res) == bucket {
			return true
		}
	}
	return false
}

// principalStrings aplatit un Principal en valeurs lisibles (pour l'affichage s3).
func principalStrings(p *model.Principal) []string {
	if p == nil {
		return nil
	}
	if p.Wildcard {
		return []string{"*"}
	}
	var out []string
	for _, vals := range p.Map {
		out = append(out, vals...)
	}
	return out
}

// bucketOfARN extrait le nom de bucket d'un ARN S3 (arn:aws:s3:::bucket[/key]).
func bucketOfARN(arn string) string {
	const p = "arn:aws:s3:::"
	if len(arn) <= len(p) || arn[:len(p)] != p {
		return ""
	}
	rest := arn[len(p):]
	for i := 0; i < len(rest); i++ {
		if rest[i] == '/' {
			return rest[:i]
		}
	}
	return rest
}

// SupportsKind indique si un provider gère un kind donné.
func SupportsKind(p Provider, kind model.Kind) bool {
	for _, k := range p.Kinds() {
		if k == kind {
			return true
		}
	}
	return false
}

// Registry associe un compte à son Provider.
type Registry struct {
	m map[string]Provider
}

// Get renvoie le provider d'un compte.
func (r *Registry) Get(account string) (Provider, bool) {
	p, ok := r.m[account]
	return p, ok
}

// NewRegistry construit les providers depuis la configuration.
func NewRegistry(cfg *config.Config) (*Registry, error) {
	// Un unique s3svc.Service partagé pour tous les comptes s3.
	var s3accounts []config.AccountConfig
	for _, a := range cfg.Accounts {
		if a.EffectiveType() == config.TypeS3 {
			s3accounts = append(s3accounts, a)
		}
	}
	s3shared := s3svc.New(s3accounts)

	reg := &Registry{m: make(map[string]Provider, len(cfg.Accounts))}
	for _, a := range cfg.Accounts {
		switch a.EffectiveType() {
		case config.TypeS3:
			reg.m[a.ID] = &s3Provider{account: a.ID, svc: s3shared, opts: a.Normalize.Options()}
		case config.TypeOVHAPI:
			endpoint := a.EndpointAPI
			if endpoint == "" {
				endpoint = "ovh-eu"
			}
			cl, err := ovhapi.New(endpoint, a.AppKey, a.AppSecret, a.ConsumerKey, a.ServiceName)
			if err != nil {
				return nil, fmt.Errorf("provider ovhapi %q: %w", a.ID, err)
			}
			reg.m[a.ID] = &ovhProvider{account: a.ID, c: cl, opts: a.Normalize.Options()}
		default:
			return nil, fmt.Errorf("provider: type inconnu %q pour le compte %q", a.Type, a.ID)
		}
	}
	return reg, nil
}
