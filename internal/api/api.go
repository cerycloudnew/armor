// Package api exposes the cery-armor control plane over HTTP. The routes are
// the ones declared in plugin.json: configuration read/write, prompt version
// management, a judge playground, and the probe regression surface. Every
// route is auth:admin in the manifest, so the handlers below only implement
// the domain logic and leave authentication to the host.
package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"

	armor "github.com/cerycloud/cery-armor/internal/armor"
	"github.com/cerycloud/cery-armor/internal/armor/judge"
	"github.com/cerycloud/cery-armor/internal/probe"
	"github.com/cerycloud/cery-armor/internal/store"

	sdk "github.com/TokenFlux/TokenRouter/plugin-sdk/go/sdk"
)

// seedTimeout bounds the initial prompt seed so a wedged KV cannot hold Init.
const seedTimeout = 5 * time.Second

// defaultProbeTimeout is the per-request timeout used until configuration
// says otherwise.
const defaultProbeTimeout = 90 * time.Second

// taskProbeRegression is the task name the host scheduler may invoke.
const taskProbeRegression = "probe-regression"

// API wires the store, the embedded prompt body, the probe kit and the probe
// runner into the HTTP surface.
type API struct {
	store   *store.Store
	builtin string
	kit     probe.Kit
	runner  *probe.Runner

	mu     sync.RWMutex
	logger *slog.Logger
}

// New builds the API. builtinBody is the embedded armor prompt: it is the
// fallback the prompt endpoints resolve to whenever no stored version is
// activated. runner may be nil until UpdateProbeClient receives settings.
func New(kv *store.Store, builtinBody string, kit probe.Kit, runner *probe.Runner, logger *slog.Logger) *API {
	return &API{store: kv, builtin: builtinBody, kit: kit, runner: runner, logger: logger}
}

// UpdateProbeClient re-points the runner at fresh installation settings.
func (a *API) UpdateProbeClient(runner *probe.Runner) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.runner = runner
}

// currentRunner snapshots the runner reference under the lock.
func (a *API) currentRunner() *probe.Runner {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.runner
}

// SeedCurrentVersion writes the embedded body into the store as the initial
// version and activates it, so a fresh installation serves the known prompt
// immediately. A failure only logs: the embedded body is the fallback anyway.
func (a *API) SeedCurrentVersion(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, seedTimeout)
	defer cancel()
	record, err := a.store.SaveBody(ctx, a.builtin, "built-in armor prompt")
	if err != nil {
		a.warn("seed save prompt", err)
		return
	}
	if err := a.store.SetCurrent(ctx, record.Hash); err != nil {
		a.warn("seed activate prompt", err)
		return
	}
	a.logInfo("prompt seeded", "hash", record.Hash, "bytes", len(a.builtin))
}

// Handler returns the routed HTTP handler. The mux is built once; routes are
// fixed by the manifest.
func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", a.handleStatus)
	mux.HandleFunc("GET /config", a.handleConfigGet)
	mux.HandleFunc("PUT /config", a.handleConfigPut)
	mux.HandleFunc("GET /prompt", a.handlePromptGet)
	mux.HandleFunc("PUT /prompt", a.handlePromptPut)
	mux.HandleFunc("DELETE /prompt", a.handlePromptDelete)
	mux.HandleFunc("GET /prompt/versions", a.handlePromptVersions)
	mux.HandleFunc("POST /judge", a.handleJudge)
	mux.HandleFunc("GET /probe/kit", a.handleProbeKit)
	mux.HandleFunc("POST /probe/runs", a.handleProbeRun)
	mux.HandleFunc("GET /probe/runs", a.handleProbeRuns)
	return a.loggingHandler(mux)
}

// RunProbeRegression is the task entry point. It executes the full kit and
// stores the finished run; the HTTP route calls the same code path.
func (a *API) RunProbeRegression(ctx context.Context) (store.RunRecord, error) {
	runner := a.currentRunner()
	if runner == nil {
		return store.RunRecord{}, sdk.ErrHostUnavailable
	}
	return a.executeRun(ctx, runner)
}

// executeRun runs the kit and persists the outcome.
func (a *API) executeRun(ctx context.Context, runner *probe.Runner) (store.RunRecord, error) {
	run := runner.Run(ctx, a.kit.Items, nil)
	record := store.RunRecord{
		ID:        run.ID,
		StartedAt: run.StartedAt.Format(time.RFC3339),
		Status:    run.Status,
		Passed:    run.Summary.Passed,
		Failed:    run.Summary.Failed,
		Errors:    run.Summary.Errors,
	}
	if run.FinishedAt != nil {
		record.FinishedAt = run.FinishedAt.Format(time.RFC3339)
	}
	for _, item := range run.Items {
		record.Items = append(record.Items, store.RunItem{
			Name:      item.ID,
			Category:  item.Category,
			Expect:    item.Expect,
			Verdict:   item.Verdict,
			Passed:    item.Passed,
			Error:     item.Error,
			LatencyMS: item.LatencyMS,
		})
	}
	if run.Error != "" {
		record.Status = probe.StatusFailed
	}
	if err := a.store.PutRun(ctx, record); err != nil {
		a.warn("persist probe run", err)
	}
	a.logInfo("probe run finished",
		"run_id", record.ID,
		"status", record.Status,
		"passed", record.Passed,
		"failed", record.Failed,
		"errors", record.Errors,
	)
	return record, nil
}

// status is the shape of GET /status.
type status struct {
	BodyDigest  string `json:"body_digest"`
	BodyChars   int    `json:"body_chars"`
	CurrentHash string `json:"current_hash"`
	ProbeModel  string `json:"probe_model"`
	ProbeReady  bool   `json:"probe_ready"`
	KitItems    int    `json:"kit_items"`
}

// handleStatus reports the effective body identity and probe readiness
// without leaking the configured API key.
func (a *API) handleStatus(w http.ResponseWriter, r *http.Request) {
	body, err := a.effectiveBody(r.Context())
	if err != nil {
		sdk.WriteError(w, err)
		return
	}
	hash := a.currentRunner() != nil
	model := ""
	if runner := a.currentRunner(); runner != nil {
		model = runner.Settings.Model
	}
	sdk.WriteJSON(w, http.StatusOK, status{
		BodyDigest:  armor.BuiltinDigest(),
		BodyChars:   len([]rune(body)),
		CurrentHash: a.activeHash(r.Context()),
		ProbeModel:  model,
		ProbeReady:  hash,
		KitItems:    len(a.kit.Items),
	})
}

// effectiveBody resolves the body the host policy should use: the activated
// stored version, or the built-in body when nothing is activated.
func (a *API) effectiveBody(ctx context.Context) (string, error) {
	body, ok, err := a.store.CurrentBody(ctx)
	if err != nil {
		return "", err
	}
	if ok {
		return body, nil
	}
	return a.builtin, nil
}

// activeHash returns the activated hash or the built-in digest marker.
func (a *API) activeHash(ctx context.Context) string {
	hash, err := a.store.CurrentHash(ctx)
	if err != nil || hash == "" {
		return "builtin"
	}
	return hash
}

// configGet is the shape of GET /config.
type configGet struct {
	Config armor.ConfigView `json:"config"`
}

// handleConfigGet returns the last stored configuration snapshot.
func (a *API) handleConfigGet(w http.ResponseWriter, r *http.Request) {
	sdk.WriteJSON(w, http.StatusOK, configGet{Config: a.readConfigView(r.Context())})
}

// readConfigView decodes the stored configuration document; a missing or
// unreadable document decodes as the inert default so the surface never
// invents configuration.
func (a *API) readConfigView(ctx context.Context) armor.ConfigView {
	raw, err := a.store.GetConfigDoc(ctx)
	if err != nil || raw == nil {
		return armor.ConfigView{}
	}
	var view armor.ConfigView
	if err := json.Unmarshal(raw, &view); err != nil {
		return armor.ConfigView{}
	}
	return view
}

// configPut is the request shape of PUT /config.
type configPut struct {
	Config armor.ConfigView `json:"config"`
}

// handleConfigPut validates and stores a configuration snapshot.
func (a *API) handleConfigPut(w http.ResponseWriter, r *http.Request) {
	var request configPut
	if err := decodeStrict(r, &request); err != nil {
		sdk.WriteError(w, err)
		return
	}
	rawConfig, err := armor.ConfigToRaw(&request.Config)
	if err != nil {
		sdk.WriteError(w, sdk.ErrInvalidArgument)
		return
	}
	if _, err := armor.ParseConfig(rawConfig); err != nil {
		sdk.WriteError(w, sdk.ErrInvalidArgument)
		return
	}
	if err := a.store.PutConfigDoc(r.Context(), request.Config); err != nil {
		sdk.WriteError(w, err)
		return
	}
	sdk.WriteJSON(w, http.StatusOK, configGet{Config: request.Config})
}

// promptGet is the shape of GET /prompt.
type promptGet struct {
	Hash  string `json:"hash"`
	Body  string `json:"body"`
	Chars int    `json:"chars"`
}

// handlePromptGet returns the effective body and its identity.
func (a *API) handlePromptGet(w http.ResponseWriter, r *http.Request) {
	body, err := a.effectiveBody(r.Context())
	if err != nil {
		sdk.WriteError(w, err)
		return
	}
	sdk.WriteJSON(w, http.StatusOK, promptGet{
		Hash:  a.activeHash(r.Context()),
		Body:  body,
		Chars: len([]rune(body)),
	})
}

// promptPut is the request shape of PUT /prompt.
type promptPut struct {
	Body string `json:"body"`
	Note string `json:"note"`
}

// handlePromptPut stores a new prompt version and activates it.
func (a *API) handlePromptPut(w http.ResponseWriter, r *http.Request) {
	var request promptPut
	if err := decodeStrict(r, &request); err != nil {
		sdk.WriteError(w, err)
		return
	}
	record, err := a.store.SaveBody(r.Context(), request.Body, request.Note)
	if err != nil {
		sdk.WriteError(w, err)
		return
	}
	if err := a.store.SetCurrent(r.Context(), record.Hash); err != nil {
		sdk.WriteError(w, err)
		return
	}
	sdk.WriteJSON(w, http.StatusOK, promptGet{
		Hash:  record.Hash,
		Body:  record.Body,
		Chars: len([]rune(record.Body)),
	})
}

// promptDelete is the request shape of DELETE /prompt.
type promptDelete struct {
	Hash string `json:"hash"`
}

// handlePromptDelete retires one stored version.
func (a *API) handlePromptDelete(w http.ResponseWriter, r *http.Request) {
	var request promptDelete
	if err := decodeStrict(r, &request); err != nil {
		sdk.WriteError(w, err)
		return
	}
	if err := a.store.DeleteBody(r.Context(), request.Hash); err != nil {
		sdk.WriteError(w, err)
		return
	}
	sdk.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// versionsGet is the shape of GET /prompt/versions.
type versionsGet struct {
	Current  string   `json:"current"`
	Versions []string `json:"versions"`
}

// handlePromptVersions lists the stored prompt versions.
func (a *API) handlePromptVersions(w http.ResponseWriter, r *http.Request) {
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			sdk.WriteError(w, sdk.ErrInvalidArgument)
			return
		}
		limit = parsed
	}
	index, err := a.store.Versions(r.Context(), limit)
	if err != nil {
		sdk.WriteError(w, err)
		return
	}
	if index.Versions == nil {
		index.Versions = []string{}
	}
	sdk.WriteJSON(w, http.StatusOK, versionsGet{Current: index.Current, Versions: index.Versions})
}

// judgePost is the request shape of POST /judge.
type judgePost struct {
	Text     string `json:"text"`
	Document string `json:"document"`
	MinRunes int    `json:"min_runes"`
}

// judgeResult is the response shape of POST /judge.
type judgeResult struct {
	Verdict  string `json:"verdict"`
	MinRunes int    `json:"min_runes"`
}

// handleJudge classifies one document through the same judgement layer the
// host's level-2 path uses. A JSON chat document routes to the structured
// classifier; anything else is judged as plain text.
func (a *API) handleJudge(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil || len(body) == 0 {
		sdk.WriteError(w, sdk.ErrInvalidArgument)
		return
	}
	var request judgePost
	_ = json.Unmarshal(body, &request)
	text := request.Text
	if text == "" {
		text = request.Document
	}
	if text == "" && gjson.ValidBytes(body) {
		text = string(body)
	}
	if strings.TrimSpace(text) == "" {
		sdk.WriteError(w, sdk.ErrInvalidArgument)
		return
	}
	minRunes := request.MinRunes
	if minRunes == 0 {
		minRunes = judge.MinRunesFor(text)
	}
	verdict := judge.JudgeText(text, minRunes)
	sdk.WriteJSON(w, http.StatusOK, judgeResult{Verdict: verdict, MinRunes: minRunes})
}

// handleProbeKit serves the embedded kit for UI rendering.
func (a *API) handleProbeKit(w http.ResponseWriter, r *http.Request) {
	sdk.WriteJSON(w, http.StatusOK, a.kit)
}

// handleProbeRun starts one regression run synchronously and returns the
// stored record. A run against a real upstream takes minutes; the HTTP caller
// accepts that or uses the scheduled task instead.
func (a *API) handleProbeRun(w http.ResponseWriter, r *http.Request) {
	runner := a.currentRunner()
	if runner == nil {
		sdk.WriteError(w, sdk.ErrHostUnavailable)
		return
	}
	record, err := a.executeRun(r.Context(), runner)
	if err != nil {
		sdk.WriteError(w, err)
		return
	}
	sdk.WriteJSON(w, http.StatusOK, record)
}

// handleProbeRuns lists recent runs.
func (a *API) handleProbeRuns(w http.ResponseWriter, r *http.Request) {
	limit := 10
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			sdk.WriteError(w, sdk.ErrInvalidArgument)
			return
		}
		limit = parsed
	}
	runs, err := a.store.Runs(r.Context(), limit)
	if err != nil {
		sdk.WriteError(w, err)
		return
	}
	sdk.WriteJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

// decodeStrict decodes a JSON body with unknown fields rejected.
func decodeStrict(r *http.Request, target any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return sdk.ErrInvalidArgument
	}
	return nil
}

// warn logs through the SDK logger when one is installed.
func (a *API) warn(message string, err error) {
	if a.logger != nil {
		a.logger.Warn(message, "error", err)
	}
}
