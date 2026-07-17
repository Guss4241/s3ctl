package config

import (
	"bytes"
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Defaults appliqués quand le champ est absent du fichier.
const (
	defaultAddr     = ":8080"
	defaultBranch   = "main"
	defaultCacheDir = "/var/lib/s3ctl/repo"
	defaultUsername = "admin"
)

// Load lit le fichier YAML, applique l'overlay d'environnement, résout les
// secrets et valide. Toute référence de secret non résolvable est une erreur
// fatale au démarrage (fail-fast).
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("lecture config %s: %w", path, err)
	}

	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true) // refuse les clés inconnues : typo = erreur explicite
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}

	applyDefaults(&c)
	applyEnvOverlay(&c)
	if err := resolveSecrets(&c); err != nil {
		return nil, err
	}
	if err := validate(&c); err != nil {
		return nil, err
	}
	return &c, nil
}

func applyDefaults(c *Config) {
	if c.Server.Addr == "" {
		c.Server.Addr = defaultAddr
	}
	if c.Auth.Username == "" {
		c.Auth.Username = defaultUsername
	}
	if c.Git.Branch == "" {
		c.Git.Branch = defaultBranch
	}
	if c.Git.CacheDir == "" {
		c.Git.CacheDir = defaultCacheDir
	}
	if c.Git.AuthorName == "" {
		c.Git.AuthorName = "s3ctl"
	}
	if c.Git.AuthorEmail == "" {
		c.Git.AuthorEmail = "s3ctl@localhost"
	}
	if c.Auth.OIDC.Enabled {
		if len(c.Auth.OIDC.Scopes) == 0 {
			c.Auth.OIDC.Scopes = []string{"openid", "profile", "email"}
		}
		if c.Auth.OIDC.GroupsClaim == "" {
			c.Auth.OIDC.GroupsClaim = "groups"
		}
	}
}

// applyEnvOverlay : quelques réglages non-secrets pilotables par env (pratique en conteneur).
func applyEnvOverlay(c *Config) {
	if v := os.Getenv("S3CTL_ADDR"); v != "" {
		c.Server.Addr = v
	}
}

// resolveSecrets lit les valeurs sensibles depuis l'environnement d'après les
// champs `...Env`. Une référence déclarée mais vide en env est une erreur.
func resolveSecrets(c *Config) error {
	var err error
	// Le mot de passe admin n'est requis que si l'auth locale est active.
	if c.Auth.LocalOn() {
		if c.Auth.Password, err = requireEnv("auth.passwordEnv", c.Auth.PasswordEnv); err != nil {
			return err
		}
	}
	// Client secret OIDC : optionnel (client public = PKCE seul).
	if c.Auth.OIDC.Enabled && c.Auth.OIDC.ClientSecretEnv != "" {
		if c.Auth.OIDC.ClientSecret, err = requireEnv("auth.oidc.clientSecretEnv", c.Auth.OIDC.ClientSecretEnv); err != nil {
			return err
		}
	}
	if c.Session.Secret, err = requireEnv("session.secretEnv", c.Session.SecretEnv); err != nil {
		return err
	}
	// Le token git est optionnel (repo public ou lecture seule anonyme).
	if c.Git.TokenEnv != "" {
		if c.Git.Token, err = requireEnv("git.tokenEnv", c.Git.TokenEnv); err != nil {
			return err
		}
	}
	for i := range c.Accounts {
		a := &c.Accounts[i]
		switch a.EffectiveType() {
		case TypeS3:
			if a.AccessKey, err = requireEnv(fmt.Sprintf("accounts[%s].accessKeyEnv", a.ID), a.AccessKeyEnv); err != nil {
				return err
			}
			if a.SecretKey, err = requireEnv(fmt.Sprintf("accounts[%s].secretKeyEnv", a.ID), a.SecretKeyEnv); err != nil {
				return err
			}
		case TypeOVHAPI:
			if a.AppKey, err = requireEnv(fmt.Sprintf("accounts[%s].appKeyEnv", a.ID), a.AppKeyEnv); err != nil {
				return err
			}
			if a.AppSecret, err = requireEnv(fmt.Sprintf("accounts[%s].appSecretEnv", a.ID), a.AppSecretEnv); err != nil {
				return err
			}
			if a.ConsumerKey, err = requireEnv(fmt.Sprintf("accounts[%s].consumerKeyEnv", a.ID), a.ConsumerKeyEnv); err != nil {
				return err
			}
		}
	}
	return nil
}

// requireEnv exige que `field` référence une variable d'env non vide.
func requireEnv(field, envName string) (string, error) {
	if envName == "" {
		return "", fmt.Errorf("config: %s doit référencer une variable d'environnement", field)
	}
	v := os.Getenv(envName)
	if v == "" {
		return "", fmt.Errorf("config: variable d'environnement %s (référencée par %s) est absente ou vide", envName, field)
	}
	return v, nil
}

func validate(c *Config) error {
	if len(c.Accounts) == 0 {
		return fmt.Errorf("config: au moins un compte S3 doit être défini")
	}
	seen := make(map[string]bool, len(c.Accounts))
	for _, a := range c.Accounts {
		if a.ID == "" {
			return fmt.Errorf("config: un compte n'a pas d'id")
		}
		if seen[a.ID] {
			return fmt.Errorf("config: id de compte dupliqué: %q", a.ID)
		}
		seen[a.ID] = true
		switch a.EffectiveType() {
		case TypeS3:
			if a.Endpoint == "" {
				return fmt.Errorf("config: compte s3 %q sans endpoint", a.ID)
			}
			if a.Region == "" {
				return fmt.Errorf("config: compte s3 %q sans region (requise pour la signature SigV4)", a.ID)
			}
		case TypeOVHAPI:
			if a.ServiceName == "" {
				return fmt.Errorf("config: compte ovhapi %q sans serviceName (ID projet)", a.ID)
			}
		default:
			return fmt.Errorf("config: compte %q type inconnu %q (attendu s3|ovhapi)", a.ID, a.Type)
		}
	}
	if c.Git.RepoURL != "" && c.Git.CacheDir == "" {
		return fmt.Errorf("config: git.cacheDir requis quand git.repoUrl est défini")
	}
	if err := validateAuth(c); err != nil {
		return err
	}
	return nil
}

// validateAuth garantit qu'au moins une méthode d'authentification est active et
// que la config OIDC est complète quand elle est activée.
func validateAuth(c *Config) error {
	o := c.Auth.OIDC
	if !c.Auth.LocalOn() && !o.Enabled {
		return fmt.Errorf("config: aucune méthode d'authentification active (auth.localEnabled=false et auth.oidc.enabled=false)")
	}
	if o.Enabled {
		if o.Issuer == "" {
			return fmt.Errorf("config: auth.oidc.issuer requis quand oidc.enabled")
		}
		if o.ClientID == "" {
			return fmt.Errorf("config: auth.oidc.clientId requis quand oidc.enabled")
		}
		if o.RedirectURL == "" {
			return fmt.Errorf("config: auth.oidc.redirectUrl requis quand oidc.enabled")
		}
	}
	return nil
}
