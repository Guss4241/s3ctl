package auth

import (
	"testing"
	"time"
)

func TestPickUsername(t *testing.T) {
	cases := []struct {
		name       string
		claims     map[string]any
		configured string
		sub        string
		want       string
	}{
		{"claim configuré prioritaire", map[string]any{"login": "kevin", "email": "k@x"}, "login", "sub1", "kevin"},
		{"fallback preferred_username", map[string]any{"preferred_username": "kdc", "email": "k@x"}, "", "sub1", "kdc"},
		{"fallback email", map[string]any{"email": "k@x"}, "", "sub1", "k@x"},
		{"fallback sub", map[string]any{}, "", "sub1", "sub1"},
		{"claim configuré absent -> preferred", map[string]any{"preferred_username": "kdc"}, "login", "sub1", "kdc"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pickUsername(tc.claims, tc.configured, tc.sub); got != tc.want {
				t.Errorf("pickUsername = %q, attendu %q", got, tc.want)
			}
		})
	}
}

func TestExtractGroups(t *testing.T) {
	arr := extractGroups(map[string]any{"groups": []any{"admins", "devs", 42}}, "groups")
	if len(arr) != 2 || arr[0] != "admins" || arr[1] != "devs" {
		t.Errorf("tableau: %v", arr)
	}
	if g := extractGroups(map[string]any{"groups": "solo"}, "groups"); len(g) != 1 || g[0] != "solo" {
		t.Errorf("string unique: %v", g)
	}
	if g := extractGroups(map[string]any{}, "groups"); g != nil {
		t.Errorf("absent devrait être nil: %v", g)
	}
	if g := extractGroups(map[string]any{"groups": []any{"x"}}, ""); g != nil {
		t.Errorf("clé vide devrait être nil: %v", g)
	}
}

func TestGroupAllowed(t *testing.T) {
	// Sans filtre : tout le monde passe.
	open := &OIDCProvider{allowedGroups: map[string]struct{}{}}
	if !open.groupAllowed(nil) {
		t.Error("sans allowedGroups, toute identité devrait passer")
	}
	// Avec filtre : intersection requise.
	gated := &OIDCProvider{allowedGroups: map[string]struct{}{"s3ctl-admins": {}}}
	if !gated.groupAllowed([]string{"devs", "s3ctl-admins"}) {
		t.Error("membre d'un groupe autorisé devrait passer")
	}
	if gated.groupAllowed([]string{"devs"}) {
		t.Error("non-membre devrait être refusé")
	}
	if gated.groupAllowed(nil) {
		t.Error("aucun groupe devrait être refusé quand un filtre existe")
	}
}

func TestFlowCodecRoundTrip(t *testing.T) {
	c := NewFlowCodec("secret-de-test", 5*time.Minute)
	fs, enc, err := c.New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if fs.State == "" || fs.Nonce == "" || fs.Verifier == "" {
		t.Fatal("state/nonce/verifier ne doivent pas être vides")
	}
	got, ok := c.Decode(enc)
	if !ok {
		t.Fatal("Decode devrait réussir sur un cookie frais")
	}
	if got.State != fs.State || got.Nonce != fs.Nonce || got.Verifier != fs.Verifier {
		t.Errorf("round-trip incohérent: %+v vs %+v", got, fs)
	}
}

func TestFlowCodecRejectsTampering(t *testing.T) {
	c := NewFlowCodec("secret-de-test", 5*time.Minute)
	_, enc, _ := c.New()
	// Altère le premier caractère du payload.
	tampered := "A" + enc[1:]
	if _, ok := c.Decode(tampered); ok {
		t.Error("Decode devrait rejeter un cookie altéré")
	}
	// Mauvaise forme.
	if _, ok := c.Decode("pas-de-point"); ok {
		t.Error("Decode devrait rejeter un jeton sans signature")
	}
	// Mauvais secret.
	other := NewFlowCodec("autre-secret", 5*time.Minute)
	if _, ok := other.Decode(enc); ok {
		t.Error("Decode devrait rejeter une signature d'un autre secret")
	}
}

func TestFlowCodecRejectsExpired(t *testing.T) {
	c := NewFlowCodec("secret-de-test", 1*time.Minute)
	base := time.Unix(1_000_000, 0)
	c.now = func() time.Time { return base }
	_, enc, _ := c.New()
	// Avance au-delà du TTL.
	c.now = func() time.Time { return base.Add(2 * time.Minute) }
	if _, ok := c.Decode(enc); ok {
		t.Error("Decode devrait rejeter un cookie expiré")
	}
}
