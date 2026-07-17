package httpapi

import (
	"net/http"
	"net/url"
	"time"
)

const oidcFlowCookie = "s3ctl_oidc_flow"

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type meResponse struct {
	Actor     string `json:"actor"`
	CSRFToken string `json:"csrfToken"`
}

// authConfigResponse décrit à la SPA les méthodes d'authentification disponibles,
// pour qu'elle affiche le bon écran de connexion (formulaire local et/ou SSO).
type authConfigResponse struct {
	Local bool `json:"local"`
	OIDC  bool `json:"oidc"`
	// OIDCLabel : libellé du bouton SSO (nom d'affichage du fournisseur).
	OIDCLabel string `json:"oidcLabel,omitempty"`
}

// handleAuthConfig (public) renvoie les méthodes d'auth actives.
func (s *Server) handleAuthConfig(w http.ResponseWriter, _ *http.Request) {
	resp := authConfigResponse{
		Local: s.cfg.Auth.LocalOn(),
		OIDC:  s.oidc != nil,
	}
	if resp.OIDC {
		resp.OIDCLabel = s.cfg.Auth.OIDC.DisplayName()
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleLogin authentifie (auth locale) et pose la session ; renvoie l'identité + le token CSRF.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.Auth.LocalOn() {
		writeError(w, http.StatusForbidden, "authentification locale désactivée")
		return
	}
	var req loginRequest
	if !readJSON(w, r, &req) {
		return
	}
	actor, ok := s.authn.Authenticate(req.Username, req.Password)
	if !ok {
		writeError(w, http.StatusUnauthorized, "identifiants invalides")
		return
	}
	s.sessions.Issue(w, actor)
	writeJSON(w, http.StatusOK, meResponse{Actor: actor, CSRFToken: s.csrfToken(actor)})
}

// handleLogout efface la session.
func (s *Server) handleLogout(w http.ResponseWriter, _ *http.Request) {
	s.sessions.Clear(w)
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

// handleMe renvoie l'identité courante et le token CSRF à utiliser.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	actor := actorOf(r)
	writeJSON(w, http.StatusOK, meResponse{Actor: actor, CSRFToken: s.csrfToken(actor)})
}

// handleOIDCLogin démarre le flux Authorization Code + PKCE : génère state/nonce/
// verifier, les dépose dans un cookie signé éphémère, et redirige vers l'IdP.
func (s *Server) handleOIDCLogin(w http.ResponseWriter, r *http.Request) {
	fs, cookieVal, err := s.oidcFlow.New()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "oidc: initialisation du flux impossible")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     oidcFlowCookie,
		Value:    cookieVal,
		Path:     "/api/auth/oidc",
		MaxAge:   int((10 * time.Minute).Seconds()),
		HttpOnly: true,
		Secure:   s.cookieSecure,
		SameSite: http.SameSiteLaxMode, // Lax : survit au retour de redirection GET
	})
	http.Redirect(w, r, s.oidc.AuthCodeURL(fs.State, fs.Nonce, fs.Verifier), http.StatusFound)
}

// handleOIDCCallback traite le retour de l'IdP : valide le state, échange le code,
// vérifie l'ID token, pose la session s3ctl, puis redirige vers la SPA.
func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	// Consomme le cookie d'état (toujours l'effacer, quel que soit le résultat).
	s.clearFlowCookie(w)

	c, err := r.Cookie(oidcFlowCookie)
	if err != nil {
		s.redirectAuthError(w, r, "session d'authentification expirée, réessayez")
		return
	}
	fs, ok := s.oidcFlow.Decode(c.Value)
	if !ok {
		s.redirectAuthError(w, r, "état d'authentification invalide")
		return
	}
	if q := r.URL.Query(); q.Get("error") != "" {
		s.redirectAuthError(w, r, "fournisseur: "+q.Get("error"))
		return
	}
	if r.URL.Query().Get("state") != fs.State {
		s.redirectAuthError(w, r, "state invalide (CSRF)")
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		s.redirectAuthError(w, r, "code d'autorisation absent")
		return
	}
	id, err := s.oidc.Exchange(r.Context(), code, fs.Verifier, fs.Nonce)
	if err != nil {
		s.redirectAuthError(w, r, "authentification refusée")
		return
	}
	s.sessions.Issue(w, id.Actor)
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Server) clearFlowCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     oidcFlowCookie,
		Value:    "",
		Path:     "/api/auth/oidc",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// redirectAuthError renvoie l'utilisateur vers la SPA avec un message d'erreur en
// query (jamais de détail sensible : les causes précises restent côté logs).
func (s *Server) redirectAuthError(w http.ResponseWriter, r *http.Request, msg string) {
	http.Redirect(w, r, "/?auth_error="+url.QueryEscape(msg), http.StatusFound)
}
