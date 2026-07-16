//go:build ovh

// Checklist de validation contre OVH Object Storage réel.
//
// LECTURE SEULE par défaut. La phase d'écriture (round-trip Put/Get) n'est
// activée que si OVH_ALLOW_WRITE=1, s'exécute sur OVH_TEST_BUCKET uniquement,
// sauvegarde la policy existante et la RESTAURE ensuite, avec une policy bénigne
// (Deny du trafic non-TLS — n'expose rien).
//
// Variables d'environnement (via un fichier .env.ovh hors git) :
//
//	OVH_ENDPOINT   ex. https://s3.gra.io.cloud.ovh.net
//	OVH_REGION     ex. gra
//	OVH_ACCESS_KEY / OVH_SECRET_KEY
//	OVH_TEST_BUCKET   bucket de test désigné (pour le round-trip)
//	OVH_ALLOW_WRITE=1 pour activer la phase d'écriture
//
// Lancement :
//
//	set -a; . ./.env.ovh; set +a
//	go test -tags=ovh -v -run TestOVH ./internal/s3svc/
package s3svc

import (
	"context"
	"os"
	"testing"
	"time"

	"s3ctl/internal/config"
	"s3ctl/internal/normalize"
)

func ovhAccount(t *testing.T) config.AccountConfig {
	t.Helper()
	ep := os.Getenv("OVH_ENDPOINT")
	ak := os.Getenv("OVH_ACCESS_KEY")
	sk := os.Getenv("OVH_SECRET_KEY")
	if ep == "" || ak == "" || sk == "" {
		t.Skip("OVH_ENDPOINT / OVH_ACCESS_KEY / OVH_SECRET_KEY non définis — checklist OVH ignorée")
	}
	region := os.Getenv("OVH_REGION")
	if region == "" {
		region = "gra"
	}
	return config.AccountConfig{
		ID: "ovh", Endpoint: ep, Region: region, PathStyle: true,
		AccessKey: ak, SecretKey: sk,
	}
}

func ovhService(t *testing.T) *Service {
	return NewWithFactory(NewFactory([]config.AccountConfig{ovhAccount(t)}))
}

// TestOVHReadOnly : liste + sonde de capacité + lecture policy/CORS. Aucune écriture.
func TestOVHReadOnly(t *testing.T) {
	svc := ovhService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	buckets, err := svc.ListBuckets(ctx, "ovh")
	if err != nil {
		t.Fatalf("ListBuckets: %v", err)
	}
	t.Logf("ListBuckets OK : %d bucket(s) : %v", len(buckets), buckets)

	bucket := os.Getenv("OVH_TEST_BUCKET")
	if bucket == "" {
		if len(buckets) == 0 {
			t.Skip("aucun bucket et OVH_TEST_BUCKET non défini")
		}
		bucket = buckets[0]
		t.Logf("OVH_TEST_BUCKET non défini — sonde sur le premier bucket : %s", bucket)
	}

	caps, err := svc.Probe(ctx, "ovh", bucket)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	t.Logf("CAPABILITÉS bucket %q : policy=%s cors=%s", bucket, caps.Policy, caps.CORS)
	if caps.PolicyDetail != "" {
		t.Logf("  policy detail : %s", caps.PolicyDetail)
	}
	if caps.CORSDetail != "" {
		t.Logf("  cors detail   : %s", caps.CORSDetail)
	}

	raw, present, err := svc.GetPolicy(ctx, "ovh", bucket)
	if err != nil {
		t.Logf("GetPolicy erreur (informatif) : %v", err)
	} else if present {
		t.Logf("policy live présente (%d octets) :\n%s", len(raw), string(raw))
	} else {
		t.Logf("policy live absente sur %q", bucket)
	}

	craw, cpresent, cerr := svc.GetCORS(ctx, "ovh", bucket)
	if cerr != nil {
		t.Logf("GetCORS erreur (informatif) : %v", cerr)
	} else if cpresent {
		t.Logf("CORS live présente :\n%s", string(craw))
	} else {
		t.Logf("CORS live absente sur %q", bucket)
	}
}

// TestOVHPolicyRoundTrip : écrit une policy bénigne, la relit, compare la forme
// normalisée, journalise le format Principal/ARN renvoyé par OVH, puis RESTAURE
// l'état initial. Nécessite OVH_ALLOW_WRITE=1 et OVH_TEST_BUCKET.
func TestOVHPolicyRoundTrip(t *testing.T) {
	if os.Getenv("OVH_ALLOW_WRITE") != "1" {
		t.Skip("OVH_ALLOW_WRITE != 1 — phase d'écriture ignorée (lecture seule)")
	}
	bucket := os.Getenv("OVH_TEST_BUCKET")
	if bucket == "" {
		t.Skip("OVH_TEST_BUCKET requis pour le round-trip d'écriture")
	}
	svc := ovhService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 1. Sauvegarde de l'état initial.
	origRaw, origPresent, err := svc.GetPolicy(ctx, "ovh", bucket)
	if err != nil {
		t.Fatalf("GetPolicy initial: %v", err)
	}
	t.Logf("état initial : policy présente=%v", origPresent)

	// 2. Restauration garantie en fin de test.
	defer func() {
		rctx, rcancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer rcancel()
		if origPresent {
			if err := svc.PutPolicy(rctx, "ovh", bucket, origRaw); err != nil {
				t.Errorf("RESTAURATION échouée (PutPolicy original): %v — VÉRIFIER MANUELLEMENT %s", err, bucket)
			} else {
				t.Logf("état initial restauré (policy d'origine réappliquée)")
			}
		} else {
			if err := svc.DeletePolicy(rctx, "ovh", bucket); err != nil {
				t.Errorf("RESTAURATION échouée (DeletePolicy): %v — VÉRIFIER MANUELLEMENT %s", err, bucket)
			} else {
				t.Logf("état initial restauré (policy supprimée, comme à l'origine)")
			}
		}
	}()

	// 3. Policy bénigne : Deny du trafic non chiffré. N'expose rien.
	desired := []byte(`{
      "Version": "2012-10-17",
      "Statement": [
        {
          "Sid": "s3ctlValidationDenyInsecureTransport",
          "Effect": "Deny",
          "Principal": {"AWS": ["*"]},
          "Action": ["s3:*"],
          "Resource": ["arn:aws:s3:::` + bucket + `", "arn:aws:s3:::` + bucket + `/*"],
          "Condition": {"Bool": {"aws:SecureTransport": ["false"]}}
        }
      ]
    }`)

	if err := svc.PutPolicy(ctx, "ovh", bucket, desired); err != nil {
		t.Fatalf("PutBucketPolicy: %v (OVH refuse peut-être cette policy — voir le message)", err)
	}
	t.Log("PutBucketPolicy accepté par OVH")

	got, present, err := svc.GetPolicy(ctx, "ovh", bucket)
	if err != nil {
		t.Fatalf("GetPolicy après Put: %v", err)
	}
	if !present {
		t.Fatal("policy absente après Put (OVH ne l'a pas persistée ?)")
	}
	t.Logf("policy relue depuis OVH (observer le format Principal/ARN) :\n%s", string(got))

	// 4. La forme normalisée du désiré doit égaler celle du live relu.
	opts := normalize.Options{}
	_, cd, err := normalize.Policy(desired, opts)
	if err != nil {
		t.Fatalf("normalize désiré: %v", err)
	}
	_, cg, err := normalize.Policy(got, opts)
	if err != nil {
		t.Fatalf("normalize live: %v", err)
	}
	if cd != cg {
		t.Errorf("DRIFT normalisé Put vs Get (OVH réécrit la policy) :\n--- désiré ---\n%s\n--- live ---\n%s", cd, cg)
		t.Log("=> ajuster les règles de normalisation / le format Principal par compte selon ce diff")
	} else {
		t.Log("normalize(Put) == normalize(Get) : le normaliseur absorbe le comportement OVH ✔")
	}
}
