package service

import (
	"github.com/basketikun/chatgpt2api/internal/upstream"
	"testing"
)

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
