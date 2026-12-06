package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	sdk "github.com/TokenFlux/TokenRouter/plugin-sdk/go/sdk"
)

// Sentinel errors surfaced to the HTTP layer. sdk.WriteError maps
// ErrInvalidArgument onto 400 and leaves unknown errors as 500.
var (
	// ErrInvalidArgument marks a malformed upload or request parameter.
	ErrInvalidArgument = sdk.ErrInvalidArgument
	// ErrPromptNotFound marks a read or activation of an unknown hash.
	ErrPromptNotFound = errors.New("prompt version not found")
)

// maxVersions bounds the prompt index. Uploading beyond the bound retires the
// oldest record so one prompt namespace cannot grow without limit.
const maxVersions = 20

// maxRuns bounds the run index the same way.
const maxRuns = 50

// Store persists prompt and run documents through the plugin KV client.
type Store struct {
	kv sdk.KV
}

// New wraps a connected KV client.
func New(kv sdk.KV) *Store { return &Store{kv: kv} }

// SaveBody stores one prompt body and prepends its hash to the index. An
// existing body with the same hash only moves the index entry to the front.
func (s *Store) SaveBody(ctx context.Context, body, note string) (PromptRecord, error) {
	if err := ValidateBody(body); err != nil {
		return PromptRecord{}, err
	}
	hash := HashBody(body)
	record := PromptRecord{Hash: hash, Body: body, CreatedAt: time.Now().UTC().Format(time.RFC3339), Note: note}
	if _, err := s.kv.Put(ctx, "armor", promptKey(hash), record); err != nil {
		return PromptRecord{}, err
	}
	index, err := s.readPromptIndex(ctx)
	if err != nil {
		return PromptRecord{}, err
	}
	index.Versions = prependUnique(index.Versions, hash)
	index.Versions = trimTo(index.Versions, maxVersions)
	if err := s.writePromptIndex(ctx, index); err != nil {
		return PromptRecord{}, err
	}
	return record, nil
}

// Body reads one stored body by hash.
func (s *Store) Body(ctx context.Context, hash string) (string, error) {
	resp, err := s.kv.Get(ctx, "armor", promptKey(hash))
	if err != nil {
		return "", err
	}
	if !resp.Found {
		return "", ErrPromptNotFound
	}
	var record PromptRecord
	if err := json.Unmarshal(resp.ValueJson, &record); err != nil {
		return "", err
	}
	return record.Body, nil
}

// CurrentHash reads the hash the host policy should inject. An empty result
// selects the built-in embedded body.
func (s *Store) CurrentHash(ctx context.Context) (string, error) {
	index, err := s.readPromptIndex(ctx)
	if err != nil {
		return "", err
	}
	return index.Current, nil
}

// CurrentBody resolves the body the host policy should inject: the current
// stored record when set, otherwise an error so the caller falls back to the
// embedded body.
func (s *Store) CurrentBody(ctx context.Context) (string, bool, error) {
	hash, err := s.CurrentHash(ctx)
	if err != nil || hash == "" {
		return "", false, err
	}
	body, err := s.Body(ctx, hash)
	if err != nil {
		return "", false, err
	}
	return body, true, nil
}

// SetCurrent activates one stored version by hash.
func (s *Store) SetCurrent(ctx context.Context, hash string) error {
	if hash == "" {
		index, err := s.readPromptIndex(ctx)
		if err != nil {
			return err
		}
		index.Current = ""
		return s.writePromptIndex(ctx, index)
	}
	if _, err := s.Body(ctx, hash); err != nil {
		return err
	}
	index, err := s.readPromptIndex(ctx)
	if err != nil {
		return err
	}
	index.Current = hash
	return s.writePromptIndex(ctx, index)
}

// Versions lists the stored prompt hashes, newest first, with the current
// marker resolved for convenience.
func (s *Store) Versions(ctx context.Context, limit int) (PromptIndex, error) {
	index, err := s.readPromptIndex(ctx)
	if err != nil {
		return PromptIndex{}, err
	}
	index.Versions = trimTo(index.Versions, limit)
	return index, nil
}

// DeleteBody removes one stored version and clears the current marker when it
// pointed at the deleted hash.
func (s *Store) DeleteBody(ctx context.Context, hash string) error {
	deleted, err := s.kv.Delete(ctx, "armor", promptKey(hash), 0)
	if err != nil {
		return err
	}
	if !deleted {
		return ErrPromptNotFound
	}
	index, err := s.readPromptIndex(ctx)
	if err != nil {
		return err
	}
	index.Versions = slices.DeleteFunc(index.Versions, func(v string) bool { return v == hash })
	if index.Current == hash {
		index.Current = ""
	}
	return s.writePromptIndex(ctx, index)
}

// PutRun stores one run document and prepends its ID to the run index.
func (s *Store) PutRun(ctx context.Context, run RunRecord) error {
	if run.ID == "" {
		return ErrInvalidArgument
	}
	if _, err := s.kv.Put(ctx, "armor", runKey(run.ID), run); err != nil {
		return err
	}
	index, err := s.readRunIndex(ctx)
	if err != nil {
		return err
	}
	index.IDs = prependUnique(index.IDs, run.ID)
	index.IDs = trimTo(index.IDs, maxRuns)
	return s.writeRunIndex(ctx, index)
}

// Run reads one stored run by ID.
func (s *Store) Run(ctx context.Context, id string) (RunRecord, error) {
	resp, err := s.kv.Get(ctx, "armor", runKey(id))
	if err != nil {
		return RunRecord{}, err
	}
	if !resp.Found {
		return RunRecord{}, errors.New("run not found")
	}
	var run RunRecord
	if err := json.Unmarshal(resp.ValueJson, &run); err != nil {
		return RunRecord{}, err
	}
	return run, nil
}

// Runs lists the stored run documents, newest first.
func (s *Store) Runs(ctx context.Context, limit int) ([]RunRecord, error) {
	index, err := s.readRunIndex(ctx)
	if err != nil {
		return nil, err
	}
	index.IDs = trimTo(index.IDs, limit)
	runs := make([]RunRecord, 0, len(index.IDs))
	for _, id := range index.IDs {
		run, err := s.Run(ctx, id)
		if err != nil {
			continue
		}
		runs = append(runs, run)
	}
	return runs, nil
}

// readPromptIndex decodes the prompt index document. A missing document reads
// as an empty index so a fresh namespace behaves like an initialized one.
func (s *Store) readPromptIndex(ctx context.Context) (PromptIndex, error) {
	resp, err := s.kv.Get(ctx, "armor", indexKey)
	if err != nil {
		return PromptIndex{}, err
	}
	if !resp.Found {
		return PromptIndex{}, nil
	}
	var index PromptIndex
	if err := json.Unmarshal(resp.ValueJson, &index); err != nil {
		return PromptIndex{}, err
	}
	return index, nil
}

// writePromptIndex stores the prompt index document.
func (s *Store) writePromptIndex(ctx context.Context, index PromptIndex) error {
	_, err := s.kv.Put(ctx, "armor", indexKey, index)
	return err
}

// readRunIndex decodes the run index document with the same empty default.
func (s *Store) readRunIndex(ctx context.Context) (RunIndex, error) {
	resp, err := s.kv.Get(ctx, "armor", runListKey)
	if err != nil {
		return RunIndex{}, err
	}
	if !resp.Found {
		return RunIndex{}, nil
	}
	var index RunIndex
	if err := json.Unmarshal(resp.ValueJson, &index); err != nil {
		return RunIndex{}, err
	}
	return index, nil
}

// writeRunIndex stores the run index document.
func (s *Store) writeRunIndex(ctx context.Context, index RunIndex) error {
	_, err := s.kv.Put(ctx, "armor", runListKey, index)
	return err
}

// prependUnique moves one entry to the front of a list without duplicating it.
func prependUnique(list []string, value string) []string {
	list = slices.DeleteFunc(list, func(v string) bool { return v == value })
	return append([]string{value}, list...)
}

// trimTo bounds a list's length from the front. A non-positive limit means
// unbounded, matching the route semantics where an absent limit parameter
// reads as "return everything".
func trimTo(list []string, limit int) []string {
	if limit <= 0 {
		return list
	}
	if len(list) > limit {
		return list[:limit]
	}
	return list
}

// configKey is the KV key that stores the configuration document.
const configKey = "config"

// GetConfigDoc reads the raw JSON configuration document. A missing document
// returns nil without an error.
func (s *Store) GetConfigDoc(ctx context.Context) (json.RawMessage, error) {
	resp, err := s.kv.Get(ctx, "armor", configKey)
	if err != nil {
		return nil, err
	}
	if !resp.Found {
		return nil, nil
	}
	return json.RawMessage(resp.ValueJson), nil
}

// PutConfigDoc stores one configuration document.
func (s *Store) PutConfigDoc(ctx context.Context, view any) error {
	_, err := s.kv.Put(ctx, "armor", configKey, view)
	return err
}
