package upstream

import (
	"github.com/basketikun/chatgpt2api/internal/protocol"
	"testing"
)

func TestResponsesConversationRolesAndParts(t *testing.T) {
	input := []any{
		map[string]any{"role": "developer", "content": "instructions"},
		map[string]any{"type": "reasoning", "summary": []any{}},
		map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": "previous"}}},
		map[string]any{"type": "function_call", "name": "test", "arguments": "{}", "call_id": "1"},
		map[string]any{"type": "function_call_output", "call_id": "1", "output": "ok"},
		map[string]any{"role": "user", "content": []any{map[string]any{"type": "input_text", "text": "你好"}}},
	}
	api := &OpenAIBackendAPI{}
	messages := protocol.MessagesFromInput(input, nil)
	roles := []string{"system", "assistant", "assistant", "user", "user"}
	if len(messages) != len(roles) {
		t.Fatal(messages)
	}
	for i, m := range messages {
		converted, err := api.convertMessage(t.Context(), m)
		if err != nil {
			t.Fatal(err)
		}
		if converted["author"].(map[string]any)["role"] != roles[i] {
			t.Fatal(converted)
		}
		parts := converted["content"].(map[string]any)["parts"].([]any)
		if len(parts) != 1 || parts[0] == "" || i == 1 && parts[0] != "previous" {
			t.Fatal(parts)
		}
	}
}
