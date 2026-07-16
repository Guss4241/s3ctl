package auth

import "crypto/subtle"

// Local authentifie un unique administrateur dont les identifiants viennent de
// la configuration (mot de passe résolu depuis l'environnement).
type Local struct {
	username string
	password string
}

// NewLocal construit l'authenticator local.
func NewLocal(username, password string) *Local {
	return &Local{username: username, password: password}
}

// Authenticate compare en temps constant. L'actor renvoyé est le username.
func (l *Local) Authenticate(username, password string) (string, bool) {
	uOK := subtle.ConstantTimeCompare([]byte(username), []byte(l.username)) == 1
	pOK := subtle.ConstantTimeCompare([]byte(password), []byte(l.password)) == 1
	if uOK && pOK {
		return l.username, true
	}
	return "", false
}
