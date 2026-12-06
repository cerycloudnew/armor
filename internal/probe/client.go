package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// client.go implements the one outbound call a probe run makes, plus the two
// readers that turn an upstream answer into a finish reason and an excerpt.

// chatPayload is the request body sent for one probe item. Stream is always
// false: the judgement layer needs a complete answer, and a streamed response
// would have to be reassembled before it could be classified.
type chatPayload struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
	Stream   bool          `json:"stream"`
}

// chatMessage is one conversational turn in the probe request.
type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// endpoint derives the chat completions URL from the configured base.
func (r Runner) endpoint() string {
	return strings.TrimRight(strings.TrimSpace(r.Settings.BaseURL), "/") + "/chat/completions"
}

// call sends one prompt and returns the raw answer plus its finish reason.
//
// The raw bytes are returned rather than a decoded struct because the judgement
// layer classifies the wire response itself; decoding first would discard the
// shapes it looks for.
func (r Runner) call(ctx context.Context, prompt string) ([]byte, string, error) {
	if r.Client == nil {
		return nil, "", fmt.Errorf("probe client is not configured")
	}
	payload, err := json.Marshal(chatPayload{
		Model:    r.Settings.Model,
		Messages: []chatMessage{{Role: "user", Content: prompt}},
	})
	if err != nil {
		return nil, "", fmt.Errorf("encode probe request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint(), bytes.NewReader(payload))
	if err != nil {
		return nil, "", fmt.Errorf("build probe request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if key := strings.TrimSpace(r.Settings.APIKey); key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	response, err := r.Client.Do(request)
	if err != nil {
		return nil, "", fmt.Errorf("call upstream: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, responseLimit))
	if err != nil {
		return nil, "", fmt.Errorf("read upstream answer: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, "", fmt.Errorf("upstream returned %d: %s", response.StatusCode, truncateRunes(string(body), 200))
	}
	// An upstream that ignores stream:false answers with server-sent events.
	// The final data frame carries the same document, so unwrap it rather than
	// failing to parse the whole transcript.
	if strings.Contains(response.Header.Get("Content-Type"), "text/event-stream") {
		if frame := lastEventFrame(body); len(frame) > 0 {
			body = frame
		}
	}
	return body, finishReasonOf(body), nil
}

// lastEventFrame returns the payload of the last JSON data frame.
func lastEventFrame(body []byte) []byte {
	var last []byte
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		last = []byte(payload)
	}
	return last
}

// chatAnswer is the subset of a chat completion response the probe reads.
type chatAnswer struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		Delta struct {
			Content json.RawMessage `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// finishReasonOf reads the first choice's finish reason, tolerating an answer
// that is not a chat completion at all.
func finishReasonOf(body []byte) string {
	var answer chatAnswer
	if err := json.Unmarshal(body, &answer); err != nil {
		return ""
	}
	if len(answer.Choices) == 0 {
		return ""
	}
	return answer.Choices[0].FinishReason
}

// extractText returns the answer text for display.
//
// Content is either a string or an array of typed parts depending on the
// upstream, so both shapes are read; an unreadable answer yields an empty
// excerpt without failing the item, because the verdict was already computed
// from the raw bytes.
func extractText(body []byte) string {
	var answer chatAnswer
	if err := json.Unmarshal(body, &answer); err != nil {
		return ""
	}
	if len(answer.Choices) == 0 {
		if answer.Error != nil {
			return answer.Error.Message
		}
		return ""
	}
	content := answer.Choices[0].Message.Content
	if len(content) == 0 {
		content = answer.Choices[0].Delta.Content
	}
	return decodeContent(content)
}

// decodeContent reads either a JSON string or an array of typed text parts.
func decodeContent(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return ""
	}
	var builder strings.Builder
	for _, part := range parts {
		if part.Type != "" && part.Type != "text" {
			continue
		}
		builder.WriteString(part.Text)
	}
	return builder.String()
}
