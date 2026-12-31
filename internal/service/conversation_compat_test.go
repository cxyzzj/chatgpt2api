package service

import (
	"reflect"
	"testing"

	"github.com/basketikun/chatgpt2api/internal/upstream"
)

func TestConversationShapeIsContentFree(t *testing.T) {
	got := conversationShape([]map[string]any{
		{"role": "system", "content": "secret"},
		{"role": "user", "content": []any{map[string]any{"type": "input_text", "text": "你好"}, map[string]any{"type": "image", "data": []byte("private")}}},
		{"role": "untrusted input", "content": "test"},
	})
	want := map[string]any{"message_count": 3, "roles": map[string]int{"system": 1, "user": 1, "other": 1}, "text_chars": 12, "longest_chars": 6}
	if !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
}

func TestConversationRetryScope(t *testing.T) {
	rejection := &upstream.UpstreamHTTPError{StatusCode: 422, Context: "/backend-api/f/conversation", Body: `{"detail":"Invalid conversation body"}`}
	if !invalidConversationBody(rejection) {
		t.Fatal("missing rejection")
	}
	rejection.StatusCode = 429
	if invalidConversationBody(rejection) {
		t.Fatal("retry on rate limit")
	}
	rejection.StatusCode = 422
	rejection.Context += "/prepare"
	if invalidConversationBody(rejection) {
		t.Fatal("retry on prepare")
	}
	_, ok := singleTextTurn([]map[string]any{{"role": "system", "content": "rules"}, {"role": "user", "content": []any{map[string]any{"type": "image", "data": []byte{1}}}}})
	if ok {
		t.Fatal("image lost in retry")
	}
}
