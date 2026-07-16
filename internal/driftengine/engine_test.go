package driftengine

import (
	"strings"
	"testing"

	"s3ctl/internal/model"
	"s3ctl/internal/normalize"
)

func TestComputePolicyStatuses(t *testing.T) {
	allowGet := []byte(`{"Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`)
	// Même policy, formatée différemment : doit être in_sync.
	allowGetVariant := []byte(`{"Version":"2012-10-17","Statement":[{"Action":["s3:GetObject"],"Effect":"Allow","Resource":["arn:aws:s3:::b/*"]}]}`)
	allowGetPut := []byte(`{"Statement":[{"Effect":"Allow","Action":["s3:GetObject","s3:PutObject"],"Resource":"arn:aws:s3:::b/*"}]}`)

	cases := []struct {
		name       string
		live, want []byte
		desired    []byte
		status     model.DriftStatus
		hasDiff    bool
	}{
		{name: "in_sync malgré formatage", live: allowGet, desired: allowGetVariant, status: model.StatusInSync, hasDiff: false},
		{name: "drift", live: allowGet, desired: allowGetPut, status: model.StatusDrift, hasDiff: true},
		{name: "live_absent", live: nil, desired: allowGet, status: model.StatusLiveAbsent, hasDiff: true},
		{name: "desired_absent", live: allowGet, desired: nil, status: model.StatusDesiredAbsent, hasDiff: true},
		{name: "both_absent", live: nil, desired: nil, status: model.StatusBothAbsent, hasDiff: false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := Compute(Input{
				Account: "acct", Target: "b", Kind: model.KindPolicy,
				LiveRaw: c.live, DesiredRaw: c.desired,
			}, normalize.Options{})
			if err != nil {
				t.Fatalf("Compute: %v", err)
			}
			if res.Status != c.status {
				t.Errorf("status = %q, attendu %q", res.Status, c.status)
			}
			if got := res.UnifiedDiff != ""; got != c.hasDiff {
				t.Errorf("présence de diff = %v, attendu %v (diff:\n%s)", got, c.hasDiff, res.UnifiedDiff)
			}
		})
	}
}

func TestComputeDiffContent(t *testing.T) {
	live := []byte(`{"Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"arn:aws:s3:::b/*"}]}`)
	desired := []byte(`{"Statement":[{"Effect":"Allow","Action":["s3:GetObject","s3:PutObject"],"Resource":"arn:aws:s3:::b/*"}]}`)
	res, err := Compute(Input{Account: "a", Target: "b", Kind: model.KindPolicy, LiveRaw: live, DesiredRaw: desired}, normalize.Options{})
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if !strings.Contains(res.UnifiedDiff, "+") || !strings.Contains(res.UnifiedDiff, "s3:PutObject") {
		t.Errorf("le diff devrait montrer l'ajout de s3:PutObject:\n%s", res.UnifiedDiff)
	}
}
