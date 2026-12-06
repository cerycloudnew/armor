# cerycloud.armor

CeryRouter plugin (`cerycloud.armor`): armor prompt body versioning,
judgment playground, frame-retry simulation, and regression probes.

- `plugin.json` — manifest: routes, config schema, permissions
- `internal/armor` — injection config, prompt resolution, frame/level-2 logic
- `internal/armor/judge` — response verdict classifier (ported from the gateway)
- `internal/api` — admin HTTP API served by the plugin
- `internal/probe` — regression probe kit and runner
- `internal/store` — KV-backed prompt body store
- `web` — Vue 3 admin dashboard
- `release/` — versioned plugin archives (git-ignored; built via `plugin pack`)
