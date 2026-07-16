package httpapi

import (
	"net/http"

	"s3ctl/internal/provider"
)

// handleBucketList renvoie les buckets (union réels + référencés) du compte.
func (s *Server) handleBucketList(w http.ResponseWriter, r *http.Request) {
	p, ok := s.providerFor(w, r.PathValue("acct"))
	if !ok {
		return
	}
	buckets, err := p.Buckets(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "Buckets: "+err.Error())
		return
	}
	if buckets == nil {
		buckets = []provider.Bucket{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"buckets": buckets})
}

// handleBucketAccess renvoie qui a accès à un bucket (dérivé des policies).
func (s *Server) handleBucketAccess(w http.ResponseWriter, r *http.Request) {
	p, ok := s.providerFor(w, r.PathValue("acct"))
	if !ok {
		return
	}
	entries, err := p.BucketAccess(r.Context(), r.PathValue("bucket"))
	if err != nil {
		writeError(w, http.StatusBadGateway, "BucketAccess: "+err.Error())
		return
	}
	if entries == nil {
		entries = []provider.AccessEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}
