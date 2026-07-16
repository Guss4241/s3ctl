//go:build integration

// Tests d'intégration contre un backend S3 réel (MinIO par défaut).
//
//	make minio-up
//	make test-integration
//
// Paramétrable par env : S3CTL_IT_ENDPOINT, S3CTL_IT_REGION,
// S3CTL_IT_ACCESS_KEY, S3CTL_IT_SECRET_KEY. Le test est ignoré si le backend
// n'est pas joignable.
package s3svc

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"

	"s3ctl/internal/config"
	"s3ctl/internal/normalize"
)

func itAccount() config.AccountConfig {
	return config.AccountConfig{
		ID:        "minio-it",
		Endpoint:  envOr("S3CTL_IT_ENDPOINT", "http://127.0.0.1:9000"),
		Region:    envOr("S3CTL_IT_REGION", "us-east-1"),
		PathStyle: true,
		AccessKey: envOr("S3CTL_IT_ACCESS_KEY", "s3ctl"),
		SecretKey: envOr("S3CTL_IT_SECRET_KEY", "s3ctl-dev-secret"),
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// setup construit le service + un client brut (création de bucket) et skip si
// le backend est injoignable.
func setup(t *testing.T) (*Service, *s3.Client, string) {
	t.Helper()
	acct := itAccount()
	client := newClient(acct)
	svc := NewWithFactory(NewFactory([]config.AccountConfig{acct}))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.ListBuckets(ctx, &s3.ListBucketsInput{}); err != nil {
		if isUnreachable(err) {
			t.Skipf("backend S3 injoignable (%s) : %v — lancez `make minio-up`", acct.Endpoint, err)
		}
		t.Fatalf("ListBuckets: %v", err)
	}

	bucket := "s3ctl-it"
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)})
	if err != nil {
		var ae smithy.APIError
		if !errors.As(err, &ae) || (ae.ErrorCode() != "BucketAlreadyOwnedByYou" && ae.ErrorCode() != "BucketAlreadyExists") {
			t.Fatalf("CreateBucket: %v", err)
		}
	}
	return svc, client, bucket
}

func isUnreachable(err error) bool {
	s := err.Error()
	return strings.Contains(s, "connection refused") ||
		strings.Contains(s, "no such host") ||
		strings.Contains(s, "dial tcp")
}

func TestIntegrationPolicyRoundTrip(t *testing.T) {
	svc, _, bucket := setup(t)
	ctx := context.Background()

	// Nettoyage initial : pas de policy.
	if err := svc.DeletePolicy(ctx, "minio-it", bucket); err != nil {
		// Absence de policy à supprimer n'est pas bloquant.
		t.Logf("DeletePolicy initial (toléré): %v", err)
	}

	_, present, err := svc.GetPolicy(ctx, "minio-it", bucket)
	if err != nil {
		t.Fatalf("GetPolicy (absente): %v", err)
	}
	if present {
		t.Fatal("policy présente alors qu'on vient de la supprimer")
	}

	desired := []byte(`{
      "Version": "2012-10-17",
      "Statement": [
        {"Effect":"Allow","Principal":{"AWS":["*"]},"Action":["s3:GetObject"],"Resource":["arn:aws:s3:::` + bucket + `/*"]}
      ]
    }`)

	if err := svc.PutPolicy(ctx, "minio-it", bucket, desired); err != nil {
		t.Fatalf("PutPolicy: %v", err)
	}

	got, present, err := svc.GetPolicy(ctx, "minio-it", bucket)
	if err != nil {
		t.Fatalf("GetPolicy: %v", err)
	}
	if !present {
		t.Fatal("policy absente après PutPolicy")
	}

	// Invariant clé : le normaliseur absorbe la réécriture backend.
	opts := normalize.Options{}
	_, canonDesired, err := normalize.Policy(desired, opts)
	if err != nil {
		t.Fatalf("normalize désiré: %v", err)
	}
	_, canonGot, err := normalize.Policy(got, opts)
	if err != nil {
		t.Fatalf("normalize live: %v", err)
	}
	if canonDesired != canonGot {
		t.Errorf("normalize(Put) != normalize(Get)\n--- désiré ---\n%s\n--- live ---\n%s", canonDesired, canonGot)
	}

	// Suppression puis vérif d'absence.
	if err := svc.DeletePolicy(ctx, "minio-it", bucket); err != nil {
		t.Fatalf("DeletePolicy: %v", err)
	}
	if _, present, _ := svc.GetPolicy(ctx, "minio-it", bucket); present {
		t.Error("policy toujours présente après DeletePolicy")
	}
}

func TestIntegrationCORSRoundTrip(t *testing.T) {
	svc, _, bucket := setup(t)
	ctx := context.Background()

	_ = svc.DeleteCORS(ctx, "minio-it", bucket)

	if _, present, err := svc.GetCORS(ctx, "minio-it", bucket); err != nil {
		t.Fatalf("GetCORS (absente): %v", err)
	} else if present {
		t.Fatal("CORS présente alors qu'on vient de la supprimer")
	}

	desired := []byte(`{"CORSRules":[{"AllowedMethods":["GET","PUT"],"AllowedOrigins":["https://example.com"],"AllowedHeaders":["*"],"MaxAgeSeconds":3600}]}`)
	if err := svc.PutCORS(ctx, "minio-it", bucket, desired); err != nil {
		// Certains backends (MinIO community) ne supportent pas PutBucketCors via
		// l'API S3 et renvoient NotImplemented (501). C'est une limitation de
		// capacité du backend, pas un défaut de s3ctl : on skip. C'est exactement
		// le cas que la sonde de capacité doit détecter en production.
		if apiErrorCode(err) == "NotImplemented" {
			t.Skipf("le backend ne supporte pas PutBucketCors (capability gap): %v", err)
		}
		t.Fatalf("PutCORS: %v", err)
	}

	got, present, err := svc.GetCORS(ctx, "minio-it", bucket)
	if err != nil {
		t.Fatalf("GetCORS: %v", err)
	}
	if !present {
		t.Fatal("CORS absente après PutCORS")
	}

	opts := normalize.Options{}
	_, canonDesired, _ := normalize.CORS(desired, opts)
	_, canonGot, _ := normalize.CORS(got, opts)
	if canonDesired != canonGot {
		t.Errorf("normalize(Put) != normalize(Get) pour CORS\n--- désiré ---\n%s\n--- live ---\n%s", canonDesired, canonGot)
	}
}
