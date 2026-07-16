// Package driftengine compare l'état désiré (git) au live (API S3) et rend un
// verdict de drift. Il s'appuie sur le package normalize pour éliminer les faux
// positifs avant de differ.
package driftengine

import (
	"fmt"

	"s3ctl/internal/model"
	"s3ctl/internal/normalize"
)

// Input décrit les deux documents à comparer pour un (compte, bucket, kind).
// LiveRaw et DesiredRaw valent nil quand l'objet est absent de ce côté — c'est
// distinct d'un document vide.
type Input struct {
	Account    string
	Target     string
	Kind       model.Kind
	LiveRaw    []byte
	DesiredRaw []byte
}

// Compute normalise les deux côtés puis renvoie le DriftResult.
func Compute(in Input, opts normalize.Options) (model.DriftResult, error) {
	res := model.DriftResult{Account: in.Account, Target: in.Target, Kind: in.Kind}

	liveCanon, err := normalizeMaybe(in.Kind, in.LiveRaw, opts)
	if err != nil {
		return res, fmt.Errorf("normalisation live: %w", err)
	}
	desiredCanon, err := normalizeMaybe(in.Kind, in.DesiredRaw, opts)
	if err != nil {
		return res, fmt.Errorf("normalisation désiré: %w", err)
	}

	livePresent := in.LiveRaw != nil
	desiredPresent := in.DesiredRaw != nil
	res.LiveNormalized = liveCanon
	res.DesiredNormalized = desiredCanon

	switch {
	case !livePresent && !desiredPresent:
		res.Status = model.StatusBothAbsent
	case !livePresent && desiredPresent:
		res.Status = model.StatusLiveAbsent
		res.UnifiedDiff = unifiedDiff("", desiredCanon, "live (absent)", "désiré (git)")
	case livePresent && !desiredPresent:
		res.Status = model.StatusDesiredAbsent
		res.UnifiedDiff = unifiedDiff(liveCanon, "", "live (S3)", "désiré (absent)")
	default:
		if liveCanon == desiredCanon {
			res.Status = model.StatusInSync
		} else {
			res.Status = model.StatusDrift
			res.UnifiedDiff = unifiedDiff(liveCanon, desiredCanon, "live (S3)", "désiré (git)")
		}
	}
	return res, nil
}

// normalizeMaybe renvoie la forme canonique, ou "" si raw est nil (absent).
func normalizeMaybe(kind model.Kind, raw []byte, opts normalize.Options) (string, error) {
	if raw == nil {
		return "", nil
	}
	switch kind {
	case model.KindPolicy:
		_, canon, err := normalize.Policy(raw, opts)
		return canon, err
	case model.KindCORS:
		_, canon, err := normalize.CORS(raw, opts)
		return canon, err
	default:
		return "", fmt.Errorf("kind inconnu: %q", kind)
	}
}
