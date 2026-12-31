package service

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/basketikun/chatgpt2api/internal/protocol"
	"github.com/basketikun/chatgpt2api/internal/upstream"
)

// Log only shape and lengths. Client context can contain secrets, code and previous answers.
func conversationShape(messages []map[string]any) map[string]any {
	roles := map[string]int{}
	chars, longest := 0, 0
	for _, msg := range messages {
		role, _ := msg["role"].(string)
		switch role {
		case "user", "assistant", "developer", "system", "tool":
		default:
			role = "other"
		}
		roles[role]++
		size := utf8.RuneCountInString(messageText(msg["content"]))
		chars += size
		longest = max(longest, size)
	}
	return map[string]any{"message_count": len(messages), "roles": roles, "text_chars": chars, "longest_chars": longest}
}

func conversationTooLong(err error) bool {
	var rejection *upstream.UpstreamHTTPError
	if !errors.As(err, &rejection) || rejection.StatusCode != http.StatusRequestEntityTooLarge || rejection.Context != "/backend-api/f/conversation" {
		return false
	}
	var body struct{ Detail struct{ Code string } }
	return json.Unmarshal([]byte(rejection.Body), &body) == nil && body.Detail.Code == "message_length_exceeds_limit"
}

// Always regenerate from the original messages, even when a 422 already caused a merge.
func compactTextInput(input protocol.TextInput, merged bool) ([]map[string]any, bool) {
	messages, ok := input.CompactTools()
	if !ok {
		return nil, false
	}
	if merged {
		return singleTextTurn(messages)
	}
	return messages, true
}

func invalidConversationBody(err error) bool {
	var rejection *upstream.UpstreamHTTPError
	if !errors.As(err, &rejection) || rejection.StatusCode != http.StatusUnprocessableEntity || rejection.Context != "/backend-api/f/conversation" {
		return false
	}
	var body struct{ Detail string }
	return json.Unmarshal([]byte(rejection.Body), &body) == nil && body.Detail == "Invalid conversation body"
}

func onlyTextMessages(messages []map[string]any) bool {
	for _, message := range messages {
		switch message["role"] {
		case "user", "assistant", "system", "developer", "tool":
		default:
			return false
		}
		switch parts := message["content"].(type) {
		case string:
		case []any:
			for _, raw := range parts {
				part, _ := raw.(map[string]any)
				switch part["type"] {
				case "text", "input_text", "output_text":
				default:
					return false
				}
			}
		default:
			return false
		}
	}
	return len(messages) > 0
}

// Some web backends only accept a single user turn. Never flatten server
// policy, upload data, or unknown message types. Keep role boundaries in JSON.
func singleTextTurn(messages []map[string]any) ([]map[string]any, bool) {
	if len(messages) < 2 || !onlyTextMessages(messages) {
		return nil, false
	}
	type turn struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	transcript := make([]turn, 0, len(messages))
	for _, message := range messages {
		role, _ := message["role"].(string)
		content := messageText(message["content"])
		if strings.TrimSpace(content) == "" {
			return nil, false
		}
		transcript = append(transcript, turn{role, content})
	}
	last := transcript[len(transcript)-1]
	if last.Role != "user" && last.Role != "tool" {
		return nil, false
	}
	var prompt strings.Builder
	prompt.WriteString("Continue the following JSON conversation as the assistant. Respond to the final turn.\n")
	encoder := json.NewEncoder(&prompt)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(transcript); err != nil {
		return nil, false
	}
	return []map[string]any{{"role": "user", "content": strings.TrimSuffix(prompt.String(), "\n")}}, true
}
