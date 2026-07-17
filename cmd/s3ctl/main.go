// Command s3ctl est le point d'entrée du plan de contrôle GitOps pour les
// policies/CORS de buckets S3 (OVH, MinIO, AWS).
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"s3ctl/internal/audit"
	"s3ctl/internal/auth"
	"s3ctl/internal/config"
	"s3ctl/internal/gitsvc"
	"s3ctl/internal/httpapi"
	"s3ctl/internal/provider"
	"s3ctl/internal/web"
)

// version est surchargée au build via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	configPath := flag.String("config", envOr("S3CTL_CONFIG", "config.yaml"), "chemin du fichier de configuration YAML")
	auditLog := flag.String("audit-log", envOr("S3CTL_AUDIT_LOG", "data/audit.jsonl"), "chemin du journal d'audit JSONL")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	// Services.
	registry, err := provider.NewRegistry(cfg)
	if err != nil {
		log.Fatalf("providers: %v", err)
	}
	repo := gitsvc.NewRepo(cfg.Git)
	if repo.Enabled() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		if err := repo.Ensure(ctx); err != nil {
			log.Printf("git: clone/ouverture impossible (%v) — l'app démarre quand même en mode dégradé", err)
		}
		cancel()
	}

	aud, err := audit.NewJSONL(*auditLog)
	if err != nil {
		log.Fatalf("audit: %v", err)
	}

	secure := envOr("S3CTL_COOKIE_SECURE", "false") == "true"
	sessions := auth.NewSessionManager(cfg.Session.Secret, 12*time.Hour, secure)
	authn := auth.NewLocal(cfg.Auth.Username, cfg.Auth.Password)

	// OIDC (optionnel) : découverte de l'issuer au démarrage.
	var oidcProvider *auth.OIDCProvider
	if cfg.Auth.OIDC.Enabled {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		oidcProvider, err = auth.NewOIDC(ctx, cfg.Auth.OIDC)
		cancel()
		if err != nil {
			log.Fatalf("oidc: %v", err)
		}
		log.Printf("auth: OIDC activé (issuer=%s, local=%v)", cfg.Auth.OIDC.Issuer, cfg.Auth.LocalOn())
	}

	spa, err := web.Handler()
	if err != nil {
		log.Printf("web: SPA indisponible (%v) — l'API reste servie", err)
	}

	srv := httpapi.NewServer(httpapi.Deps{
		Config:       cfg,
		Providers:    registry,
		Git:          repo,
		Audit:        aud,
		Authn:        authn,
		Sessions:     sessions,
		OIDC:         oidcProvider,
		CookieSecure: secure,
		Secret:       cfg.Session.Secret,
		Version:      version,
		Web:          spa,
	})

	httpServer := &http.Server{
		Addr:              cfg.Server.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Démarrage + arrêt propre.
	go func() {
		log.Printf("s3ctl %s — écoute sur %s (%d compte(s), git=%v)", version, cfg.Server.Addr, len(cfg.Accounts), repo.Enabled())
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("serveur: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	log.Println("arrêt en cours…")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		log.Printf("arrêt: %v", err)
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
