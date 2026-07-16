package normalize

import "testing"

// equivPolicy vérifie que deux documents *sémantiquement* identiques produisent
// exactement la même forme canonique — c'est l'invariant anti-faux-drift.
func equivPolicy(t *testing.T, name, a, b string, opts Options) {
	t.Helper()
	_, ca, err := Policy([]byte(a), opts)
	if err != nil {
		t.Fatalf("%s: policy A: %v", name, err)
	}
	_, cb, err := Policy([]byte(b), opts)
	if err != nil {
		t.Fatalf("%s: policy B: %v", name, err)
	}
	if ca != cb {
		t.Errorf("%s: attendues égales après normalisation\n--- A ---\n%s\n--- B ---\n%s", name, ca, cb)
	}
}

// differPolicy vérifie qu'un vrai écart n'est PAS masqué par la normalisation.
func differPolicy(t *testing.T, name, a, b string, opts Options) {
	t.Helper()
	_, ca, err := Policy([]byte(a), opts)
	if err != nil {
		t.Fatalf("%s: policy A: %v", name, err)
	}
	_, cb, err := Policy([]byte(b), opts)
	if err != nil {
		t.Fatalf("%s: policy B: %v", name, err)
	}
	if ca == cb {
		t.Errorf("%s: attendues DIFFÉRENTES, or normalisées identiques:\n%s", name, ca)
	}
}

func TestPolicyEquivalences(t *testing.T) {
	def := Options{}

	// 1. Action scalaire vs tableau à un élément.
	equivPolicy(t, "action string vs array",
		`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:GetObject"],"Resource":["arn:aws:s3:::b/*"]}]}`,
		def)

	// 2. Ordre des Actions et Resources indifférent.
	equivPolicy(t, "action/resource order",
		`{"Statement":[{"Effect":"Allow","Action":["s3:PutObject","s3:GetObject"],"Resource":["arn:aws:s3:::b/a","arn:aws:s3:::b/z"]}]}`,
		`{"Statement":[{"Effect":"Allow","Action":["s3:GetObject","s3:PutObject"],"Resource":["arn:aws:s3:::b/z","arn:aws:s3:::b/a"]}]}`,
		def)

	// 3. Ordre des Statement indifférent.
	equivPolicy(t, "statement order",
		`{"Statement":[{"Sid":"A","Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"},{"Sid":"B","Effect":"Deny","Action":"s3:DeleteObject","Resource":"arn:aws:s3:::b/*"}]}`,
		`{"Statement":[{"Sid":"B","Effect":"Deny","Action":"s3:DeleteObject","Resource":"arn:aws:s3:::b/*"},{"Sid":"A","Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		def)

	// 4. Espaces / ordre des clés dans l'objet JSON.
	equivPolicy(t, "whitespace and key order",
		`{"Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}],"Version":"2012-10-17"}`,
		"{\n  \"Version\" : \"2012-10-17\",\n  \"Statement\" : [ {\n      \"Resource\":\"arn:aws:s3:::b/*\", \"Action\":\"s3:GetObject\", \"Effect\":\"Allow\"\n  } ]\n}",
		def)

	// 5. Ordre + valeurs de Condition.
	equivPolicy(t, "condition value order",
		`{"Statement":[{"Effect":"Allow","Action":"s3:ListBucket","Resource":"arn:aws:s3:::b","Condition":{"StringEquals":{"s3:prefix":["EPT/","GPS/"]}}}]}`,
		`{"Statement":[{"Effect":"Allow","Action":"s3:ListBucket","Resource":"arn:aws:s3:::b","Condition":{"StringEquals":{"s3:prefix":["GPS/","EPT/"]}}}]}`,
		def)

	// 6. Principal objet : forme scalaire vs tableau, et ordre.
	equivPolicy(t, "principal AWS string vs array",
		`{"Statement":[{"Effect":"Allow","Principal":{"AWS":"arn:aws:iam::123:user/x"},"Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		`{"Statement":[{"Effect":"Allow","Principal":{"AWS":["arn:aws:iam::123:user/x"]},"Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		def)

	// 7. Doublons dans Action collapsés (Action est un ensemble).
	equivPolicy(t, "duplicate actions",
		`{"Statement":[{"Effect":"Allow","Action":["s3:GetObject","s3:GetObject"],"Resource":"arn:aws:s3:::b/*"}]}`,
		`{"Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		def)

	// 8. IgnoreSid : deux policies ne différant que par leurs Sid.
	equivPolicy(t, "ignore sid",
		`{"Statement":[{"Sid":"AllowRead","Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		`{"Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		Options{IgnoreSid: true})

	// 9. FoldWildcardPrincipal : "*" bare vs {"AWS":["*"]}.
	equivPolicy(t, "fold wildcard principal",
		`{"Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		`{"Statement":[{"Effect":"Allow","Principal":{"AWS":"*"},"Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		Options{FoldWildcardPrincipal: true})
}

func TestPolicyDifferences(t *testing.T) {
	def := Options{}

	// Effect différent = vrai drift.
	differPolicy(t, "allow vs deny",
		`{"Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		`{"Statement":[{"Effect":"Deny","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		def)

	// Action supplémentaire = vrai drift.
	differPolicy(t, "extra action",
		`{"Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		`{"Statement":[{"Effect":"Allow","Action":["s3:GetObject","s3:PutObject"],"Resource":"arn:aws:s3:::b/*"}]}`,
		def)

	// Sans FoldWildcardPrincipal, "*" et {"AWS":"*"} restent distincts (conservateur).
	differPolicy(t, "wildcard not folded by default",
		`{"Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		`{"Statement":[{"Effect":"Allow","Principal":{"AWS":"*"},"Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		def)

	// Sid significatif par défaut = drift si Sid diffère.
	differPolicy(t, "sid significant by default",
		`{"Statement":[{"Sid":"A","Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		`{"Statement":[{"Sid":"B","Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`,
		def)
}

func TestPolicyRejectsGarbage(t *testing.T) {
	if _, _, err := Policy([]byte(`{"Statement": "not-an-array"}`), Options{}); err == nil {
		t.Error("attendu erreur de parse pour Statement invalide")
	}
	if _, _, err := Policy([]byte(`not json`), Options{}); err == nil {
		t.Error("attendu erreur de parse pour JSON invalide")
	}
}
