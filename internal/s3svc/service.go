package s3svc

import "s3ctl/internal/config"

// Service expose les opérations S3 de haut niveau utilisées par s3ctl, en
// s'appuyant sur la Factory pour le routage multi-compte.
type Service struct {
	f *Factory
}

// New construit un Service à partir de la liste de comptes configurés.
func New(accounts []config.AccountConfig) *Service {
	return &Service{f: NewFactory(accounts)}
}

// NewWithFactory permet d'injecter une Factory (tests).
func NewWithFactory(f *Factory) *Service {
	return &Service{f: f}
}
