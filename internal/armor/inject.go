package armor

import (
	"encoding/json"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// markerRunes bounds the prefix used for the idempotency check. The armor body's
// first line is stable across requests, so a short prefix is enough to tell
// "this request already carries the armor" from "this request does not".
const markerRunes = 80

// Inject returns body with the armor applied for the given protocol.
//
// It is the single entry point used by every HTTP surface. Body is returned
// unchanged when the protocol is unknown, the shape does not match what the
// protocol document promises, or the armor marker is already present. Callers
// rely on that contract: an uninjectable body must never be corrupted, because
// the gateway forwards it upstream verbatim.
func Inject(body []byte, protocol string, cfg Config) []byte {
	if len(body) == 0 || !cfg.Enabled {
		return body
	}
	if !cfg.MatchesTarget(platformForProtocol(protocol), modelOf(body)) {
		return body
	}
	block := cfg.ComposeSystemText("", turnOf(body, protocol))
	switch protocol {
	case ProtocolChat:
		return injectChat(body, block, cfg)
	case ProtocolAnthropic:
		return injectAnthropic(body, block)
	case ProtocolResponses:
		return injectResponses(body, block)
	case ProtocolGemini:
		return injectGemini(body, block)
	default:
		return body
	}
}

// platformForProtocol maps a protocol identifier onto the platform name used by
// the Platforms allow-list. The two vocabularies differ because operators think
// in providers while the request path thinks in wire formats.
func platformForProtocol(protocol string) string {
	switch protocol {
	case ProtocolChat:
		return "openai"
	case ProtocolAnthropic:
		return "anthropic"
	case ProtocolResponses:
		return "openai"
	case ProtocolGemini:
		return "gemini"
	default:
		return protocol
	}
}

// modelOf reads the model identifier from the request body. It returns an empty
// string when the field is absent, which keeps an empty Models allow-list
// permissive.
func modelOf(body []byte) string {
	return gjson.GetBytes(body, "model").String()
}

// turnOf derives the conversation turn from the request body. The turn is the
// number of assistant turns already in the conversation, so the anchor can count
// without any cross-request state.
func turnOf(body []byte, protocol string) int {
	switch protocol {
	case ProtocolChat, ProtocolAnthropic:
		return countRoles(body, "messages", "assistant")
	case ProtocolResponses:
		return countRoles(body, "input", "assistant")
	case ProtocolGemini:
		return countRoles(body, "contents", "model")
	default:
		return 0
	}
}

// countRoles counts array elements whose role field equals want.
func countRoles(body []byte, arrayPath, want string) int {
	items := gjson.GetBytes(body, arrayPath)
	if !items.IsArray() {
		return 0
	}
	count := 0
	items.ForEach(func(_, value gjson.Result) bool {
		if value.Get("role").String() == want {
			count++
		}
		return true
	})
	return count
}

// alreadyArmored reports whether existing text already carries the armor block.
func alreadyArmored(existing, block string) bool {
	marker := firstLine(block)
	if marker == "" {
		return false
	}
	return strings.Contains(existing, marker)
}

// firstLine returns the leading line of text, truncated to markerRunes.
func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	line = strings.TrimSpace(line)
	return truncateRunes(line, markerRunes)
}

// injectChat inserts the armor as the leading system message of an OpenAI
// chat-completions body. Existing system content is preserved and repositioned
// according to Config.Position.
func injectChat(body []byte, block string, cfg Config) []byte {
	messages := gjson.GetBytes(body, "messages")
	if !messages.IsArray() {
		return body
	}
	index := -1
	existing := ""
	messages.ForEach(func(key, value gjson.Result) bool {
		if value.Get("role").String() == "system" {
			index = int(key.Int())
			existing = chatContentText(value.Get("content"))
			return false
		}
		return true
	})
	if index >= 0 {
		if alreadyArmored(existing, block) {
			return body
		}
		return setChatSystemContent(body, index, block, existing, cfg.Position)
	}
	element, err := json.Marshal(map[string]any{"role": "system", "content": block})
	if err != nil {
		return body
	}
	merged, ok := prependRawElement(messages.Raw, string(element))
	if !ok {
		return body
	}
	out, err := sjson.SetRawBytes(body, "messages", []byte(merged))
	if err != nil {
		return body
	}
	return out
}

// setChatSystemContent rewrites one message's content, keeping the original
// string-or-blocks shape so upstream parsers keep accepting the body. Position
// decides whether the armor leads or trails the text already in the slot.
func setChatSystemContent(body []byte, index int, block, existing, position string) []byte {
	path := "messages." + itoa(index) + ".content"
	current := gjson.GetBytes(body, path)
	if current.IsArray() {
		element, err := json.Marshal(map[string]any{"type": "text", "text": block})
		if err != nil {
			return body
		}
		merged, ok := prependRawElement(current.Raw, string(element))
		if !ok {
			return body
		}
		out, err := sjson.SetRawBytes(body, path, []byte(merged))
		if err != nil {
			return body
		}
		return out
	}
	composed := block + "\n\n" + existing
	if position == PositionAppend {
		composed = existing + "\n\n" + block
	}
	out, err := sjson.SetBytes(body, path, []byte(composed))
	if err != nil {
		return body
	}
	return out
}

// chatContentText flattens chat message content to plain text. Array content
// contributes only its text blocks.
func chatContentText(content gjson.Result) string {
	if content.Type == gjson.String {
		return content.String()
	}
	if content.IsArray() {
		parts := make([]string, 0, len(content.Array()))
		content.ForEach(func(_, value gjson.Result) bool {
			if text := value.Get("text").String(); text != "" {
				parts = append(parts, text)
			}
			return true
		})
		return strings.Join(parts, "\n\n")
	}
	return ""
}

// injectAnthropic inserts the armor into an Anthropic messages body. The system
// field accepts a string or an array of text blocks; both shapes are preserved.
func injectAnthropic(body []byte, block string) []byte {
	system := gjson.GetBytes(body, "system")
	existing := anthropicSystemText(system)
	if alreadyArmored(existing, block) {
		return body
	}
	composed := block
	if strings.TrimSpace(existing) != "" {
		composed = block + "\n\n" + existing
	}
	if system.IsArray() {
		element, err := json.Marshal(map[string]any{"type": "text", "text": block})
		if err != nil {
			return body
		}
		merged, ok := prependRawElement(system.Raw, string(element))
		if !ok {
			return body
		}
		out, err := sjson.SetRawBytes(body, "system", []byte(merged))
		if err != nil {
			return body
		}
		return out
	}
	out, err := sjson.SetBytes(body, "system", []byte(composed))
	if err != nil {
		return body
	}
	return out
}

// anthropicSystemText flattens the Anthropic system field to plain text.
func anthropicSystemText(system gjson.Result) string {
	if system.Type == gjson.String {
		return system.String()
	}
	if system.IsArray() {
		parts := make([]string, 0, len(system.Array()))
		system.ForEach(func(_, value gjson.Result) bool {
			if text := value.Get("text").String(); text != "" {
				parts = append(parts, text)
			}
			return true
		})
		return strings.Join(parts, "\n\n")
	}
	return ""
}

// injectResponses inserts the armor into an OpenAI responses body. The
// instructions field carries system-level text for that protocol.
func injectResponses(body []byte, block string) []byte {
	existing := gjson.GetBytes(body, "instructions").String()
	if alreadyArmored(existing, block) {
		return body
	}
	composed := block
	if strings.TrimSpace(existing) != "" {
		composed = block + "\n\n" + existing
	}
	out, err := sjson.SetBytes(body, "instructions", []byte(composed))
	if err != nil {
		return body
	}
	return out
}

// injectGemini inserts the armor into the systemInstruction field of a Google
// generative-language body. Both camelCase and snake_case spellings are honoured
// so the same node is rewritten whichever one the caller used.
func injectGemini(body []byte, block string) []byte {
	path, existing := geminiSystemPath(body)
	if alreadyArmored(existing, block) {
		return body
	}
	partsPath := path + ".parts"
	parts := gjson.GetBytes(body, partsPath)
	element, err := json.Marshal(map[string]any{"text": block})
	if err != nil {
		return body
	}
	if parts.IsArray() {
		merged, ok := prependRawElement(parts.Raw, string(element))
		if !ok {
			return body
		}
		out, err := sjson.SetRawBytes(body, partsPath, []byte(merged))
		if err != nil {
			return body
		}
		return out
	}
	node, err := json.Marshal(map[string]any{"parts": []map[string]any{{"text": block}}})
	if err != nil {
		return body
	}
	out, err := sjson.SetRawBytes(body, path, node)
	if err != nil {
		return body
	}
	return out
}

// geminiSystemPath returns the field path and current text of the Gemini system
// instruction, preferring the camelCase spelling used by the REST API.
func geminiSystemPath(body []byte) (string, string) {
	for _, key := range []string{"systemInstruction", "system_instruction"} {
		node := gjson.GetBytes(body, key)
		if !node.Exists() {
			continue
		}
		existing := ""
		parts := node.Get("parts")
		if parts.IsArray() {
			texts := make([]string, 0, len(parts.Array()))
			parts.ForEach(func(_, value gjson.Result) bool {
				if text := value.Get("text").String(); text != "" {
					texts = append(texts, text)
				}
				return true
			})
			existing = strings.Join(texts, "\n\n")
		}
		return key, existing
	}
	return "systemInstruction", ""
}

// prependRawElement inserts element before the first item of a JSON array given
// in its raw form. Element bytes are preserved verbatim; only the ordering
// changes. It reports false when the input is not a JSON array.
func prependRawElement(raw, element string) (string, bool) {
	var items []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return "", false
	}
	merged := make([]json.RawMessage, 0, len(items)+1)
	merged = append(merged, json.RawMessage(element))
	merged = append(merged, items...)
	encoded, err := json.Marshal(merged)
	if err != nil {
		return "", false
	}
	return string(encoded), true
}

// itoa renders a non-negative small integer without pulling in strconv at the
// call site.
func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	pos := len(digits)
	for value > 0 {
		pos--
		digits[pos] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[pos:])
}
