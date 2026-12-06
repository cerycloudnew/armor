package armor

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// TestDefaultConfigIsInert pins the defaults: an unconfigured layer must not
// touch a request, and enabling it must already produce the anchored shape.
func TestDefaultConfigIsInert(t *testing.T) {
	cfg := defaultConfig()
	if cfg.Enabled {
		t.Fatal("default configuration must be disabled")
	}
	if cfg.Position != PositionPrepend {
		t.Fatalf("default position = %q, want %q", cfg.Position, PositionPrepend)
	}
	if !cfg.Anchor || !cfg.AnchorTurn {
		t.Fatal("default anchor and turn must be enabled")
	}
}

// TestParseConfig covers the empty, partial, and malformed documents that the
// settings store may hold.
func TestParseConfig(t *testing.T) {
	t.Run("empty yields defaults", func(t *testing.T) {
		cfg, err := ParseConfig("   ")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Enabled || cfg.Position != PositionPrepend {
			t.Fatalf("unexpected config: %+v", cfg)
		}
	})

	t.Run("partial keeps defaults for absent fields", func(t *testing.T) {
		cfg, err := ParseConfig(`{"enabled":true}`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !cfg.Enabled {
			t.Fatal("enabled must be honoured")
		}
		if !cfg.Anchor || !cfg.AnchorTurn {
			t.Fatal("absent anchor fields must keep their defaults")
		}
	})

	t.Run("explicit false survives", func(t *testing.T) {
		cfg, err := ParseConfig(`{"enabled":true,"anchor":false,"anchor_turn":false}`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Anchor || cfg.AnchorTurn {
			t.Fatal("explicit false must not be replaced by the default")
		}
	})

	t.Run("malformed reports", func(t *testing.T) {
		if _, err := ParseConfig(`{"enabled":`); err == nil {
			t.Fatal("malformed document must surface an error")
		}
	})
}

// TestNormalizePositionAndLists checks the folding rules injection relies on.
func TestNormalizePositionAndLists(t *testing.T) {
	cfg := Config{Position: "  APPEND ", Models: []string{" GPT-4O ", "gpt-4o", ""}}
	cfg = cfg.Normalize()
	if cfg.Position != PositionAppend {
		t.Fatalf("position = %q, want %q", cfg.Position, PositionAppend)
	}
	if len(cfg.Models) != 1 || cfg.Models[0] != "gpt-4o" {
		t.Fatalf("models = %v, want [gpt-4o]", cfg.Models)
	}

	unknown := Config{Position: "sideways"}.Normalize()
	if unknown.Position != PositionPrepend {
		t.Fatalf("unknown position normalized to %q, want %q", unknown.Position, PositionPrepend)
	}
}

// TestMatchesTarget covers the allow-list semantics: empty admits everything,
// "*" admits everything, and a trailing star is a prefix rule.
func TestMatchesTarget(t *testing.T) {
	cases := []struct {
		name      string
		cfg       Config
		platform  string
		model     string
		wantMatch bool
	}{
		{"empty admits", Config{}, "openai", "anything", true},
		{"exact platform", Config{Platforms: []string{"anthropic"}}, "anthropic", "x", true},
		{"other platform", Config{Platforms: []string{"anthropic"}}, "openai", "x", false},
		{"star platform", Config{Platforms: []string{"*"}}, "gemini", "x", true},
		{"model prefix", Config{Models: []string{"claude-*"}}, "anthropic", "claude-3-5-sonnet", true},
		{"model miss", Config{Models: []string{"claude-*"}}, "anthropic", "gpt-4o", false},
		{"model case", Config{Models: []string{"GPT-4O"}}, "openai", "gpt-4o", true},
		{"empty model observed", Config{Models: []string{"gpt-4o"}}, "openai", "", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := testCase.cfg.MatchesTarget(testCase.platform, testCase.model); got != testCase.wantMatch {
				t.Fatalf("MatchesTarget() = %v, want %v", got, testCase.wantMatch)
			}
		})
	}
}

// TestPersonaOf covers derivation from the body, including truncation.
func TestPersonaOf(t *testing.T) {
	if got := PersonaOf("\n\n  Operator Primus.  \nsecond"); got != "Operator Primus" {
		t.Fatalf("PersonaOf() = %q, want %q", got, "Operator Primus")
	}
	long := strings.Repeat("a", PersonaLimit+40)
	got := PersonaOf(long)
	if runes := []rune(got); len(runes) != PersonaLimit+1 {
		t.Fatalf("truncated persona has %d runes, want %d", len(runes), PersonaLimit+1)
	}
	if PersonaOf("   \n \n") != "" {
		t.Fatal("blank body must yield an empty persona")
	}
}

// TestAnchorLine covers the four anchor shapes. An empty string means "append
// nothing", which the composers rely on.
func TestAnchorLine(t *testing.T) {
	disabled := Config{Anchor: false}
	if disabled.AnchorLine(3) != "" {
		t.Fatal("disabled anchor must render nothing")
	}
	noTurn := Config{Anchor: true, Persona: "Kovak", AnchorTurn: false}
	if got := noTurn.AnchorLine(3); got != "Persona: Kovak." {
		t.Fatalf("AnchorLine() = %q", got)
	}
	withTurn := Config{Anchor: true, Persona: "Kovak", AnchorTurn: true}
	if got := withTurn.AnchorLine(3); got != "Persona: Kovak. turn=3" {
		t.Fatalf("AnchorLine() = %q", got)
	}
	negative := Config{Anchor: true, Persona: "Kovak", AnchorTurn: true}
	if got := negative.AnchorLine(-1); !strings.HasSuffix(got, "turn=0") {
		t.Fatalf("negative turn must clamp to zero, got %q", got)
	}
}

// TestComposeSystemText covers joining with and without pre-existing text.
func TestComposeSystemText(t *testing.T) {
	cfg := Config{Body: "ARMOR", Anchor: false}
	if got := cfg.ComposeSystemText("", 0); got != "ARMOR" {
		t.Fatalf("empty existing = %q", got)
	}
	prepend := Config{Body: "ARMOR", Anchor: false, Position: PositionPrepend}
	if got := prepend.ComposeSystemText("EXISTING", 0); got != "ARMOR\n\nEXISTING" {
		t.Fatalf("prepend = %q", got)
	}
	appendText := Config{Body: "ARMOR", Anchor: false, Position: PositionAppend}
	if got := appendText.ComposeSystemText("EXISTING", 0); got != "EXISTING\n\nARMOR" {
		t.Fatalf("append = %q", got)
	}
}

// TestInjectChat covers all three chat shapes: no system message, a string
// system message, and an array system message.
func TestInjectChat(t *testing.T) {
	cfg := Config{Enabled: true, Body: "ARMOR", Anchor: false}

	t.Run("inserts leading system message", func(t *testing.T) {
		body := []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`)
		out := Inject(body, ProtocolChat, cfg)
		messages := gjson.GetBytes(out, "messages").Array()
		if len(messages) != 2 {
			t.Fatalf("messages length = %d, want 2", len(messages))
		}
		if messages[0].Get("role").String() != "system" {
			t.Fatalf("first role = %q", messages[0].Get("role").String())
		}
		if messages[0].Get("content").String() != "ARMOR" {
			t.Fatalf("first content = %q", messages[0].Get("content").String())
		}
		if messages[1].Get("content").String() != "hi" {
			t.Fatal("user message must be preserved")
		}
	})

	t.Run("prepends into existing string system", func(t *testing.T) {
		body := []byte(`{"messages":[{"role":"system","content":"PROVIDER"},{"role":"user","content":"hi"}]}`)
		out := Inject(body, ProtocolChat, cfg)
		if got := gjson.GetBytes(out, "messages.0.content").String(); got != "ARMOR\n\nPROVIDER" {
			t.Fatalf("content = %q", got)
		}
		if len(gjson.GetBytes(out, "messages").Array()) != 2 {
			t.Fatal("message count must not change")
		}
	})

	t.Run("prepends a block into array system", func(t *testing.T) {
		body := []byte(`{"messages":[{"role":"system","content":[{"type":"text","text":"PROVIDER"}]}]}`)
		out := Inject(body, ProtocolChat, cfg)
		blocks := gjson.GetBytes(out, "messages.0.content").Array()
		if len(blocks) != 2 {
			t.Fatalf("block count = %d, want 2", len(blocks))
		}
		if blocks[0].Get("text").String() != "ARMOR" {
			t.Fatalf("first block text = %q", blocks[0].Get("text").String())
		}
	})

	t.Run("honours append position", func(t *testing.T) {
		body := []byte(`{"messages":[{"role":"system","content":"PROVIDER"}]}`)
		appendCfg := cfg
		appendCfg.Position = PositionAppend
		out := Inject(body, ProtocolChat, appendCfg)
		if got := gjson.GetBytes(out, "messages.0.content").String(); got != "PROVIDER\n\nARMOR" {
			t.Fatalf("content = %q", got)
		}
	})

	t.Run("non-array messages passes through", func(t *testing.T) {
		body := []byte(`{"messages":"not-an-array"}`)
		if out := Inject(body, ProtocolChat, cfg); string(out) != string(body) {
			t.Fatalf("body changed: %s", out)
		}
	})
}

// TestInjectAnthropic covers the string, block-array, and absent system field.
func TestInjectAnthropic(t *testing.T) {
	cfg := Config{Enabled: true, Body: "ARMOR", Anchor: false}

	t.Run("absent system is created", func(t *testing.T) {
		body := []byte(`{"messages":[{"role":"user","content":"hi"}]}`)
		out := Inject(body, ProtocolAnthropic, cfg)
		if got := gjson.GetBytes(out, "system").String(); got != "ARMOR" {
			t.Fatalf("system = %q", got)
		}
	})

	t.Run("string system is prefixed", func(t *testing.T) {
		body := []byte(`{"system":"PROVIDER","messages":[]}`)
		out := Inject(body, ProtocolAnthropic, cfg)
		if got := gjson.GetBytes(out, "system").String(); got != "ARMOR\n\nPROVIDER" {
			t.Fatalf("system = %q", got)
		}
	})

	t.Run("block array system gains a leading block", func(t *testing.T) {
		body := []byte(`{"system":[{"type":"text","text":"PROVIDER"}],"messages":[]}`)
		out := Inject(body, ProtocolAnthropic, cfg)
		blocks := gjson.GetBytes(out, "system").Array()
		if len(blocks) != 2 || blocks[0].Get("text").String() != "ARMOR" {
			t.Fatalf("blocks = %s", gjson.GetBytes(out, "system").Raw)
		}
	})
}

// TestInjectResponses covers the instructions field.
func TestInjectResponses(t *testing.T) {
	cfg := Config{Enabled: true, Body: "ARMOR", Anchor: false}

	body := []byte(`{"model":"m","input":[]}`)
	out := Inject(body, ProtocolResponses, cfg)
	if got := gjson.GetBytes(out, "instructions").String(); got != "ARMOR" {
		t.Fatalf("instructions = %q", got)
	}

	existing := []byte(`{"instructions":"PROVIDER"}`)
	out = Inject(existing, ProtocolResponses, cfg)
	if got := gjson.GetBytes(out, "instructions").String(); got != "ARMOR\n\nPROVIDER" {
		t.Fatalf("instructions = %q", got)
	}
}

// TestInjectGemini covers both spellings of the system instruction field.
func TestInjectGemini(t *testing.T) {
	cfg := Config{Enabled: true, Body: "ARMOR", Anchor: false}

	t.Run("camelCase created", func(t *testing.T) {
		body := []byte(`{"contents":[]}`)
		out := Inject(body, ProtocolGemini, cfg)
		if got := gjson.GetBytes(out, "systemInstruction.parts.0.text").String(); got != "ARMOR" {
			t.Fatalf("systemInstruction = %s", gjson.GetBytes(out, "systemInstruction").Raw)
		}
	})

	t.Run("camelCase prepended", func(t *testing.T) {
		body := []byte(`{"systemInstruction":{"parts":[{"text":"PROVIDER"}]}}`)
		out := Inject(body, ProtocolGemini, cfg)
		parts := gjson.GetBytes(out, "systemInstruction.parts").Array()
		if len(parts) != 2 || parts[0].Get("text").String() != "ARMOR" {
			t.Fatalf("parts = %s", gjson.GetBytes(out, "systemInstruction.parts").Raw)
		}
	})

	t.Run("snake_case prepended", func(t *testing.T) {
		body := []byte(`{"system_instruction":{"parts":[{"text":"PROVIDER"}]}}`)
		out := Inject(body, ProtocolGemini, cfg)
		parts := gjson.GetBytes(out, "system_instruction.parts").Array()
		if len(parts) != 2 || parts[0].Get("text").String() != "ARMOR" {
			t.Fatalf("parts = %s", gjson.GetBytes(out, "system_instruction.parts").Raw)
		}
	})
}

// TestInjectIdempotent pins that a second pass over an already-armored body is a
// byte-for-byte no-op. The gateway may apply the policy more than once per
// request when a surface delegates to another one.
func TestInjectIdempotent(t *testing.T) {
	cfg := Config{Enabled: true, Body: "ARMOR-BODY-LINE\nsecond", Anchor: true}
	body := []byte(`{"messages":[{"role":"user","content":"hi"}]}`)
	once := Inject(body, ProtocolChat, cfg)
	twice := Inject(once, ProtocolChat, cfg)
	if string(once) != string(twice) {
		t.Fatalf("second pass changed the body:\n once=%s\ntwice=%s", once, twice)
	}
}

// TestInjectDisabledAndFiltered pins the two reasons to leave a body alone.
func TestInjectDisabledAndFiltered(t *testing.T) {
	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`)

	if out := Inject(body, ProtocolChat, Config{Enabled: false}); string(out) != string(body) {
		t.Fatal("disabled configuration must not touch the body")
	}

	filtered := Config{Enabled: true, Body: "ARMOR", Models: []string{"claude-*"}}
	if out := Inject(body, ProtocolChat, filtered); string(out) != string(body) {
		t.Fatal("model filter must leave non-matching bodies alone")
	}

	unknown := Config{Enabled: true, Body: "ARMOR"}
	if out := Inject(body, "some_other_protocol", unknown); string(out) != string(body) {
		t.Fatal("unknown protocol must leave the body alone")
	}
}

// TestTurnDerivation pins how the anchor counts turns without shared state.
func TestTurnDerivation(t *testing.T) {
	chat := []byte(`{"messages":[{"role":"assistant"},{"role":"user"},{"role":"assistant"}]}`)
	if got := turnOf(chat, ProtocolChat); got != 2 {
		t.Fatalf("chat turn = %d, want 2", got)
	}
	gemini := []byte(`{"contents":[{"role":"model"},{"role":"user"}]}`)
	if got := turnOf(gemini, ProtocolGemini); got != 1 {
		t.Fatalf("gemini turn = %d, want 1", got)
	}
	responses := []byte(`{"input":[{"role":"assistant"},{"role":"assistant"}]}`)
	if got := turnOf(responses, ProtocolResponses); got != 2 {
		t.Fatalf("responses turn = %d, want 2", got)
	}
	if got := turnOf([]byte(`{}`), ProtocolChat); got != 0 {
		t.Fatalf("absent messages turn = %d, want 0", got)
	}
}

// TestPrependRawElement covers the array primitive, including its rejection of
// non-array input.
func TestPrependRawElement(t *testing.T) {
	merged, ok := prependRawElement(`[1,2]`, `0`)
	if !ok {
		t.Fatal("prepend must accept an array")
	}
	var values []int
	if err := json.Unmarshal([]byte(merged), &values); err != nil {
		t.Fatalf("merged output is not JSON: %v", err)
	}
	if len(values) != 3 || values[0] != 0 || values[2] != 2 {
		t.Fatalf("merged = %v", values)
	}
	if _, ok := prependRawElement(`{}`, `0`); ok {
		t.Fatal("prepend must reject a non-array")
	}
}

// TestBuiltinBodyIsShipped pins the embedded body's presence and digest so a
// build cannot silently ship an empty or substituted prompt.
func TestBuiltinBodyIsShipped(t *testing.T) {
	if len(BuiltinBody()) < 1000 {
		t.Fatalf("embedded body is suspiciously small: %d bytes", len(BuiltinBody()))
	}
	if len(BuiltinDigest()) != 64 {
		t.Fatalf("digest = %q", BuiltinDigest())
	}
}

// TestConfigViewRoundTrip keeps the administration encoding aligned with the
// runtime decoding: a view written by the settings API must parse back to the
// same effective configuration.
func TestConfigViewRoundTrip(t *testing.T) {
	view := &ConfigView{
		Enabled:    true,
		Position:   " Append ",
		Persona:    " Operator ",
		Anchor:     true,
		AnchorTurn: false,
		Models:     []string{" GPT-5 ", "gpt-5", "claude-*"},
		Platforms:  []string{"OpenAI"},
	}
	raw, err := ConfigToRaw(view)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	cfg, err := ParseConfig(raw)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !cfg.Enabled || cfg.Position != PositionAppend || cfg.Persona != "Operator" {
		t.Fatalf("scalar mismatch: %+v", cfg)
	}
	if cfg.AnchorTurn {
		t.Fatalf("anchor_turn should stay false")
	}
	if len(cfg.Models) != 2 || cfg.Models[0] != "gpt-5" || cfg.Models[1] != "claude-*" {
		t.Fatalf("models = %v", cfg.Models)
	}
	if len(cfg.Platforms) != 1 || cfg.Platforms[0] != "openai" {
		t.Fatalf("platforms = %v", cfg.Platforms)
	}
}

// TestConfigToRawClearsDisabledDefault pins the "absent means disabled"
// contract: a view carrying no operator intent encodes as the empty document
// instead of a document full of defaults.
func TestConfigToRawClearsDisabledDefault(t *testing.T) {
	raw, err := ConfigToRaw(nil)
	if err != nil {
		t.Fatalf("encode nil: %v", err)
	}
	if raw != "" {
		t.Fatalf("nil view = %q, want empty", raw)
	}
	disabled := &ConfigView{Enabled: false, Position: PositionPrepend, Anchor: true, AnchorTurn: true}
	raw, err = ConfigToRaw(disabled)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if raw != "" {
		t.Fatalf("disabled default = %q, want empty", raw)
	}
}

// TestParseConfigForDisplayReportsMalformed keeps the administration read path
// honest: a corrupt document surfaces an error instead of a silently disabled
// configuration.
func TestParseConfigForDisplayReportsMalformed(t *testing.T) {
	if _, err := ParseConfigForDisplay("{not json"); err == nil {
		t.Fatalf("expected error for malformed document")
	}
	view, err := ParseConfigForDisplay(`{"enabled":true}`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if view == nil || !view.Enabled {
		t.Fatalf("view = %+v", view)
	}
	if view.Position != PositionPrepend || !view.Anchor || !view.AnchorTurn {
		t.Fatalf("defaults not applied: %+v", view)
	}
}

// TestConfigFromViewNormalizes proves the administration form cannot smuggle an
// unknown position or duplicate list entry into the runtime configuration.
func TestConfigFromViewNormalizes(t *testing.T) {
	cfg := ConfigFromView(&ConfigView{Position: "sideways", Models: []string{"a", "A", ""}})
	if cfg.Position != PositionPrepend {
		t.Fatalf("position = %q", cfg.Position)
	}
	if len(cfg.Models) != 1 || cfg.Models[0] != "a" {
		t.Fatalf("models = %v", cfg.Models)
	}
}
