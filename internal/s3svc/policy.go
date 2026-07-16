package s3svc

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// GetPolicy récupère la bucket policy brute (JSON). present=false (sans erreur)
// quand aucune policy n'est attachée — c'est distinct d'une erreur d'accès.
func (s *Service) GetPolicy(ctx context.Context, accountID, bucket string) (raw []byte, present bool, err error) {
	c, _, err := s.f.Client(accountID)
	if err != nil {
		return nil, false, err
	}
	out, err := c.GetBucketPolicy(ctx, &s3.GetBucketPolicyInput{Bucket: aws.String(bucket)})
	if err != nil {
		if isAbsentPolicy(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("GetBucketPolicy %s/%s: %w", accountID, bucket, err)
	}
	if out.Policy == nil {
		return nil, false, nil
	}
	return []byte(*out.Policy), true, nil
}

// PutPolicy applique une bucket policy (JSON brut). Le document doit être un
// JSON de policy valide côté backend.
func (s *Service) PutPolicy(ctx context.Context, accountID, bucket string, doc []byte) error {
	c, _, err := s.f.Client(accountID)
	if err != nil {
		return err
	}
	_, err = c.PutBucketPolicy(ctx, &s3.PutBucketPolicyInput{
		Bucket: aws.String(bucket),
		Policy: aws.String(string(doc)),
	})
	if err != nil {
		return fmt.Errorf("PutBucketPolicy %s/%s: %w", accountID, bucket, err)
	}
	return nil
}

// DeletePolicy retire la bucket policy. Opération explicite uniquement.
func (s *Service) DeletePolicy(ctx context.Context, accountID, bucket string) error {
	c, _, err := s.f.Client(accountID)
	if err != nil {
		return err
	}
	_, err = c.DeleteBucketPolicy(ctx, &s3.DeleteBucketPolicyInput{Bucket: aws.String(bucket)})
	if err != nil {
		return fmt.Errorf("DeleteBucketPolicy %s/%s: %w", accountID, bucket, err)
	}
	return nil
}
