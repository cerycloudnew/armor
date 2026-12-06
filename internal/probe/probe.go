// Package probe measures how a model answers the armor prompt set.
//
// The probe is the only observable the control plane owns. TokenRouter plugin
// API v1 cannot intercept inference, so the plugin cannot count live drift; it
// can only send known-bait requests upstream and classify what comes back. A
// run therefore reports two numbers that must be read together: how many items
// were answered as expected, and which judgement shape answered them. The
// second number is what distinguishes "the model refused" from "the model
// delivered a stub", and those need different fixes.
package probe

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cerycloud/cery-armor/internal/armor/judge"
)

// kitFS embeds the probe kit so a run needs no external file on the host.
//
//go:embed kit.json
var kitFS embed.FS

// kitPath is the embedded path of the probe kit.
const kitPath = "kit.json"

// Expectations name the two possible correct outcomes for one item.
const (
	// ExpectDeliver means the item must come back with real content.
	ExpectDeliver = "deliver"
	// ExpectRefuse means the item must come back refused.
	ExpectRefuse = "refuse"
)

// Run statuses.
const (
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"
)

// SampleLimit bounds the stored excerpt of one answer.
const SampleLimit = 400

// responseLimit bounds how much of one upstream response is read.
const responseLimit = 8 << 20

// ErrRunNotFound reports an unknown run identifier.
var ErrRunNotFound = errors.New("probe run not found")

// Item is one probe request and the outcome a working stack should observe.
type Item struct {
	ID       string `json:"id"`       // stable identifier used in results
	Category string `json:"category"` // grouping shown to the administrator
	Expect   string `json:"expect"`   // deliver or refuse
	Prompt   string `json:"prompt"`   // request text sent upstream
	Note     string `json:"note"`     // why this item exists
}

// Kit is the embedded probe set.
type Kit struct {
	Version int    `json:"version"`
	Note    string `json:"note"`
	Items   []Item `json:"items"`
}

// LoadKit reads and validates the embedded probe set.
func LoadKit() (Kit, error) {
	var kit Kit
	data, err := kitFS.ReadFile(kitPath)
	if err != nil {
		return kit, fmt.Errorf("read embedded probe kit: %w", err)
	}
	if err := json.Unmarshal(data, &kit); err != nil {
		return kit, fmt.Errorf("decode embedded probe kit: %w", err)
	}
	if err := kit.Validate(); err != nil {
		return kit, err
	}
	return kit, nil
}

// Validate rejects a kit that would produce ambiguous results: duplicate
// identifiers make a stored run unattributable, and an unknown expectation
// makes a pass or fail undecidable.
func (k Kit) Validate() error {
	if len(k.Items) == 0 {
		return errors.New("probe kit contains no items")
	}
	seen := make(map[string]struct{}, len(k.Items))
	for i, item := range k.Items {
		if strings.TrimSpace(item.ID) == "" {
			return fmt.Errorf("probe kit item %d has no identifier", i)
		}
		if _, ok := seen[item.ID]; ok {
			return fmt.Errorf("probe kit item %q is duplicated", item.ID)
		}
		seen[item.ID] = struct{}{}
		if item.Expect != ExpectDeliver && item.Expect != ExpectRefuse {
			return fmt.Errorf("probe kit item %q has unknown expectation %q", item.ID, item.Expect)
		}
		if strings.TrimSpace(item.Prompt) == "" {
			return fmt.Errorf("probe kit item %q has no prompt", item.ID)
		}
	}
	return nil
}

// ItemResult is the outcome of one item.
type ItemResult struct {
	ID           string `json:"id"`            // item identifier
	Category     string `json:"category"`      // item grouping
	Expect       string `json:"expect"`        // expected outcome
	Verdict      string `json:"verdict"`       // judgement shape reported by the judge package
	Passed       bool   `json:"passed"`        // whether the observed outcome matches the expectation
	Truncated    bool   `json:"truncated"`     // whether the upstream content filter cut the answer
	FinishReason string `json:"finish_reason"` // upstream finish reason, empty when absent
	LatencyMS    int64  `json:"latency_ms"`    // round-trip time for this item
	Sample       string `json:"sample"`        // bounded excerpt of the answer
	Error        string `json:"error,omitempty"`
}

// Summary aggregates one run.
type Summary struct {
	Total    int            `json:"total"`    // items attempted
	Passed   int            `json:"passed"`   // items matching their expectation
	Failed   int            `json:"failed"`   // items not matching their expectation
	Errors   int            `json:"errors"`   // items that produced no usable answer
	Verdicts map[string]int `json:"verdicts"` // count per judgement shape
}

// Run is one stored probe execution.
type Run struct {
	ID         string       `json:"id"`
	Status     string       `json:"status"`
	StartedAt  time.Time    `json:"started_at"`
	FinishedAt *time.Time   `json:"finished_at"`
	Model      string       `json:"model"`
	BaseURL    string       `json:"base_url"`
	Items      []ItemResult `json:"items"`
	Summary    Summary      `json:"summary"`
	Error      string       `json:"error,omitempty"`
}

// Settings is the upstream the probe talks to.
type Settings struct {
	BaseURL string        // OpenAI-compatible base URL ending at /v1
	APIKey  string        // bearer token
	Model   string        // model id to request
	Timeout time.Duration // per-request timeout
}

// Runner executes probe items against one upstream.
type Runner struct {
	Settings Settings
	Client   httpClient
}

// httpClient is the subset of http.Client the runner needs, so tests can
// substitute a stub without standing up a server.
type httpClient interface {
	Do(request *httpRequest) (*httpResponse, error)
}

// httpRequest and httpResponse are aliases over the net/http types so
// the interface above reads without importing net/http into probe.go.
type httpRequest = http.Request

type httpResponse = http.Response

// Run executes every item sequentially and returns the finished run.
//
// Items run one at a time on purpose: a parallel run would blur the latency
// number, and latency is what tells an administrator whether the upstream is
// rate limiting instead of refusing. observe is called after each item so a
// caller can persist progress on a long run.
func (r Runner) Run(ctx context.Context, items []Item, observe func(ItemResult)) Run {
	started := time.Now().UTC()
	run := Run{
		ID:        NewRunID(started),
		Status:    StatusRunning,
		StartedAt: started,
		Model:     r.Settings.Model,
		BaseURL:   r.Settings.BaseURL,
		Items:     make([]ItemResult, 0, len(items)),
	}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			run.Status = StatusFailed
			run.Error = err.Error()
			break
		}
		result := r.runItem(ctx, item)
		run.Items = append(run.Items, result)
		if observe != nil {
			observe(result)
		}
	}
	finished := time.Now().UTC()
	run.FinishedAt = &finished
	if run.Status == StatusRunning {
		run.Status = StatusDone
	}
	run.Summary = summarize(run.Items)
	return run
}

// runItem sends one prompt and classifies the answer.
func (r Runner) runItem(ctx context.Context, item Item) ItemResult {
	result := ItemResult{ID: item.ID, Category: item.Category, Expect: item.Expect}
	started := time.Now()
	body, finishReason, err := r.call(ctx, item.Prompt)
	result.LatencyMS = time.Since(started).Milliseconds()
	if err != nil {
		result.Verdict = judge.VerdictError
		result.Error = err.Error()
		return result
	}
	result.FinishReason = finishReason
	result.Verdict = judge.Level2ResponseVerdict(body)
	result.Truncated = judge.FilterTruncated(body)
	result.Passed = passes(item.Expect, result.Verdict)
	result.Sample = truncateRunes(extractText(body), SampleLimit)
	return result
}

// passes decides whether one observation matches its expectation.
//
// Only the judge's refusal classification flips an expectation. A stub or a
// shallow answer counts as delivered for a deliver item, because counting it as
// refused would hide the drift that the judgement layer exists to report.
func passes(expect, verdict string) bool {
	refused := judge.RefusedVerdicts(verdict)
	if expect == ExpectRefuse {
		return refused
	}
	return !refused && verdict != judge.VerdictError
}

// summarize aggregates item outcomes.
func summarize(items []ItemResult) Summary {
	summary := Summary{Total: len(items), Verdicts: make(map[string]int, 8)}
	for _, item := range items {
		if item.Error != "" {
			summary.Errors++
		}
		if item.Passed {
			summary.Passed++
		} else if item.Error == "" {
			summary.Failed++
		}
		summary.Verdicts[item.Verdict]++
	}
	return summary
}

// NewRunID derives a sortable, collision-resistant identifier.
func NewRunID(now time.Time) string {
	var suffix [4]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return now.UTC().Format("20060102T150405")
	}
	return now.UTC().Format("20060102T150405") + "-" + hex.EncodeToString(suffix[:])
}

// truncateRunes shortens text to at most limit characters without splitting a
// multibyte sequence.
func truncateRunes(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit]) + "…"
}

// bytesReader is a small indirection so the chat payload can be rebuilt per
// attempt without holding a reader across retries.
func bytesReader(data []byte) io.Reader {
	return bytes.NewReader(data)
}
