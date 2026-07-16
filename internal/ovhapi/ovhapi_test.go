//go:build ovhapi

// Checklist de validation contre l'API OVH Public Cloud (user access policies).
//
// LECTURE SEULE par défaut (ListUsers + GetUserPolicy). La phase d'écriture
// (POST policy) n'est activée que si OVH_ALLOW_WRITE=1, sur OVH_TEST_USER_ID,
// sauvegarde la policy existante et la RESTAURE ensuite.
//
// Variables (via .env.ovhapi hors git) :
//
//	OVH_ENDPOINT_API   ex. ovh-eu
//	OVH_APPLICATION_KEY / OVH_APPLICATION_SECRET / OVH_CONSUMER_KEY
//	OVH_CLOUD_PROJECT_SERVICE_NAME
//	OVH_TEST_USER_ID   (pour lire/écrire une policy utilisateur précise)
//	OVH_ALLOW_WRITE=1  pour activer l'écriture
//
// Lancement :
//
//	set -a; . ./.env.ovhapi; set +a
//	go test -tags=ovhapi -v -run TestOVHAPI ./internal/ovhapi/
package ovhapi

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"s3ctl/internal/normalize"
)

func testClient(t *testing.T) *Client {
	t.Helper()
	ep := os.Getenv("OVH_ENDPOINT_API")
	if ep == "" {
		ep = "ovh-eu"
	}
	ak := os.Getenv("OVH_APPLICATION_KEY")
	as := os.Getenv("OVH_APPLICATION_SECRET")
	ck := os.Getenv("OVH_CONSUMER_KEY")
	sn := os.Getenv("OVH_CLOUD_PROJECT_SERVICE_NAME")
	if ak == "" || as == "" || ck == "" || sn == "" {
		t.Skip("credentials API OVH absents (.env.ovhapi) — validation ovhapi ignorée")
	}
	c, err := New(ep, ak, as, ck, sn)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func envUserID(t *testing.T) (int, bool) {
	v := os.Getenv("OVH_TEST_USER_ID")
	if v == "" {
		return 0, false
	}
	id, err := strconv.Atoi(v)
	if err != nil {
		t.Fatalf("OVH_TEST_USER_ID invalide (%q): %v", v, err)
	}
	return id, true
}

// TestOVHAPIReadOnly : liste les users et lit la policy d'un user. Aucune écriture.
func TestOVHAPIReadOnly(t *testing.T) {
	c := testClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	users, err := c.ListUsers(ctx)
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	t.Logf("ListUsers OK : %d utilisateur(s)", len(users))
	for _, u := range users {
		t.Logf("  user id=%d username=%q desc=%q status=%s", u.ID, u.Username, u.Description, u.Status)
	}

	userID, ok := envUserID(t)
	if !ok {
		if len(users) == 0 {
			t.Skip("aucun user et OVH_TEST_USER_ID non défini")
		}
		userID = users[0].ID
		t.Logf("OVH_TEST_USER_ID non défini — lecture policy du premier user id=%d", userID)
	}

	raw, present, err := c.GetUserPolicy(ctx, userID)
	if err != nil {
		t.Fatalf("GetUserPolicy: %v", err)
	}
	if !present {
		t.Logf("user %d : aucune policy attachée", userID)
		return
	}
	t.Logf("policy live user %d (%d octets) :\n%s", userID, len(raw), string(raw))
	if _, canon, err := normalize.Policy(raw, normalize.Options{}); err != nil {
		t.Errorf("la policy OVH ne se normalise pas comme une policy S3: %v", err)
	} else {
		t.Logf("normalisation OK — forme canonique :\n%s", canon)
	}
}

// TestOVHAPIListBuckets : liste les buckets du projet via l'API OVH (lecture seule).
func TestOVHAPIListBuckets(t *testing.T) {
	c := testClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	buckets, err := c.ListBuckets(ctx)
	if err != nil {
		t.Fatalf("ListBuckets: %v", err)
	}
	t.Logf("ListBuckets OK : %d bucket(s)", len(buckets))
	for i, b := range buckets {
		if i >= 10 {
			t.Logf("  … (%d de plus)", len(buckets)-10)
			break
		}
		t.Logf("  %s [%s]", b.Name, b.Region)
	}
}

// TestOVHAPIPolicyRoundTrip : POST d'une policy bénigne, relecture, comparaison
// normalisée, puis RESTAURATION. Nécessite OVH_ALLOW_WRITE=1 et OVH_TEST_USER_ID.
func TestOVHAPIPolicyRoundTrip(t *testing.T) {
	if os.Getenv("OVH_ALLOW_WRITE") != "1" {
		t.Skip("OVH_ALLOW_WRITE != 1 — phase d'écriture ignorée (lecture seule)")
	}
	userID, ok := envUserID(t)
	if !ok {
		t.Skip("OVH_TEST_USER_ID requis pour le round-trip d'écriture")
	}
	c := testClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	orig, origPresent, err := c.GetUserPolicy(ctx, userID)
	if err != nil {
		t.Fatalf("GetUserPolicy initial: %v", err)
	}
	t.Logf("état initial user %d : policy présente=%v", userID, origPresent)

	defer func() {
		rctx, rcancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer rcancel()
		if origPresent {
			if err := c.PutUserPolicy(rctx, userID, orig); err != nil {
				t.Errorf("RESTAURATION échouée: %v — VÉRIFIER MANUELLEMENT user %d", err, userID)
			} else {
				t.Log("policy initiale restaurée")
			}
		} else {
			t.Log("aucune policy initiale : rien à restaurer (l'API OVH ne supprime pas via cet endpoint ; policy de test laissée si non écrasable)")
		}
	}()

	// Policy bénigne : lecture seule sur un préfixe inexistant. N'accorde rien d'utile.
	desired := []byte(`{
      "Statement": [
        {"Sid":"s3ctlValidationReadOnlyNoop","Effect":"Allow","Action":["s3:GetObject"],"Resource":["arn:aws:s3:::s3ctl-validation-noop/*"]}
      ]
    }`)

	if err := c.PutUserPolicy(ctx, userID, desired); err != nil {
		t.Fatalf("PutUserPolicy: %v", err)
	}
	t.Log("POST policy accepté par l'API OVH")

	got, present, err := c.GetUserPolicy(ctx, userID)
	if err != nil {
		t.Fatalf("GetUserPolicy après POST: %v", err)
	}
	if !present {
		t.Fatal("policy absente après POST")
	}
	t.Logf("policy relue depuis OVH :\n%s", string(got))

	opts := normalize.Options{}
	_, cd, _ := normalize.Policy(desired, opts)
	_, cg, _ := normalize.Policy(got, opts)
	if cd != cg {
		t.Errorf("DRIFT normalisé POST vs GET (OVH réécrit) :\n--- désiré ---\n%s\n--- live ---\n%s", cd, cg)
	} else {
		t.Log("normalize(POST) == normalize(GET) : le normaliseur absorbe le comportement OVH ✔")
	}
}
