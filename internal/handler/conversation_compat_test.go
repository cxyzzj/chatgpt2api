package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/basketikun/chatgpt2api/internal/config"
	"github.com/basketikun/chatgpt2api/internal/repository"
	"github.com/basketikun/chatgpt2api/internal/service"
	"github.com/gin-gonic/gin"
)

// Model a backend that accepts studio-style turns but rejects multi-message bodies.
// This is a simulated validation rule, not an assertion about the live service.
func TestConversationCompatibility(t *testing.T) {
	var attempts atomic.Int32
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, "<html></html>")
		case "/backend-api/sentinel/chat-requirements/prepare", "/backend-api/f/conversation/prepare":
			fmt.Fprint(w, "{}")
		case "/backend-api/sentinel/chat-requirements/finalize":
			fmt.Fprint(w, `{"token":"test-only"}`)
		case "/backend-api/f/conversation":
			attempt := attempts.Add(1)
			var p struct {
				Messages []struct {
					Author  struct{ Role string }
					Content struct{ Parts []string }
				}
				Model  string
				Effort json.RawMessage `json:"thinking_effort"`
			}
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			roles := []string{}
			for _, m := range p.Messages {
				roles = append(roles, m.Author.Role)
			}
			t.Logf("model=%s roles=%v effort=%s", p.Model, roles, string(p.Effort))
			// In these cases only the effort field triggers a rejection.
			var allText strings.Builder
			for _, m := range p.Messages {
				allText.WriteString(strings.Join(m.Content.Parts, ""))
			}
			prompt := allText.String()
			lengthProbe := strings.Contains(prompt, "length-probe")
			if lengthProbe && (!strings.Contains(prompt, "after-merge") || len(p.Messages) == 1) {
				t.Logf("attempt=%d bytes=%d", attempt, len(prompt))
				// This threshold is for the mock only.
				if len(prompt) > 4096 || strings.Contains(prompt, "always-long") {
					w.WriteHeader(http.StatusRequestEntityTooLarge)
					fmt.Fprint(w, `{"detail":{"message":"你提交的消息过长，请修改后重新提交。","code":"message_length_exceeds_limit"}}`)
					return
				}
				for _, value := range []string{"test_tool", "instructions", "required", "path", "你好"} {
					if !strings.Contains(prompt, value) {
						t.Errorf("lost %q after compaction", value)
					}
				}
			}
			effortCase := strings.Contains(prompt, "effort-probe")
			if strings.Contains(prompt, "accept-high") && string(p.Effort) != `"high"` {
				t.Error("original request lost requested effort")
			}
			if effortCase {
				if p.Model != "auto" || attempt == 1 && string(p.Effort) != `"high"` || attempt > 1 && p.Effort != nil {
					t.Errorf("unexpected retry model or effort")
				}
				if strings.Contains(allText.String(), "with-tools") && (strings.Join(roles, ",") != "system,system,user" || !strings.Contains(allText.String(), "test_tool") || !strings.Contains(allText.String(), "instructions")) {
					t.Error("retry changed tools or instructions")
				}
			}
			reject := len(p.Messages) != 1 || p.Messages[0].Author.Role != "user" || len(p.Messages[0].Content.Parts) == 0 || strings.Contains(prompt, "reject")
			if lengthProbe && !strings.Contains(prompt, "after-merge") {
				reject = false
			}
			if effortCase {
				reject = p.Effort != nil || strings.Contains(prompt, "reject")
			}
			if reject {
				w.WriteHeader(422)
				fmt.Fprint(w, `{"detail":"Invalid conversation body"}`)
				return
			}
			if !strings.Contains(prompt, "你好") {
				t.Error("missing question")
			}
			if !effortCase && attempt == 2 && (!strings.Contains(prompt, "test_tool") || !strings.Contains(prompt, "instructions")) {
				t.Error("lost tool or instructions")
			}
			fmt.Fprint(w, "data: {\"conversation_id\":\"test\",\"message\":{\"author\":{\"role\":\"assistant\"},\"content\":{\"content_type\":\"text\",\"parts\":[\"收到\"]}}}\n\ndata: [DONE]\n\n")
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer backend.Close()
	env := setupAccountMemoryEnv(t, backend.URL, "")
	email := "test@example.com"
	_, _, err := env.repo.SaveAccounts(t.Context(), []repository.Account{{AccessToken: makeMemoryTestJWT(email, "test", "client", time.Now().Add(time.Hour*24)), Email: &email, Type: "plus", Status: "正常", CreatedAt: time.Now().UTC().Format(time.RFC3339)}})
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{DefaultModel: "auto", ImageModelName: "test-image"}
	logs := service.NewLogService(env.repo)
	ai := service.NewAIService(env.accountSvc, nil, nil, logs, service.NewProxyService(cfg), cfg)
	v1 := env.engine.Group("/v1", Identity(service.NewAuthService(env.repo, "admin-secret")))
	NewAIHandler(ai, logs, nil, nil, cfg).RegisterRoutes(v1)
	for _, tc := range []struct {
		name, path    string
		input         any
		tools, stream bool
		status        int
		calls         int32
	}{
		{"studio", "responses", "你好", false, true, 200, 1},
		{"cc-responses", "responses", "你好", true, true, 200, 2},
		{"cc-chat", "chat/completions", "你好", true, true, 200, 2},
		{"cc-nonstream", "responses", "你好", true, false, 200, 2},
		{"rejected", "responses", "reject", false, true, 422, 1},
		{"chat-rejected", "chat/completions", "reject", false, true, 422, 1},
		{"cc-retry-rejected", "chat/completions", "reject", true, true, 422, 2},
		{"auto-high", "chat/completions", "你好 effort-probe", false, true, 200, 2},
		{"auto-high-tools", "chat/completions", "你好 effort-probe with-tools", true, true, 200, 2},
		{"auto-high-default", "responses", "你好 effort-probe", false, false, 200, 2},
		{"auto-high-accepted", "chat/completions", "你好 accept-high", false, true, 200, 1},
		{"length-chat", "chat/completions", "你好 length-probe", true, true, 200, 2},
		{"length-after-merge", "responses", "你好 length-probe after-merge", true, true, 200, 3},
		{"length-no-tools", "chat/completions", "你好 length-probe always-long", false, true, 413, 1},
		{"length-still-long", "responses", "你好 length-probe always-long", true, false, 413, 2},
		{"auto-high-rejected", "chat/completions", "你好 effort-probe reject", true, true, 422, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attempts.Store(0)
			turns := []any{gin.H{"role": "user", "content": tc.input}}
			body := gin.H{"model": "auto", "stream": tc.stream}
			if tc.name == "auto-high-default" {
				cfg.ThinkingEffort = "high"
				defer func() { cfg.ThinkingEffort = "" }()
			} else if strings.HasPrefix(tc.name, "auto-high") {
				body["reasoning_effort"] = "high"
			}
			if tc.tools {
				body["tools"] = []any{gin.H{"type": "function", "name": "test_tool", "parameters": gin.H{"type": "object"}}}
				if strings.HasPrefix(tc.name, "length-") {
					tool := gin.H{"name": "test_tool", "description": strings.Repeat("长工具说明", 4096), "parameters": gin.H{"type": "object", "required": []string{"path"}, "properties": gin.H{"path": gin.H{"type": "string"}}}}
					if tc.path == "chat/completions" {
						tool = gin.H{"type": "function", "function": tool}
					} else {
						tool["type"] = "function"
					}
					body["tools"] = []any{tool}
				}
				if tc.path == "responses" {
					body["instructions"] = "instructions"
				} else {
					turns = append([]any{gin.H{"role": "system", "content": "instructions"}}, turns...)
				}
			}
			if tc.path == "responses" {
				body["input"] = turns
			} else {
				body["messages"] = turns
			}
			rec := doJSONRequest(env.engine, "POST", "/v1/"+tc.path, env.adminHeader, body)
			text := rec.Body.String()
			if tc.status == 413 && (!strings.Contains(text, "message_length_exceeds_limit") || strings.Contains(text, "[DONE]")) {
				t.Errorf("lost 413 details: %.240s", text)
			}
			if tc.name == "cc-retry-rejected" {
				records, _, err := env.repo.Logs(t.Context(), "", "", 1, 1)
				if err != nil || len(records) != 1 {
					t.Fatalf("read logs: %v", err)
				}
				events, err := json.Marshal(records[0].Detail["events"])
				if err != nil || !strings.Contains(string(events), "单轮文本仍被上游拒绝") || !strings.Contains(string(events), "longest_chars") || strings.Contains(string(events), "test_tool") {
					t.Fatalf("unexpected retry metadata: %s", events)
				}
			}
			t.Logf("HTTP %d calls=%d content=%v", rec.Code, attempts.Load(), strings.Contains(text, "收到"))
			if rec.Code != tc.status || attempts.Load() != tc.calls || tc.status == 200 && (!strings.Contains(text, "收到") || tc.stream && !strings.Contains(text, "[DONE]")) || tc.status == 422 && (!strings.Contains(text, "Invalid conversation body") || strings.Contains(text, "[DONE]")) {
				t.Errorf("unexpected response %.240s", text)
			}
		})
	}
}

func TestToolTextStream(t *testing.T) {
	var output strings.Builder
	stream := toolTextStream{send: func(s string) { output.WriteString(s) }}
	stream.push("你好")
	if output.String() != "你好" {
		t.Fatal("text was buffered")
	}
	stream.push("！<tool_")
	stream.push("calls><tool_call>test</tool_call></tool_calls>")
	stream.finish("你好！<tool_calls><tool_call>test</tool_call></tool_calls>", true)
	if output.String() != "你好！" {
		t.Fatal(output.String())
	}
	output.Reset()
	stream = toolTextStream{send: func(s string) { output.WriteString(s) }}
	stream.push("a < b")
	stream.finish("a < b", false)
	if output.String() != "a < b" {
		t.Fatal(output.String())
	}
}
