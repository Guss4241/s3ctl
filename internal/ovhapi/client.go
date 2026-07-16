// Package ovhapi pilote les *user access policies* de l'Object Storage OVH
// standard via l'API OVH Public Cloud.
//
// Contexte : l'Object Storage standard d'OVH n'implémente pas les bucket
// policies S3 (GetBucketPolicy -> 501). Les droits se gèrent par des policies
// JSON attachées aux *utilisateurs* du projet, via l'API OVH :
//
//	GET  /cloud/project/{serviceName}/user/{userId}/policy
//	POST /cloud/project/{serviceName}/user/{userId}/policy   body: {"policy":"<json>"}
//
// Le document de policy a la forme S3 habituelle (Statement/Effect/Action/
// Resource) et passe donc par le même package normalize pour le drift.
package ovhapi

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/ovh/go-ovh/ovh"
)

// Client encapsule l'accès API OVH pour un projet Public Cloud donné.
type Client struct {
	c           *ovh.Client
	serviceName string
}

// New construit le client (auth triplet application key/secret + consumer key).
func New(endpoint, appKey, appSecret, consumerKey, serviceName string) (*Client, error) {
	if serviceName == "" {
		return nil, errors.New("ovhapi: serviceName (ID projet) requis")
	}
	c, err := ovh.NewClient(endpoint, appKey, appSecret, consumerKey)
	if err != nil {
		return nil, fmt.Errorf("ovhapi: init client: %w", err)
	}
	return &Client{c: c, serviceName: serviceName}, nil
}

// User est un utilisateur du projet Public Cloud.
type User struct {
	ID          int    `json:"id"`
	Username    string `json:"username"`
	Description string `json:"description"`
	Status      string `json:"status"`
}

// ListUsers renvoie les utilisateurs du projet.
func (c *Client) ListUsers(ctx context.Context) ([]User, error) {
	var users []User
	url := fmt.Sprintf("/cloud/project/%s/user", c.serviceName)
	if err := c.c.GetWithContext(ctx, url, &users); err != nil {
		return nil, fmt.Errorf("ovhapi: ListUsers: %w", err)
	}
	return users, nil
}

// Bucket est un conteneur de stockage du projet.
type Bucket struct {
	Name   string `json:"name"`
	Region string `json:"region"`
}

// ListBuckets agrège les conteneurs de stockage de toutes les régions du projet
// (GET /cloud/project/{sn}/region puis .../region/{r}/storage). Dédoublonné par nom.
func (c *Client) ListBuckets(ctx context.Context) ([]Bucket, error) {
	var regions []string
	if err := c.c.GetWithContext(ctx, fmt.Sprintf("/cloud/project/%s/region", c.serviceName), &regions); err != nil {
		return nil, fmt.Errorf("ovhapi: liste régions: %w", err)
	}
	seen := map[string]bool{}
	var out []Bucket
	for _, region := range regions {
		var conts []struct {
			Name string `json:"name"`
		}
		url := fmt.Sprintf("/cloud/project/%s/region/%s/storage", c.serviceName, region)
		if err := c.c.GetWithContext(ctx, url, &conts); err != nil {
			continue // région sans stockage S3 / non applicable : ignorée
		}
		for _, ct := range conts {
			if ct.Name == "" || seen[ct.Name] {
				continue
			}
			seen[ct.Name] = true
			out = append(out, Bucket{Name: ct.Name, Region: region})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// userPolicy est le corps de requête/réponse de l'endpoint policy.
type userPolicy struct {
	Policy string `json:"policy"`
}

// GetUserPolicy renvoie le document de policy JSON de l'utilisateur.
// present=false si aucune policy n'est attachée (404 ou policy vide).
func (c *Client) GetUserPolicy(ctx context.Context, userID int) (raw []byte, present bool, err error) {
	var p userPolicy
	url := fmt.Sprintf("/cloud/project/%s/user/%d/policy", c.serviceName, userID)
	if err := c.c.GetWithContext(ctx, url, &p); err != nil {
		var apiErr *ovh.APIError
		if errors.As(err, &apiErr) && apiErr.Code == 404 {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("ovhapi: GetUserPolicy user=%d: %w", userID, err)
	}
	if p.Policy == "" {
		return nil, false, nil
	}
	return []byte(p.Policy), true, nil
}

// PutUserPolicy applique le document de policy JSON à l'utilisateur.
func (c *Client) PutUserPolicy(ctx context.Context, userID int, doc []byte) error {
	url := fmt.Sprintf("/cloud/project/%s/user/%d/policy", c.serviceName, userID)
	body := userPolicy{Policy: string(doc)}
	if err := c.c.PostWithContext(ctx, url, body, nil); err != nil {
		return fmt.Errorf("ovhapi: PutUserPolicy user=%d: %w", userID, err)
	}
	return nil
}
