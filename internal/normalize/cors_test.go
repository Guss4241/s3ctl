package normalize

import "testing"

func equivCORS(t *testing.T, name, a, b string, opts Options) {
	t.Helper()
	_, ca, err := CORS([]byte(a), opts)
	if err != nil {
		t.Fatalf("%s: cors A: %v", name, err)
	}
	_, cb, err := CORS([]byte(b), opts)
	if err != nil {
		t.Fatalf("%s: cors B: %v", name, err)
	}
	if ca != cb {
		t.Errorf("%s: attendues égales\n--- A ---\n%s\n--- B ---\n%s", name, ca, cb)
	}
}

func differCORS(t *testing.T, name, a, b string, opts Options) {
	t.Helper()
	_, ca, _ := CORS([]byte(a), opts)
	_, cb, _ := CORS([]byte(b), opts)
	if ca == cb {
		t.Errorf("%s: attendues DIFFÉRENTES:\n%s", name, ca)
	}
}

func TestCORSEquivalences(t *testing.T) {
	def := Options{}

	// Ordre des méthodes/origines indifférent dans une règle.
	equivCORS(t, "method/origin order",
		`{"CORSRules":[{"AllowedMethods":["GET","PUT"],"AllowedOrigins":["https://b.com","https://a.com"]}]}`,
		`{"CORSRules":[{"AllowedMethods":["PUT","GET"],"AllowedOrigins":["https://a.com","https://b.com"]}]}`,
		def)

	// Ordre des règles indifférent.
	equivCORS(t, "rule order",
		`{"CORSRules":[{"ID":"a","AllowedMethods":["GET"],"AllowedOrigins":["https://a.com"]},{"ID":"b","AllowedMethods":["PUT"],"AllowedOrigins":["https://b.com"]}]}`,
		`{"CORSRules":[{"ID":"b","AllowedMethods":["PUT"],"AllowedOrigins":["https://b.com"]},{"ID":"a","AllowedMethods":["GET"],"AllowedOrigins":["https://a.com"]}]}`,
		def)

	// IgnoreCORSID : deux configs ne différant que par l'ID.
	equivCORS(t, "ignore id",
		`{"CORSRules":[{"ID":"rule-1","AllowedMethods":["GET"],"AllowedOrigins":["*"]}]}`,
		`{"CORSRules":[{"AllowedMethods":["GET"],"AllowedOrigins":["*"]}]}`,
		Options{IgnoreCORSID: true})
}

func TestCORSDifferences(t *testing.T) {
	def := Options{}

	differCORS(t, "different method",
		`{"CORSRules":[{"AllowedMethods":["GET"],"AllowedOrigins":["*"]}]}`,
		`{"CORSRules":[{"AllowedMethods":["PUT"],"AllowedOrigins":["*"]}]}`,
		def)

	differCORS(t, "different max age",
		`{"CORSRules":[{"AllowedMethods":["GET"],"AllowedOrigins":["*"],"MaxAgeSeconds":3600}]}`,
		`{"CORSRules":[{"AllowedMethods":["GET"],"AllowedOrigins":["*"],"MaxAgeSeconds":60}]}`,
		def)
}
