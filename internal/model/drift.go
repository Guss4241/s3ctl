package model

// Kind distingue les deux objets gérés par s3ctl.
type Kind string

const (
	KindPolicy Kind = "policy"
	KindCORS   Kind = "cors"
)

// DriftStatus qualifie l'écart entre l'état désiré (git) et le live (API S3).
type DriftStatus string

const (
	StatusInSync        DriftStatus = "in_sync"        // désiré == live (après normalisation)
	StatusDrift         DriftStatus = "drift"          // les deux présents mais différents
	StatusLiveAbsent    DriftStatus = "live_absent"    // désiré présent, rien en live
	StatusDesiredAbsent DriftStatus = "desired_absent" // live présent, rien de déclaré en git
	StatusBothAbsent    DriftStatus = "both_absent"    // ni l'un ni l'autre
)

// DriftResult est le verdict de comparaison pour un (compte, bucket, kind).
// Les formes normalisées sont du JSON canonique *pretty-printé*, de sorte que
// le diff unifié affiché soit sémantique et non un artefact de formatage.
type DriftResult struct {
	Account           string      `json:"account"`
	Target            string      `json:"target"`
	Kind              Kind        `json:"kind"`
	Status            DriftStatus `json:"status"`
	LiveNormalized    string      `json:"liveNormalized"`    // vide si absent
	DesiredNormalized string      `json:"desiredNormalized"` // vide si absent
	UnifiedDiff       string      `json:"unifiedDiff"`       // vide si in_sync/both_absent
}

// InSync indique si l'état est aligné (y compris "rien des deux côtés").
func (d DriftResult) InSync() bool {
	return d.Status == StatusInSync || d.Status == StatusBothAbsent
}
