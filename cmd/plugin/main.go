// Package main starts the Cery Armor plugin process. Init wires the plugin's
// HTTP surface onto the store and the judge/probe services; every contribution
// the host sees comes from the interfaces this single implementation satisfies.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	sdk "github.com/TokenFlux/TokenRouter/plugin-sdk/go/sdk"
	"github.com/cerycloud/cery-armor/internal/api"
	"github.com/cerycloud/cery-armor/internal/armor"
	"github.com/cerycloud/cery-armor/internal/probe"
	"github.com/cerycloud/cery-armor/internal/store"
)

const (
	// seedTimeout bounds the startup prompt seeding call. Seeding failure is a
	// warning, not a startup failure, because the embedded body remains the
	// fallback for every read.
	seedTimeout = 5 * time.Second

	// probeTimeout is the per-request timeout applied when no explicit
	// probe_timeout_seconds configuration overrides it.
	defaultProbeTimeout = 90 * time.Second

	// taskProbeRegression is the only task name the plugin accepts.
	taskProbeRegression = "probe-regression"
)

// plugin implements the host contract: lifecycle plus HTTP surface, config
// refresh, health, and graceful shutdown.
type plugin struct {
	env      *sdk.Env
	api      *api.API
	handler  http.Handler
	started  time.Time
	shutdown *sync.Once

	mu     sync.RWMutex
	config sdk.Config
}

// Interface guarantees: every contribution is declared by the manifest, and a
// missing implementation surfaces at compile time instead of at install time.
var (
	_ sdk.Plugin        = (*plugin)(nil)
	_ sdk.HTTPPlugin    = (*plugin)(nil)
	_ sdk.ConfigWatcher = (*plugin)(nil)
	_ sdk.HealthChecker = (*plugin)(nil)
	_ sdk.Shutdowner    = (*plugin)(nil)
)

// Init stores the environment, builds the service graph, and seeds the prompt
// store so the first status read already shows the shipped body.
func (p *plugin) Init(ctx context.Context, env *sdk.Env) error {
	p.mu.Lock()
	p.env = env
	p.config = env.Config
	p.started = time.Now()
	p.shutdown = &sync.Once{}
	p.mu.Unlock()

	env.Logger.Info("plugin init start",
		"plugin_id", env.PluginID,
		"version", env.Version,
		"previous_version", env.PreviousVersion,
		"host_version", env.HostVersion,
		"state_dir", env.StateDir,
		"permissions", strings.Join(env.Permissions, ","),
	)

	kvStore := store.New(env.Host.KV)
	runner := &probe.Runner{Settings: p.settings(), Client: &http.Client{Timeout: p.settings().Timeout}}
	kit, err := probe.LoadKit()
	if err != nil {
		env.Logger.Error("plugin init failed loading probe kit", "error", err.Error())
		return fmt.Errorf("load embedded probe kit: %w", err)
	}
	p.api = api.New(kvStore, armor.BuiltinBody(), kit, runner, env.Logger)
	p.handler = p.api.Handler()

	seedCtx, cancel := context.WithTimeout(context.Background(), seedTimeout)
	defer cancel()
	p.api.SeedCurrentVersion(seedCtx)
	env.Logger.Info("plugin init complete", "builtin_body_bytes", len(armor.BuiltinBody()))
	return nil
}

// settings reads the operator-facing configuration fields. Unknown keys fall
// back to safe defaults so a partially configured plugin still starts.
func (p *plugin) settings() probe.Settings {
	p.mu.RLock()
	cfg := p.config
	p.mu.RUnlock()
	timeout := time.Duration(cfg.Int("probe_timeout_seconds")) * time.Second
	if timeout <= 0 {
		timeout = defaultProbeTimeout
	}
	return probe.Settings{
		BaseURL: cfg.String("upstream_base_url"),
		APIKey:  cfg.Secret("upstream_api_key"),
		Model:   cfg.String("probe_model"),
		Timeout: timeout,
	}
}

// ConfigChanged publishes the new snapshot for later reads and rebuilds the
// probe client so a changed base URL takes effect without a restart.
func (p *plugin) ConfigChanged(ctx context.Context, cfg sdk.Config) error {
	_ = ctx
	p.mu.Lock()
	p.config = cfg
	p.mu.Unlock()
	p.api.UpdateProbeClient(&probe.Runner{Settings: p.settings(), Client: &http.Client{Timeout: p.settings().Timeout}})
	p.env.Logger.Info("plugin config changed",
		"probe_timeout_seconds", p.settings().Timeout.Seconds(),
		"upstream_base_url_set", p.settings().BaseURL != "",
		"api_key_set", p.settings().APIKey != "",
		"probe_model", p.settings().Model,
	)
	return nil
}

// Health reports readiness whenever the API graph exists. Init failure already
// prevents publication, so a nil API is a temporary state at worst.
func (p *plugin) Health(ctx context.Context) error {
	_ = ctx
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.api == nil {
		return sdk.ErrHostUnavailable
	}
	return nil
}

// Shutdown releases per-process resources. The store lives in the host's KV,
// so nothing durable needs flushing here.
func (p *plugin) Shutdown(ctx context.Context) error {
	_ = ctx
	// Once-guarded so a double shutdown still logs a single exit line: this is
	// the last message the plugin writes, and it is the evidence that
	// distinguishes a graceful stop from an unexpected EOF in the host log.
	if p.shutdown != nil {
		p.shutdown.Do(func() {
			if p.env != nil && p.env.Logger != nil {
				p.env.Logger.Info("plugin shutdown", "uptime_seconds", time.Since(p.started).Seconds())
			}
		})
	}
	return nil
}

// Handler exposes the HTTP surface. The manifest declares the routes; this
// handler serves exactly those paths.
func (p *plugin) Handler() http.Handler {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.handler
}

// RunTask executes the declared regression task. Unknown names fail with a
// clear error so a manifest/implementation mismatch is visible in the host log.
func (p *plugin) RunTask(ctx context.Context, name string, now time.Time) error {
	if name != taskProbeRegression {
		p.env.Logger.Warn("plugin task rejected", "task", name)
		return sdk.ErrInvalidArgument
	}
	_, err := p.api.RunProbeRegression(ctx)
	if err != nil {
		p.env.Logger.Warn("plugin task failed", "task", name, "error", err.Error())
	}
	return err
}

func main() {
	// The SDK owns the stderr logger once Serve runs; this default covers only
	// pre-Serve failures and must stay on stderr so it reaches the host log.
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	sdk.Serve(&plugin{})
}
