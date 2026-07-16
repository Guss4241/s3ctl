// Package s3svc encapsule tous les appels à l'API S3 (OVH, MinIO, AWS) derrière
// une interface unique, de sorte que les particularités des backends (endpoint,
// path-style, codes d'erreur) restent confinées à ce package.
package s3svc

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"s3ctl/internal/config"
)

// Factory construit et met en cache un client S3 par compte. Les clients sont
// sûrs pour un usage concurrent et réutilisables.
type Factory struct {
	mu       sync.Mutex
	clients  map[string]*s3.Client
	accounts map[string]config.AccountConfig
}

// NewFactory indexe les comptes fournis par leur ID.
func NewFactory(accounts []config.AccountConfig) *Factory {
	idx := make(map[string]config.AccountConfig, len(accounts))
	for _, a := range accounts {
		idx[a.ID] = a
	}
	return &Factory{
		clients:  make(map[string]*s3.Client),
		accounts: idx,
	}
}

// Client renvoie (en le construisant à la demande) le client S3 du compte donné.
func (f *Factory) Client(accountID string) (*s3.Client, config.AccountConfig, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	acct, ok := f.accounts[accountID]
	if !ok {
		return nil, config.AccountConfig{}, fmt.Errorf("compte inconnu: %q", accountID)
	}
	if c, ok := f.clients[accountID]; ok {
		return c, acct, nil
	}

	client := newClient(acct)
	f.clients[accountID] = client
	return client, acct, nil
}

// newClient assemble un *s3.Client pour un compte, sans jamais consulter la
// config AWS ambiante (env/~/.aws) : seules les creds statiques du compte sont
// utilisées. Path-style + BaseEndpoint sont indispensables pour OVH/MinIO.
func newClient(acct config.AccountConfig) *s3.Client {
	awsCfg := aws.Config{
		Region:      acct.Region,
		Credentials: credentials.NewStaticCredentialsProvider(acct.AccessKey, acct.SecretKey, ""),
	}
	return s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(acct.Endpoint)
		o.UsePathStyle = acct.PathStyle
		if acct.InsecureSkipVerify {
			// Réservé au MinIO local (certs auto-signés) ; jamais par défaut.
			o.HTTPClient = &http.Client{
				Transport: &http.Transport{
					TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // opt-in explicite par compte
				},
			}
		}
	})
}
