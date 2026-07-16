package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SessionManager émet et vérifie des sessions via un cookie signé (HMAC-SHA256).
// Aucun stockage serveur : l'app reste stateless.
type SessionManager struct {
	secret     []byte
	cookieName string
	ttl        time.Duration
	secure     bool
	now        func() time.Time // injectable pour les tests
}

// NewSessionManager construit le gestionnaire. `secure` met le flag Secure sur
// le cookie (à activer derrière TLS).
func NewSessionManager(secret string, ttl time.Duration, secure bool) *SessionManager {
	return &SessionManager{
		secret:     []byte(secret),
		cookieName: "s3ctl_session",
		ttl:        ttl,
		secure:     secure,
		now:        time.Now,
	}
}

// token = base64url(actor "|" expiryUnix) "." base64url(hmac)
func (s *SessionManager) sign(payload string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + sig
}

func (s *SessionManager) verifyToken(token string) (actor string, ok bool) {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return "", false
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", false
	}
	// Recalcule la signature attendue et compare en temps constant.
	expected := s.sign(string(payloadBytes))
	expectedSig := strings.SplitN(expected, ".", 2)[1]
	if !hmac.Equal([]byte(parts[1]), []byte(expectedSig)) {
		return "", false
	}
	payload := string(payloadBytes)
	sep := strings.LastIndex(payload, "|")
	if sep < 0 {
		return "", false
	}
	actor = payload[:sep]
	expUnix, err := strconv.ParseInt(payload[sep+1:], 10, 64)
	if err != nil {
		return "", false
	}
	if s.now().Unix() > expUnix {
		return "", false // expiré
	}
	return actor, true
}

// Issue pose le cookie de session pour `actor`.
func (s *SessionManager) Issue(w http.ResponseWriter, actor string) {
	exp := s.now().Add(s.ttl)
	payload := fmt.Sprintf("%s|%d", actor, exp.Unix())
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName,
		Value:    s.sign(payload),
		Path:     "/",
		Expires:  exp,
		HttpOnly: true,
		Secure:   s.secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// Verify extrait et valide la session depuis la requête.
func (s *SessionManager) Verify(r *http.Request) (actor string, ok bool) {
	c, err := r.Cookie(s.cookieName)
	if err != nil {
		return "", false
	}
	return s.verifyToken(c.Value)
}

// Clear supprime le cookie de session.
func (s *SessionManager) Clear(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.secure,
		SameSite: http.SameSiteLaxMode,
	})
}
