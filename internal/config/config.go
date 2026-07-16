// Package config charge la configuration de s3ctl depuis un fichier YAML, avec
// overlay d'environnement et résolution des secrets.
//
// Principe de sécurité : le fichier de config ne contient JAMAIS de secret, mais
// des *références* à des variables d'environnement (champs `...Env`). Les valeurs
// réelles (clés S3, token git, secret de session) sont lues depuis l'env au
// chargement et conservées en mémoire uniquement — jamais loggées, jamais
// sérialisées.
package config

import (
	"s3ctl/internal/normalize"
)

// Config est la configuration résolue de l'application.
type Config struct {
	Server   ServerConfig    `yaml:"server"`
	Auth     AuthConfig      `yaml:"auth"`
	Session  SessionConfig   `yaml:"session"`
	Git      GitConfig       `yaml:"git"`
	Accounts []AccountConfig `yaml:"accounts"`
}

// ServerConfig : paramètres du serveur HTTP.
type ServerConfig struct {
	Addr string `yaml:"addr"`
}

// AuthConfig : authentification locale (MVP). Le mot de passe vient de l'env.
type AuthConfig struct {
	Username    string `yaml:"username"`
	PasswordEnv string `yaml:"passwordEnv"`

	Password string `yaml:"-"` // résolu depuis l'env, non sérialisé
}

// SessionConfig : secret de signature des cookies de session.
type SessionConfig struct {
	SecretEnv string `yaml:"secretEnv"`

	Secret string `yaml:"-"` // résolu depuis l'env
}

// GitConfig : dépôt déclaratif de l'état désiré.
type GitConfig struct {
	RepoURL  string `yaml:"repoUrl"`
	Branch   string `yaml:"branch"`
	TokenEnv string `yaml:"tokenEnv"`
	CacheDir string `yaml:"cacheDir"`

	// Auto-pull paresseux : avant un calcul de drift, si le dernier pull date de
	// plus de PullTTLSeconds, on pull d'abord. 0 = défaut (600s / 10 min).
	// Négatif = désactivé (refresh manuel uniquement via le bouton ↻).
	PullTTLSeconds int `yaml:"pullTtlSeconds"`

	// Write-back : signature des commits.
	AuthorName  string `yaml:"authorName"`
	AuthorEmail string `yaml:"authorEmail"`

	// Ouverture de PR (optionnel). Provider "github" ; owner/repo déduits de
	// repoUrl si non fournis.
	Provider  string `yaml:"provider"` // "" | "github"
	RepoOwner string `yaml:"repoOwner"`
	RepoName  string `yaml:"repoName"`

	Token string `yaml:"-"` // résolu depuis l'env
}

// Types de backend supportés.
const (
	TypeS3     = "s3"     // S3-compatible (AWS, MinIO, OVH High Performance) : cibles = buckets
	TypeOVHAPI = "ovhapi" // API OVH Public Cloud : cibles = utilisateurs (user access policies)
)

// AccountConfig : un compte cible. Selon Type, ce sont soit des paramètres S3,
// soit des paramètres de l'API OVH Public Cloud.
type AccountConfig struct {
	ID        string          `yaml:"id"`
	Type      string          `yaml:"type"` // "s3" (défaut) | "ovhapi"
	Normalize NormalizeConfig `yaml:"normalize"`

	// --- Type s3 ---
	Endpoint           string `yaml:"endpoint"`
	Region             string `yaml:"region"`
	PathStyle          bool   `yaml:"pathStyle"`
	InsecureSkipVerify bool   `yaml:"insecureSkipVerify"` // réservé au MinIO local
	AccessKeyEnv       string `yaml:"accessKeyEnv"`
	SecretKeyEnv       string `yaml:"secretKeyEnv"`

	// --- Type ovhapi ---
	EndpointAPI    string `yaml:"endpointApi"` // ex. "ovh-eu"
	ServiceName    string `yaml:"serviceName"` // ID projet Public Cloud
	AppKeyEnv      string `yaml:"appKeyEnv"`
	AppSecretEnv   string `yaml:"appSecretEnv"`
	ConsumerKeyEnv string `yaml:"consumerKeyEnv"`

	// Secrets résolus depuis l'env (jamais sérialisés).
	AccessKey   string `yaml:"-"`
	SecretKey   string `yaml:"-"`
	AppKey      string `yaml:"-"`
	AppSecret   string `yaml:"-"`
	ConsumerKey string `yaml:"-"`
}

// EffectiveType renvoie le type avec défaut "s3".
func (a AccountConfig) EffectiveType() string {
	if a.Type == "" {
		return TypeS3
	}
	return a.Type
}

// NormalizeConfig : options de canonicalisation, par compte (défauts conservateurs).
type NormalizeConfig struct {
	FoldWildcardPrincipal bool `yaml:"foldWildcardPrincipal"`
	IgnoreSid             bool `yaml:"ignoreSid"`
	IgnoreCORSID          bool `yaml:"ignoreCorsId"`
}

// Options convertit vers les options du package normalize.
func (n NormalizeConfig) Options() normalize.Options {
	return normalize.Options{
		FoldWildcardPrincipal: n.FoldWildcardPrincipal,
		IgnoreSid:             n.IgnoreSid,
		IgnoreCORSID:          n.IgnoreCORSID,
	}
}

// Account renvoie le compte d'ID donné, ou false s'il n'existe pas.
func (c *Config) Account(id string) (AccountConfig, bool) {
	for _, a := range c.Accounts {
		if a.ID == id {
			return a, true
		}
	}
	return AccountConfig{}, false
}
