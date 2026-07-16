package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLocalAuthenticate(t *testing.T) {
	l := NewLocal("kevin", "s3cr3t")
	if actor, ok := l.Authenticate("kevin", "s3cr3t"); !ok || actor != "kevin" {
		t.Errorf("auth valide échoue: actor=%q ok=%v", actor, ok)
	}
	if _, ok := l.Authenticate("kevin", "wrong"); ok {
		t.Error("mauvais mot de passe accepté")
	}
	if _, ok := l.Authenticate("mallory", "s3cr3t"); ok {
		t.Error("mauvais utilisateur accepté")
	}
}

func TestSessionRoundTrip(t *testing.T) {
	sm := NewSessionManager("super-secret", time.Hour, false)

	rec := httptest.NewRecorder()
	sm.Issue(rec, "kevin")
	cookie := rec.Result().Cookies()[0]

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookie)
	if actor, ok := sm.Verify(req); !ok || actor != "kevin" {
		t.Errorf("session valide rejetée: actor=%q ok=%v", actor, ok)
	}
}

func TestSessionExpiry(t *testing.T) {
	sm := NewSessionManager("super-secret", time.Hour, false)
	base := time.Unix(1_700_000_000, 0)
	sm.now = func() time.Time { return base }

	rec := httptest.NewRecorder()
	sm.Issue(rec, "kevin")
	cookie := rec.Result().Cookies()[0]

	// Avance le temps au-delà du TTL.
	sm.now = func() time.Time { return base.Add(2 * time.Hour) }
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookie)
	if _, ok := sm.Verify(req); ok {
		t.Error("session expirée acceptée")
	}
}

func TestSessionTamperRejected(t *testing.T) {
	sm := NewSessionManager("super-secret", time.Hour, false)
	rec := httptest.NewRecorder()
	sm.Issue(rec, "kevin")
	cookie := rec.Result().Cookies()[0]
	cookie.Value += "x" // altération

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookie)
	if _, ok := sm.Verify(req); ok {
		t.Error("session altérée acceptée")
	}

	// Secret différent -> rejet.
	other := NewSessionManager("autre-secret", time.Hour, false)
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.AddCookie(rec.Result().Cookies()[0])
	if _, ok := other.Verify(req2); ok {
		t.Error("session signée par un autre secret acceptée")
	}
}
