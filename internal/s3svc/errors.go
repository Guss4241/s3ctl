package s3svc

import (
	"errors"

	"github.com/aws/smithy-go"
)

// apiErrorCode extrait le code d'erreur S3 (ex. "NoSuchBucketPolicy"), ou "".
func apiErrorCode(err error) string {
	var ae smithy.APIError
	if errors.As(err, &ae) {
		return ae.ErrorCode()
	}
	return ""
}

// isAbsentPolicy indique qu'un GetBucketPolicy a échoué parce qu'AUCUNE policy
// n'est attachée (cas normal, pas une erreur). AWS/MinIO renvoient
// "NoSuchBucketPolicy" ; on tolère quelques variantes.
func isAbsentPolicy(err error) bool {
	switch apiErrorCode(err) {
	case "NoSuchBucketPolicy", "NoSuchBucketPolicyError":
		return true
	default:
		return false
	}
}

// isAbsentCORS indique qu'aucune configuration CORS n'existe sur le bucket.
func isAbsentCORS(err error) bool {
	switch apiErrorCode(err) {
	case "NoSuchCORSConfiguration", "NoSuchCorsConfiguration":
		return true
	default:
		return false
	}
}

// isNoSuchBucket indique que le bucket lui-même n'existe pas.
func isNoSuchBucket(err error) bool {
	switch apiErrorCode(err) {
	case "NoSuchBucket", "NotFound":
		return true
	default:
		return false
	}
}
