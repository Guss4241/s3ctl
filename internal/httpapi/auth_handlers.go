package httpapi

import "net/http"

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type meResponse struct {
	Actor     string `json:"actor"`
	CSRFToken string `json:"csrfToken"`
}

// handleLogin authentifie et pose la session ; renvoie l'identité + le token CSRF.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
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
