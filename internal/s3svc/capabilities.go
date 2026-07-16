package s3svc

import "context"

// CapStatus qualifie le support d'une opération S3 par le backend cible.
type CapStatus string

const (
	CapSupported   CapStatus = "supported"   // l'API répond (présent ou absent)
	CapUnsupported CapStatus = "unsupported" // NotImplemented / MethodNotAllowed
	CapAuthError   CapStatus = "auth_error"  // AccessDenied
	CapError       CapStatus = "error"       // autre erreur inattendue
)

// Capabilities décrit ce que le backend supporte pour un bucket donné.
type Capabilities struct {
	Account      string    `json:"account"`
	Bucket       string    `json:"bucket"`
	Policy       CapStatus `json:"policy"`
	PolicyDetail string    `json:"policyDetail,omitempty"`
	CORS         CapStatus `json:"cors"`
	CORSDetail   string    `json:"corsDetail,omitempty"`
}

// classifyCap range le résultat d'un Get* dans un CapStatus. GetPolicy/GetCORS
// collapsent déjà l'absence de policy/CORS en err==nil, donc err==nil = supported.
func classifyCap(err error) (CapStatus, string) {
	if err == nil {
		return CapSupported, ""
	}
	switch apiErrorCode(err) {
	case "NotImplemented", "MethodNotAllowed":
		return CapUnsupported, err.Error()
	case "AccessDenied", "Forbidden":
		return CapAuthError, err.Error()
	default:
		return CapError, err.Error()
	}
}

// Probe interroge le backend en LECTURE SEULE (GetBucketPolicy/GetBucketCors)
// pour classer le support de chaque opération. Aucune écriture.
func (s *Service) Probe(ctx context.Context, account, bucket string) (Capabilities, error) {
	caps := Capabilities{Account: account, Bucket: bucket}

	_, _, perr := s.GetPolicy(ctx, account, bucket)
	caps.Policy, caps.PolicyDetail = classifyCap(perr)

	_, _, cerr := s.GetCORS(ctx, account, bucket)
	caps.CORS, caps.CORSDetail = classifyCap(cerr)

	return caps, nil
}
