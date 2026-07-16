// Package audit journalise les actions d'écriture (apply/delete) dans un fichier
// JSONL append-only. Par défaut on n'enregistre que des hashes des documents
// (avant/après), jamais leur contenu ni de secret, pour éviter de logguer des
// policies permissives.
package audit

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"s3ctl/internal/model"
)

// Entry est une ligne d'audit.
type Entry struct {
	TS              string     `json:"ts"`
	Actor           string     `json:"actor"`
	Account         string     `json:"account"`
	Target          string     `json:"target"`
	Kind            model.Kind `json:"kind"`
	Action          string     `json:"action"` // "put" | "delete"
	BeforeHash      string     `json:"beforeHash,omitempty"`
	AfterHash       string     `json:"afterHash,omitempty"`
	DesiredSource   string     `json:"desiredSource,omitempty"` // "git@<sha>" | "inline"
	Result          string     `json:"result"`                  // "ok" | "error"
	ReadBackMatched bool       `json:"readBackMatched"`
	Error           string     `json:"error,omitempty"`
}

// Recorder journalise et relit les entrées d'audit.
type Recorder interface {
	Record(e Entry) error
	Recent(limit int) ([]Entry, error)
}

// JSONL est un Recorder qui écrit une ligne JSON par entrée.
type JSONL struct {
	path string
	mu   sync.Mutex
	now  func() time.Time // injectable pour les tests
}

// NewJSONL crée le Recorder et le répertoire parent si besoin.
func NewJSONL(path string) (*JSONL, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("audit: création du répertoire: %w", err)
	}
	return &JSONL{path: path, now: time.Now}, nil
}

// Record ajoute une entrée (TS renseigné automatiquement s'il est vide).
func (j *JSONL) Record(e Entry) error {
	if e.TS == "" {
		e.TS = j.now().UTC().Format(time.RFC3339)
	}
	line, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("audit: marshal: %w", err)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	f, err := os.OpenFile(j.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o640)
	if err != nil {
		return fmt.Errorf("audit: ouverture: %w", err)
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("audit: écriture: %w", err)
	}
	return nil
}

// Recent renvoie les `limit` dernières entrées, de la plus récente à la plus ancienne.
func (j *JSONL) Recent(limit int) ([]Entry, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	f, err := os.Open(j.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var all []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		var e Entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			continue // ligne corrompue ignorée
		}
		all = append(all, e)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	// Renverse et tronque.
	if limit <= 0 || limit > len(all) {
		limit = len(all)
	}
	out := make([]Entry, 0, limit)
	for i := len(all) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, all[i])
	}
	return out, nil
}
