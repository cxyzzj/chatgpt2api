package service

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/basketikun/chatgpt2api/internal/upstream"
)

func invalidConversationBody(err error) bool {
	var rejection *upstream.UpstreamHTTPError
	if !errors.As(err, &rejection) || rejection.StatusCode != http.StatusUnprocessableEntity || rejection.Context != "/backend-api/f/conversation" {
		return false
	}
	var body struct{ Detail string }
	return json.Unmarshal([]byte(rejection.Body), &body) == nil && body.Detail == "Invalid conversation body"
}

// Some web backends only accept a single user turn. Never flatten server
// policy, upload data, or unknown message types. Keep role boundaries in JSON.
func singleTextTurn(messages []map[string]any) ([]map[string]any, bool) {
	if len(messages) < 2 {
		return nil, false
	}
	type turn struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	transcript := make([]turn, 0, len(messages))
	for _, message := range messages {
		role, _ := message["role"].(string)
		switch role {
		case "user", "assistant", "system", "developer", "tool":
		default:
			return nil, false
		}
		if parts, ok := message["content"].([]any); ok {
			for _, raw := range parts {
				part, _ := raw.(map[string]any)
				switch part["type"] {
				case "text", "input_text", "output_text":
				default:
					return nil, false
				}
			}
		}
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
	data, err := json.Marshal(transcript)
	if err != nil {
		return nil, false
	}
	prompt := "Continue the following JSON conversation as the assistant. Respond to the final turn.\n" + string(data)
	return []map[string]any{{"role": "user", "content": prompt}}, true
}
