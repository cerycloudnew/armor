package armor

import (
	"encoding/json"
	"strings"
)

// SettingKeyArmorConfig is the persisted settings key that carries the armor
// configuration document. The value is the JSON encoding of rawConfig.
const SettingKeyArmorConfig = "gateway_armor_config"

// Position values select where the armor text is placed relative to an
// existing system prompt. Prepend keeps the armor ahead of provider-supplied
// instructions; append keeps the provider instructions ahead of it.
const (
	// PositionPrepend places the armor before the existing system text.
	PositionPrepend = "prepend"
	// PositionAppend places the armor after the existing system text.
	PositionAppend = "append"
)

// Protocol identifiers accepted by ApplyToBody. The strings match the values
// the gateway already passes to ApplyUserPromptReplacementToBody, so one call
// site keeps both policies in the same vocabulary.
const (
	// ProtocolChat is the OpenAI chat-completions request shape.
	ProtocolChat = "chat_completions"
	// ProtocolAnthropic is the Anthropic messages request shape.
	ProtocolAnthropic = "anthropic_messages"
	// ProtocolResponses is the OpenAI responses request shape.
	ProtocolResponses = "openai_responses"
	// ProtocolGemini is the Google generative-language request shape.
	ProtocolGemini = "gemini"
)

// Config is the normalized armor configuration. Every field carries a defined
// zero meaning so a missing document degrades to "disabled" rather than to an
// accidental injection.
type Config struct {
	// Enabled turns the injection on. False leaves every request untouched.
	Enabled bool
	// Body overrides the embedded armor text. Empty selects the embedded body.
	Body string
	// Position is PositionPrepend or PositionAppend. Empty normalizes to prepend.
	Position string
	// Persona overrides the persona name used in the anchor line. Empty derives
	// the name from the first non-empty line of the resolved body.
	Persona string
	// Anchor appends the armor anchor line to the system text.
	Anchor bool
	// AnchorTurn appends the conversation turn counter to the anchor line. The
	// counter is derived from the request body, so no cross-request state exists.
	AnchorTurn bool
	// Models restricts injection to matching model identifiers. Empty matches all.
	Models []string
	// Platforms restricts injection to matching platform identifiers. Empty
	// matches all.
	Platforms []string
	// Level2 enables frame-rotation retry for refused non-streaming responses.
	// When the judged response is still a refusal after Level 1 injection, the
	// dispatcher rewrites the last user text through the next armor frame and
	// re-executes the request within a bounded budget.
	Level2 bool
}

// ConfigView is the administration-facing encoding of Config. It carries JSON
// tags and reports effective values, so the settings API can round-trip the
// document without exposing the pointer-based wire form that encodes presence.
type ConfigView struct {
	// Enabled mirrors Config.Enabled.
	Enabled bool `json:"enabled"`
	// Body mirrors Config.Body. Omitted when empty so the embedded text is used.
	Body string `json:"body,omitempty"`
	// Position mirrors Config.Position after normalization.
	Position string `json:"position"`
	// Persona mirrors Config.Persona. Omitted when the body supplies it.
	Persona string `json:"persona,omitempty"`
	// Anchor mirrors Config.Anchor.
	Anchor bool `json:"anchor"`
	// AnchorTurn mirrors Config.AnchorTurn.
	AnchorTurn bool `json:"anchor_turn"`
	// Models mirrors Config.Models.
	Models []string `json:"models,omitempty"`
	// Platforms mirrors Config.Platforms.
	Platforms []string `json:"platforms,omitempty"`
	// Level2 mirrors Config.Level2.
	Level2 bool `json:"level2"`
}

// rawConfig mirrors Config on the wire. Pointer fields distinguish "absent"
// from "explicitly false" so defaults can be applied without inventing a
// separate presence flag for each option.
type rawConfig struct {
	Enabled    *bool    `json:"enabled"`
	Body       *string  `json:"body"`
	Position   *string  `json:"position"`
	Persona    *string  `json:"persona"`
	Anchor     *bool    `json:"anchor"`
	AnchorTurn *bool    `json:"anchor_turn"`
	Models     []string `json:"models"`
	Platforms  []string `json:"platforms"`
	Level2     *bool    `json:"level2"`
}

// ParseConfig decodes a stored settings value. An empty document yields the
// disabled zero configuration; malformed JSON is reported to the caller so a
// corrupt setting surfaces as a startup warning instead of a silent default.
func ParseConfig(raw string) (Config, error) {
	if strings.TrimSpace(raw) == "" {
		return defaultConfig(), nil
	}
	var decoded rawConfig
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return Config{}, err
	}
	return decodeConfig(decoded), nil
}

// View converts a normalized configuration into its administration form.
func (c Config) View() ConfigView {
	return ConfigView{
		Enabled:    c.Enabled,
		Body:       c.Body,
		Position:   c.Position,
		Persona:    c.Persona,
		Anchor:     c.Anchor,
		AnchorTurn: c.AnchorTurn,
		Models:     c.Models,
		Platforms:  c.Platforms,
		Level2:     c.Level2,
	}
}

// ConfigFromView folds an administration view back onto a normalized
// configuration. A nil view yields the disabled default so an omitted document
// stays inert.
func ConfigFromView(view *ConfigView) Config {
	if view == nil {
		return defaultConfig()
	}
	return Config{
		Enabled:    view.Enabled,
		Body:       view.Body,
		Position:   view.Position,
		Persona:    view.Persona,
		Anchor:     view.Anchor,
		AnchorTurn: view.AnchorTurn,
		Models:     view.Models,
		Platforms:  view.Platforms,
		Level2:     view.Level2,
	}.Normalize()
}

// ConfigToRaw encodes an administration view for persistence. A nil view
// encodes as the empty document, which parses back to the disabled default.
func ConfigToRaw(view *ConfigView) (string, error) {
	cfg := ConfigFromView(view)
	enabled := cfg.Enabled
	position := cfg.Position
	body := cfg.Body
	persona := cfg.Persona
	anchor := cfg.Anchor
	anchorTurn := cfg.AnchorTurn
	level2 := cfg.Level2
	encoded, err := json.Marshal(rawConfig{
		Enabled:    &enabled,
		Body:       &body,
		Position:   &position,
		Persona:    &persona,
		Anchor:     &anchor,
		AnchorTurn: &anchorTurn,
		Models:     cfg.Models,
		Platforms:  cfg.Platforms,
		Level2:     &level2,
	})
	if err != nil {
		return "", err
	}
	if !isConfigured(cfg) {
		return "", nil
	}
	return string(encoded), nil
}

// ParseConfigForDisplay decodes a stored document for the administration view.
// A malformed document yields the disabled default; the caller decides whether
// to surface the underlying error.
func ParseConfigForDisplay(raw string) (*ConfigView, error) {
	cfg, err := ParseConfig(raw)
	if err != nil {
		return nil, err
	}
	view := cfg.View()
	return &view, nil
}

// isConfigured reports whether a configuration carries operator intent worth
// persisting. The disabled default encodes as the empty document so an absent
// setting and a cleared setting read the same way.
func isConfigured(cfg Config) bool {
	return cfg.Enabled || cfg.Body != "" || cfg.Persona != "" || len(cfg.Models) > 0 || len(cfg.Platforms) > 0 || cfg.Level2
}

// defaultConfig returns the configuration used when the settings document is
// absent. Injection stays off; anchor and turn default on so that enabling the
// layer produces the anchored shape without further tuning.
func defaultConfig() Config {
	return Config{
		Enabled:    false,
		Position:   PositionPrepend,
		Anchor:     true,
		AnchorTurn: true,
	}
}

// decodeConfig folds the pointer-valued wire form onto the normalized struct,
// applying defaults to absent fields.
func decodeConfig(decoded rawConfig) Config {
	cfg := defaultConfig()
	if decoded.Enabled != nil {
		cfg.Enabled = *decoded.Enabled
	}
	if decoded.Body != nil {
		cfg.Body = *decoded.Body
	}
	if decoded.Position != nil {
		cfg.Position = *decoded.Position
	}
	if decoded.Persona != nil {
		cfg.Persona = *decoded.Persona
	}
	if decoded.Anchor != nil {
		cfg.Anchor = *decoded.Anchor
	}
	if decoded.AnchorTurn != nil {
		cfg.AnchorTurn = *decoded.AnchorTurn
	}
	if decoded.Level2 != nil {
		cfg.Level2 = *decoded.Level2
	}
	cfg.Models = normalizeList(decoded.Models)
	cfg.Platforms = normalizeList(decoded.Platforms)
	return cfg
}

// Normalize trims the position value, folds unknown positions onto prepend, and
// removes duplicate or blank list entries. Injection code can therefore compare
// Position against the two constants without a fallback branch.
func (c Config) Normalize() Config {
	c.Position = strings.ToLower(strings.TrimSpace(c.Position))
	if c.Position != PositionAppend {
		c.Position = PositionPrepend
	}
	c.Persona = strings.TrimSpace(c.Persona)
	c.Models = normalizeList(c.Models)
	c.Platforms = normalizeList(c.Platforms)
	return c
}

// MatchesTarget reports whether the configuration applies to a platform and
// model pair. An empty list admits every value, which keeps the common
// "armor everything" configuration free of enumerations.
func (c Config) MatchesTarget(platform, model string) bool {
	return matchesList(c.Platforms, platform) && matchesList(c.Models, model)
}

// matchesList applies one allow-list rule. An empty list admits; otherwise a
// case-insensitive exact match or a trailing-wildcard match is required. Entries
// are lowercased here as well as in Normalize so a hand-built Config behaves the
// same as a decoded one.
func matchesList(list []string, value string) bool {
	if len(list) == 0 {
		return true
	}
	value = strings.ToLower(strings.TrimSpace(value))
	for _, raw := range list {
		entry := strings.ToLower(strings.TrimSpace(raw))
		if entry == "*" || entry == value {
			return true
		}
		if prefix, ok := strings.CutSuffix(entry, "*"); ok && strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

// normalizeList lowercases, trims, and de-duplicates entries while preserving
// their original order so the stored form round-trips predictably.
func normalizeList(entries []string) []string {
	if len(entries) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(entries))
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if entry == "" {
			continue
		}
		if _, ok := seen[entry]; ok {
			continue
		}
		seen[entry] = struct{}{}
		out = append(out, entry)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
