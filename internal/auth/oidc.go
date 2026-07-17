package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"s3ctl/internal/config"
)

// OIDCProvider encapsule un fournisseur OpenID Connect générique (Authorization
// Code + PKCE). Il ne dépend d'aucun IdP en particulier : la découverte se fait
// via l'issuer (`/.well-known/openid-configuration`). L'ID token est vérifié
// (signature JWKS, iss, aud, exp) puis l'identité + les groupes sont extraits des
// claims. Une gate d'autorisation optionnelle par groupe peut restreindre l'accès.
type OIDCProvider struct {
	oauth2   oauth2.Config
	verifier *oidc.IDTokenVerifier

	usernameClaim string
	groupsClaim   string
	allowedGroups map[string]struct{}
}

// Identity est le résultat d'une authentification OIDC réussie.
type Identity struct {
	Actor  string
	Groups []string
}

// NewOIDC construit le provider par découverte de l'issuer. Le contexte sert à la
// requête de discovery (le keyset JWKS est ensuite rafraîchi automatiquement).
func NewOIDC(ctx context.Context, c config.OIDCConfig) (*OIDCProvider, error) {
	prov, err := oidc.NewProvider(ctx, c.Issuer)
	if err != nil {
		return nil, fmt.Errorf("oidc: découverte de l'issuer %q: %w", c.Issuer, err)
	}
	allowed := make(map[string]struct{}, len(c.AllowedGroups))
	for _, g := range c.AllowedGroups {
		allowed[g] = struct{}{}
	}
	return &OIDCProvider{
		oauth2: oauth2.Config{
			ClientID:     c.ClientID,
			ClientSecret: c.ClientSecret, // vide = client public (PKCE)
			Endpoint:     prov.Endpoint(),
			RedirectURL:  c.RedirectURL,
			Scopes:       c.Scopes,
		},
		verifier:      prov.Verifier(&oidc.Config{ClientID: c.ClientID}),
		usernameClaim: c.UsernameClaim,
		groupsClaim:   c.GroupsClaim,
		allowedGroups: allowed,
	}, nil
}

// AuthCodeURL construit l'URL d'autorisation vers l'IdP, avec state, nonce et
// challenge PKCE (S256).
func (p *OIDCProvider) AuthCodeURL(state, nonce, pkceVerifier string) string {
	return p.oauth2.AuthCodeURL(state,
		oidc.Nonce(nonce),
		oauth2.S256ChallengeOption(pkceVerifier),
	)
}

// Exchange échange le code contre des tokens, vérifie l'ID token (dont le nonce),
// extrait l'identité et applique la gate de groupe. Retourne une erreur si la
// vérification échoue ou si l'utilisateur n'est pas autorisé.
func (p *OIDCProvider) Exchange(ctx context.Context, code, pkceVerifier, nonce string) (Identity, error) {
	tok, err := p.oauth2.Exchange(ctx, code, oauth2.VerifierOption(pkceVerifier))
	if err != nil {
		return Identity{}, fmt.Errorf("oidc: échange du code: %w", err)
	}
	rawID, ok := tok.Extra("id_token").(string)
	if !ok || rawID == "" {
		return Identity{}, fmt.Errorf("oidc: réponse sans id_token")
	}
	idToken, err := p.verifier.Verify(ctx, rawID)
	if err != nil {
		return Identity{}, fmt.Errorf("oidc: vérification de l'id_token: %w", err)
	}
	if idToken.Nonce != nonce {
		return Identity{}, fmt.Errorf("oidc: nonce invalide (rejeu potentiel)")
	}
	var claims map[string]any
	if err := idToken.Claims(&claims); err != nil {
		return Identity{}, fmt.Errorf("oidc: lecture des claims: %w", err)
	}

	actor := pickUsername(claims, p.usernameClaim, idToken.Subject)
	groups := extractGroups(claims, p.groupsClaim)
	if !p.groupAllowed(groups) {
		return Identity{}, fmt.Errorf("oidc: utilisateur %q non autorisé (groupe requis absent)", actor)
	}
	return Identity{Actor: actor, Groups: groups}, nil
}

func (p *OIDCProvider) groupAllowed(groups []string) bool {
	if len(p.allowedGroups) == 0 {
		return true // pas de filtre : toute identité authentifiée passe
	}
	for _, g := range groups {
		if _, ok := p.allowedGroups[g]; ok {
			return true
		}
	}
	return false
}

// pickUsername choisit l'actor : claim configuré, sinon preferred_username, email,
// et sub en dernier recours.
func pickUsername(claims map[string]any, configured, sub string) string {
	order := []string{configured, "preferred_username", "email"}
	for _, key := range order {
		if key == "" {
			continue
		}
		if v, ok := claims[key].(string); ok && v != "" {
			return v
		}
	}
	return sub
}

// extractGroups lit le claim de groupes (tableau de strings ou string unique).
func extractGroups(claims map[string]any, key string) []string {
	if key == "" {
		return nil
	}
	switch v := claims[key].(type) {
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case string:
		if v == "" {
			return nil
		}
		return []string{v}
	default:
		return nil
	}
}

// --- Cookie d'état du flux (state + nonce + verifier PKCE), signé et éphémère ---

// FlowState porte les valeurs à corréler entre /login et /callback. Stocké dans un
// cookie signé (HMAC) et court : l'app reste sans état serveur (multi-replica OK).
type FlowState struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Expiry   int64  `json:"e"`
}

// FlowCodec signe/vérifie le cookie d'état du flux OIDC avec le secret partagé.
type FlowCodec struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

// NewFlowCodec construit le codec (TTL typique : quelques minutes).
func NewFlowCodec(secret string, ttl time.Duration) *FlowCodec {
	return &FlowCodec{secret: []byte(secret), ttl: ttl, now: time.Now}
}

// New génère un FlowState frais (state/nonce/verifier aléatoires).
func (c *FlowCodec) New() (FlowState, string, error) {
	state, err := randToken()
	if err != nil {
		return FlowState{}, "", err
	}
	nonce, err := randToken()
	if err != nil {
		return FlowState{}, "", err
	}
	verifier := oauth2.GenerateVerifier()
	fs := FlowState{State: state, Nonce: nonce, Verifier: verifier, Expiry: c.now().Add(c.ttl).Unix()}
	enc, err := c.encode(fs)
	if err != nil {
		return FlowState{}, "", err
	}
	return fs, enc, nil
}

func (c *FlowCodec) encode(fs FlowState) (string, error) {
	payload, err := json.Marshal(fs)
	if err != nil {
		return "", err
	}
	b64 := base64.RawURLEncoding.EncodeToString(payload)
	return b64 + "." + c.mac(b64), nil
}

// Decode vérifie la signature et l'expiration, et renvoie le FlowState.
func (c *FlowCodec) Decode(token string) (FlowState, bool) {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return FlowState{}, false
	}
	if !hmac.Equal([]byte(parts[1]), []byte(c.mac(parts[0]))) {
		return FlowState{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return FlowState{}, false
	}
	var fs FlowState
	if err := json.Unmarshal(raw, &fs); err != nil {
		return FlowState{}, false
	}
	if c.now().Unix() > fs.Expiry {
		return FlowState{}, false
	}
	return fs, true
}

func (c *FlowCodec) mac(b64 string) string {
	m := hmac.New(sha256.New, c.secret)
	m.Write([]byte(b64))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func randToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
