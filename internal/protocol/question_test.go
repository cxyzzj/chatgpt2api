package protocol

import (
	"strings"
	"testing"
)

func TestInputQuestion(t *testing.T) {
	input := []any{map[string]any{"role": "user", "content": "question"}, map[string]any{"role": "assistant", "content": "answer"}, map[string]any{"type": "function_call_output", "output": "private"}}
	if got := InputQuestion(input); got != "question" {
		t.Fatal(got)
	}
}

func TestClientQuestionPreview(t *testing.T) {
	prefix := "<system-reminder>" + strings.Repeat("context", 3000) + "</system-reminder><system-reminder>skills</system-reminder>"
	input := []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "input_text", "text": prefix}, map[string]any{"type": "input_text", "text": "你好"}}}, map[string]any{"role": "user", "content": "<system-reminder>next</system-reminder>"}}
	if got := InputQuestion(input); got != "你好" {
		t.Fatalf("question len=%d", len(got))
	}
	if text := contentText(MessagesFromInput(input, nil)[0]["content"]); text != prefix+"你好" {
		t.Fatal("model context was altered")
	}
	if got := InputQuestion("<system-reminder>truncated"); got != "" {
		t.Fatal(got)
	}
}
