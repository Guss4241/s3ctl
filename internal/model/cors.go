package model

// CORSRule reflète une règle CORS S3 (cf. GetBucketCors). Les slices sont triés
// et dédoublonnés par le package normalize avant comparaison.
type CORSRule struct {
	ID             string   `json:"ID,omitempty"`
	AllowedHeaders []string `json:"AllowedHeaders,omitempty"`
	AllowedMethods []string `json:"AllowedMethods"`
	AllowedOrigins []string `json:"AllowedOrigins"`
	ExposeHeaders  []string `json:"ExposeHeaders,omitempty"`
	MaxAgeSeconds  int      `json:"MaxAgeSeconds,omitempty"`
}

// CORSConfig est l'ensemble des règles CORS d'un bucket. La forme JSON
// (`{"CORSRules": [...]}`) reprend celle de `aws s3api get-bucket-cors`.
type CORSConfig struct {
	Rules []CORSRule `json:"CORSRules"`
}
