// Package httpapi expose l'API REST de s3ctl : authentification, lecture
// (live/désiré/drift) et écriture (flux apply preview -> confirm -> apply ->
// read-back -> audit). Le routage utilise le mux standard (Go 1.22+).
package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"net/http"
	"time"

	"s3ctl/internal/audit"
	"s3ctl/internal/auth"
	"s3ctl/internal/config"
	"s3ctl/internal/gitsvc"
	"s3ctl/internal/model"
	"s3ctl/internal/provider"
)

// Providers route un compte vers son Provider (moquable en test).
type Providers interface {
	Get(account string) (provider.Provider, bool)
}

// Git est le sous-ensemble de gitsvc.Repo utilisé par l'API.
type Git interface {
	Enabled() bool
	Pull(ctx context.Context) (string, error)
	EnsureFresh(ctx context.Context) error
	Head() (string, error)
	ReadDesired(account, group, target string, kind model.Kind) ([]byte, bool, error)
	ListManaged() ([]gitsvc.ManagedTarget, error)
	SaveDesired(ctx context.Context, account, group, target string, kind model.Kind, doc []byte, branch, message string, openPR bool, prTitle, prBody string) (gitsvc.SaveResult, error)
	SaveMany(ctx context.Context, files []gitsvc.DesiredFile, branch, message string, openPR bool, prTitle, prBody string) (gitsvc.SaveResult, error)
}

// freshenGit déclenche un pull paresseux (TTL) avant un calcul de drift.
// Best-effort : une erreur est loggée mais n'interrompt pas la requête — on
// retombe sur l'état du clone local.
func (s *Server) freshenGit(ctx context.Context) {
	if err := s.git.EnsureFresh(ctx); err != nil {
		log.Printf("git: auto-pull échoué (on continue sur le cache): %v", err)
	}
}

// Server porte les dépendances et construit le handler HTTP.
type Server struct {
	cfg          *config.Config
	providers    Providers
	git          Git
	audit        audit.Recorder
	authn        auth.Authenticator
	sessions     *auth.SessionManager
	oidc         *auth.OIDCProvider // nil si OIDC désactivé
	oidcFlow     *auth.FlowCodec    // codec du cookie d'état (si OIDC actif)
	cookieSecure bool
	secret       []byte // tokens confirm/CSRF (réutilise le secret de session)
	version      string
	web          http.Handler
	now          func() time.Time
}

// Deps regroupe les dépendances d'un Server.
type Deps struct {
	Config       *config.Config
	Providers    Providers
	Git          Git
	Audit        audit.Recorder
	Authn        auth.Authenticator
	Sessions     *auth.SessionManager
	OIDC         *auth.OIDCProvider // optionnel
	CookieSecure bool
	Secret       string
	Version      string
	Web          http.Handler // SPA embarquée (optionnelle)
}

// NewServer construit le serveur.
func NewServer(d Deps) *Server {
	s := &Server{
		cfg:          d.Config,
		providers:    d.Providers,
		git:          d.Git,
		audit:        d.Audit,
		authn:        d.Authn,
		sessions:     d.Sessions,
		oidc:         d.OIDC,
		cookieSecure: d.CookieSecure,
		secret:       []byte(d.Secret),
		version:      d.Version,
		web:          d.Web,
		now:          time.Now,
	}
	if d.OIDC != nil {
		// Cookie d'état du flux OIDC : signé avec le même secret, TTL court.
		s.oidcFlow = auth.NewFlowCodec(d.Secret, 10*time.Minute)
	}
	return s
}

// ctxKey pour l'identité authentifiée.
type ctxKey string

const actorKey ctxKey = "actor"

// Handler construit le routeur complet avec middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Public.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /version", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]string{"version": s.version})
	})
	mux.HandleFunc("GET /api/auth/config", s.handleAuthConfig)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	if s.oidc != nil {
		mux.HandleFunc("GET /api/auth/oidc/login", s.handleOIDCLogin)
		mux.HandleFunc("GET /api/auth/oidc/callback", s.handleOIDCCallback)
	}

	// Protégé (auth requise ; CSRF sur les mutations).
	prot := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, s.requireAuth(h)) }
	prot("GET /api/auth/me", s.handleMe)
	prot("GET /api/accounts", s.handleAccounts)
	prot("GET /api/accounts/{acct}/targets", s.handleTargets)
	prot("GET /api/accounts/{acct}/targets/{target}/live/{kind}", s.handleLive)
	prot("GET /api/accounts/{acct}/targets/{target}/desired/{kind}", s.handleDesired)
	prot("GET /api/accounts/{acct}/targets/{target}/drift", s.handleDrift)
	prot("POST /api/accounts/{acct}/targets/{target}/apply/preview", s.handleApplyPreview)
	prot("POST /api/accounts/{acct}/targets/{target}/apply", s.handleApply)
	prot("POST /api/accounts/{acct}/targets/{target}/apply/delete", s.handleApplyDelete)
	prot("POST /api/accounts/{acct}/targets/{target}/git/save", s.handleGitSave)
	prot("GET /api/accounts/{acct}/overview", s.handleOverview)
	prot("GET /api/accounts/{acct}/bucketview", s.handleBucketList)
	prot("GET /api/accounts/{acct}/bucketview/{bucket}/access", s.handleBucketAccess)
	prot("POST /api/accounts/{acct}/git/save-all", s.handleGitSaveAll)
	prot("POST /api/accounts/{acct}/apply-all-from-git", s.handleApplyAllFromGit)
	prot("POST /api/git/refresh", s.handleGitRefresh)
	prot("GET /api/managed", s.handleManaged)
	prot("GET /api/audit", s.handleAudit)

	// SPA embarquée en repli (les patterns /api et /healthz sont plus spécifiques
	// et gardent la priorité). Sans SPA, "/" renvoie un message JSON.
	if s.web != nil {
		mux.Handle("/", s.web)
	} else {
		mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]string{"service": "s3ctl", "ui": "non embarquée"})
		})
	}

	return s.recoverMW(s.logMW(mux))
}

// --- middleware ---

func (s *Server) recoverMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("httpapi: panic: %v", rec)
				writeError(w, http.StatusInternalServerError, "erreur interne")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) logMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := s.now()
		next.ServeHTTP(w, r)
		log.Printf("httpapi: %s %s (%s)", r.Method, r.URL.Path, s.now().Sub(start))
	})
}

// requireAuth vérifie la session et, pour les méthodes mutantes, le token CSRF.
func (s *Server) requireAuth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor, ok := s.sessions.Verify(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "non authentifié")
			return
		}
		if isMutating(r.Method) {
			if !hmac.Equal([]byte(r.Header.Get("X-CSRF-Token")), []byte(s.csrfToken(actor))) {
				writeError(w, http.StatusForbidden, "token CSRF invalide ou absent")
				return
			}
		}
		ctx := context.WithValue(r.Context(), actorKey, actor)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func isMutating(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func actorOf(r *http.Request) string {
	if v, ok := r.Context().Value(actorKey).(string); ok {
		return v
	}
	return ""
}

// csrfToken dérive un token CSRF stable par actor (double-submit via header).
func (s *Server) csrfToken(actor string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte("csrf|" + actor))
	return hex.EncodeToString(mac.Sum(nil))
}

// providerFor résout le provider d'un compte, en écrivant 404 si inconnu.
func (s *Server) providerFor(w http.ResponseWriter, account string) (provider.Provider, bool) {
	p, ok := s.providers.Get(account)
	if !ok {
		writeError(w, http.StatusNotFound, "compte inconnu")
		return nil, false
	}
	return p, true
}
