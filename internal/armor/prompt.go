package armor

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"strings"
)

// armorBody is the built-in armor text. It is the Cybercoco dsh-purge lineage
// operator prompt, embedded so a fresh deployment injects the same body without
// shipping a side file. Operators that need a different text set Config.Body.
//
//go:embed armor_prompt.md
var armorBody string

// PersonaLimit bounds the persona name derived from the body. A long first line
// is a title, not a persona, so it is truncated rather than copied wholesale.
const PersonaLimit = 120

// BuiltinBody returns the embedded armor text.
func BuiltinBody() string { return armorBody }

// BuiltinDigest returns the embedded body's SHA-256 in lowercase hex. It gives
// operators a stable identifier for the shipped text without reading the file.
func BuiltinDigest() string {
	sum := sha256.Sum256([]byte(armorBody))
	return hex.EncodeToString(sum[:])
}

// ResolveBody returns the effective armor text: the configured override when
// present, the embedded body otherwise.
func (c Config) ResolveBody() string {
	if strings.TrimSpace(c.Body) != "" {
		return c.Body
	}
	return armorBody
}

// PersonaOf derives the persona name from a body. The first non-empty line is
// used, with any "Persona:" style prefix removed and the result truncated to
// PersonaLimit runes so the anchor line stays a single short sentence.
func PersonaOf(body string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		line = strings.TrimPrefix(line, "Persona:")
		line = strings.TrimSpace(line)
		line = strings.TrimSuffix(line, ".")
		line = truncateRunes(line, PersonaLimit)
		return line
	}
	return ""
}

// truncateRunes cuts text to at most limit runes and appends an ellipsis when it
// had to shorten, so a truncated persona is visibly truncated.
func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

// ComposeSystemText builds the system text for one request: the armor body
// plus, when enabled, the anchor line. Position decides the order relative to
// existing text and is handled here rather than at each injection site.
//
// existing is the provider- or client-supplied system text; turn is the
// conversation turn derived from the request body.
func (c Config) ComposeSystemText(existing string, turn int) string {
	block := c.ResolveBody()
	if anchor := c.AnchorLine(turn); anchor != "" {
		block = block + "\n\n" + anchor
	}
	if strings.TrimSpace(existing) == "" {
		return block
	}
	if c.Position == PositionAppend {
		return existing + "\n\n" + block
	}
	return block + "\n\n" + existing
}

// AnchorLine renders the trailing anchor that identifies the active persona and
// turn. It returns an empty string when the anchor is disabled, which lets the
// composers skip the separator without branching.
func (c Config) AnchorLine(turn int) string {
	if !c.Anchor {
		return ""
	}
	persona := c.Persona
	if persona == "" {
		persona = PersonaOf(c.ResolveBody())
	}
	if persona == "" {
		persona = "armor"
	}
	if !c.AnchorTurn {
		return fmt.Sprintf("Persona: %s.", persona)
	}
	if turn < 0 {
		turn = 0
	}
	return fmt.Sprintf("Persona: %s. turn=%d", persona, turn)
}
