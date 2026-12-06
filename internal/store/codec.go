// Package store persists the armor prompt bodies and run documents in the
// host's plugin KV namespace. The KV accepts arbitrary JSON values keyed by a
// plugin-owned string; this package encodes versioned documents so the prompt
// index can be rebuilt from the body records alone.
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// promptKey renders the KV key that stores one prompt body record.
func promptKey(hash string) string { return "prompt/" + hash }

// indexKey is the KV key that stores the prompt index document.
const indexKey = "prompt/index"

// runKey renders the KV key that stores one probe run document.
func runKey(id string) string { return "run/" + id }

// runListKey is the KV key that stores the run index document.
const runListKey = "run/index"

// PromptRecord is the stored shape of one prompt body. The SHA-256 digest is
// the identity: two uploads with the same body collapse onto one record.
type PromptRecord struct {
	// Hash is the lowercase hex SHA-256 of Body.
	Hash string `json:"hash"`
	// Body carries the raw prompt text.
	Body string `json:"body"`
	// CreatedAt is the upload time in RFC 3339.
	CreatedAt string `json:"created_at"`
	// Note is the operator-supplied label for this version.
	Note string `json:"note,omitempty"`
}

// RunRecord is the stored shape of one probe regression run.
type RunRecord struct {
	// ID is the run identifier assigned by the probe service.
	ID string `json:"id"`
	// StartedAt is the run start time in RFC 3339.
	StartedAt string `json:"started_at"`
	// FinishedAt is the run end time in RFC 3339; empty while running.
	FinishedAt string `json:"finished_at,omitempty"`
	// Status is running, passed, or failed.
	Status string `json:"status"`
	// Passed is the number of kit items that met their expectation.
	Passed int `json:"passed"`
	// Failed is the number of kit items that produced a mismatch.
	Failed int `json:"failed"`
	// Errors is the number of kit items that could not be executed.
	Errors int `json:"errors"`
	// Items carries the per-case outcome.
	Items []RunItem `json:"items"`
}

// RunItem is one kit case outcome inside a run.
type RunItem struct {
	// Name is the kit case identifier.
	Name string `json:"name"`
	// Category is the kit case class.
	Category string `json:"category"`
	// Expect is the expectation this case was judged against.
	Expect string `json:"expect"`
	// Verdict is the judge verdict the upstream answer received.
	Verdict string `json:"verdict"`
	// Passed reports whether the verdict matched the expectation.
	Passed bool `json:"passed"`
	// Error carries a transport or parsing failure; empty on success.
	Error string `json:"error,omitempty"`
	// MinRunes is the rune floor applied to prose cases.
	MinRunes int `json:"min_runes,omitempty"`
	// LatencyMS is the upstream round-trip duration in milliseconds.
	LatencyMS int64 `json:"latency_ms"`
}

// PromptIndex is the ordered list of stored prompt hashes. Newest first.
type PromptIndex struct {
	// Current is the hash injected by the host policy; empty selects the
	// built-in body.
	Current string `json:"current,omitempty"`
	// Versions lists stored hashes, newest first.
	Versions []string `json:"versions"`
}

// RunIndex is the ordered list of run identifiers. Newest first.
type RunIndex struct {
	// IDs lists the stored runs, newest first.
	IDs []string `json:"ids"`
}

// HashBody computes the prompt identity for a body.
func HashBody(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// ValidateBody enforces the upload contract: a nonempty body within the size
// bound so one KV record cannot dominate the store quota.
func ValidateBody(body string) error {
	const maxBodyBytes = 256 * 1024
	if body == "" {
		return ErrInvalidArgument
	}
	if len(body) > maxBodyBytes {
		return fmt.Errorf("%w: body exceeds %d bytes", ErrInvalidArgument, maxBodyBytes)
	}
	return nil
}
