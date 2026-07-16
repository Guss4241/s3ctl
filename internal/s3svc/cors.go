package s3svc

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"s3ctl/internal/model"
)

// GetCORS récupère la configuration CORS et la renvoie au format JSON du modèle
// (`{"CORSRules":[...]}`), afin qu'elle passe par le même normaliseur que le
// document désiré. present=false quand aucune config CORS n'existe.
func (s *Service) GetCORS(ctx context.Context, accountID, bucket string) (raw []byte, present bool, err error) {
	c, _, err := s.f.Client(accountID)
	if err != nil {
		return nil, false, err
	}
	out, err := c.GetBucketCors(ctx, &s3.GetBucketCorsInput{Bucket: aws.String(bucket)})
	if err != nil {
		if isAbsentCORS(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("GetBucketCors %s/%s: %w", accountID, bucket, err)
	}
	cfg := corsFromSDK(out.CORSRules)
	raw, err = json.Marshal(cfg)
	if err != nil {
		return nil, false, fmt.Errorf("marshal cors: %w", err)
	}
	return raw, true, nil
}

// PutCORS applique une configuration CORS décrite au format JSON du modèle.
func (s *Service) PutCORS(ctx context.Context, accountID, bucket string, doc []byte) error {
	c, _, err := s.f.Client(accountID)
	if err != nil {
		return err
	}
	var cfg model.CORSConfig
	if err := json.Unmarshal(doc, &cfg); err != nil {
		return fmt.Errorf("parse cors désiré: %w", err)
	}
	_, err = c.PutBucketCors(ctx, &s3.PutBucketCorsInput{
		Bucket:            aws.String(bucket),
		CORSConfiguration: &types.CORSConfiguration{CORSRules: corsToSDK(cfg)},
	})
	if err != nil {
		return fmt.Errorf("PutBucketCors %s/%s: %w", accountID, bucket, err)
	}
	return nil
}

// DeleteCORS retire la configuration CORS. Opération explicite uniquement.
func (s *Service) DeleteCORS(ctx context.Context, accountID, bucket string) error {
	c, _, err := s.f.Client(accountID)
	if err != nil {
		return err
	}
	_, err = c.DeleteBucketCors(ctx, &s3.DeleteBucketCorsInput{Bucket: aws.String(bucket)})
	if err != nil {
		return fmt.Errorf("DeleteBucketCors %s/%s: %w", accountID, bucket, err)
	}
	return nil
}

func corsFromSDK(rules []types.CORSRule) model.CORSConfig {
	out := model.CORSConfig{Rules: make([]model.CORSRule, 0, len(rules))}
	for _, r := range rules {
		mr := model.CORSRule{
			AllowedHeaders: r.AllowedHeaders,
			AllowedMethods: r.AllowedMethods,
			AllowedOrigins: r.AllowedOrigins,
			ExposeHeaders:  r.ExposeHeaders,
		}
		if r.ID != nil {
			mr.ID = *r.ID
		}
		if r.MaxAgeSeconds != nil {
			mr.MaxAgeSeconds = int(*r.MaxAgeSeconds)
		}
		out.Rules = append(out.Rules, mr)
	}
	return out
}

func corsToSDK(cfg model.CORSConfig) []types.CORSRule {
	rules := make([]types.CORSRule, 0, len(cfg.Rules))
	for _, r := range cfg.Rules {
		sr := types.CORSRule{
			AllowedHeaders: r.AllowedHeaders,
			AllowedMethods: r.AllowedMethods,
			AllowedOrigins: r.AllowedOrigins,
			ExposeHeaders:  r.ExposeHeaders,
		}
		if r.ID != "" {
			sr.ID = aws.String(r.ID)
		}
		if r.MaxAgeSeconds != 0 {
			v := int32(r.MaxAgeSeconds)
			sr.MaxAgeSeconds = &v
		}
		rules = append(rules, sr)
	}
	return rules
}
