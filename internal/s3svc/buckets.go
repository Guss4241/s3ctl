package s3svc

import (
	"context"
	"fmt"
	"sort"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// ListBuckets renvoie les noms de buckets visibles par les creds du compte, triés.
func (s *Service) ListBuckets(ctx context.Context, accountID string) ([]string, error) {
	c, _, err := s.f.Client(accountID)
	if err != nil {
		return nil, err
	}
	out, err := c.ListBuckets(ctx, &s3.ListBucketsInput{})
	if err != nil {
		return nil, fmt.Errorf("ListBuckets %s: %w", accountID, err)
	}
	names := make([]string, 0, len(out.Buckets))
	for _, b := range out.Buckets {
		if b.Name != nil {
			names = append(names, *b.Name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// BucketExists vérifie l'existence/accès d'un bucket via HeadBucket.
func (s *Service) BucketExists(ctx context.Context, accountID, bucket string) (bool, error) {
	c, _, err := s.f.Client(accountID)
	if err != nil {
		return false, err
	}
	_, err = c.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)})
	if err != nil {
		if isNoSuchBucket(err) {
			return false, nil
		}
		return false, fmt.Errorf("HeadBucket %s/%s: %w", accountID, bucket, err)
	}
	return true, nil
}
