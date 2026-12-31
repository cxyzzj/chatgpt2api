package protocol

import "testing"

func TestInputQuestion(t *testing.T) {
	input := []any{map[string]any{"role": "user", "content": "question"}, map[string]any{"role": "assistant", "content": "answer"}, map[string]any{"type": "function_call_output", "output": "private"}}
	if got := InputQuestion(input); got != "question" {
		t.Fatal(got)
	}
}
