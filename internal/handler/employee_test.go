package handler

import (
	"encoding/json"
	"github.com/basketikun/chatgpt2api/internal/repository"
	"github.com/basketikun/chatgpt2api/internal/service"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEmployeeLifecycle(t *testing.T) {
	engine, repo, auth := setupAuthTestRouter(t)
	h := EmployeeHandler{Repo: repo}
	h.RegisterRoutes(engine.Group("/api", Identity(auth), Admin))
	engine.POST("/v1/responses", Identity(auth), h.CheckQuota, func(c *gin.Context) { c.Status(204) })
	admin := func(method, path string, body any, out any) {
		rec := doAuthJSON(t, engine, method, path, body)
		if rec.Code != 200 {
			t.Fatal(rec.Code, rec.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var e repository.Employee
	admin("POST", "/api/employees", gin.H{"number": "001", "name": "测试", "daily": 10}, &e)
	if !e.Enabled || e.ID == "" {
		t.Fatal(e)
	}
	var keys []APIKeyResponse
	for range 2 {
		var result struct {
			Item  APIKeyResponse
			Items []APIKeyResponse
		}
		admin("POST", "/api/auth/users", gin.H{"employee_id": e.ID, "plan": []string{"free"}, "route": []string{"web"}}, &result)
		if result.Item.Key == "" || result.Items[0].Key != "" {
			t.Fatal("key exposure")
		}
		keys = append(keys, result.Item)
	}
	check := func(key, method, path string, want int) {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s got %d want %d", path, rec.Code, want)
		}
	}
	check(keys[0].Key, "GET", "/api/employees", 403)
	stored, err := repo.APIKeyByID(t.Context(), keys[0].ID)
	if err != nil || stored.Key == keys[0].Key {
		t.Fatal("key storage")
	}
	check(stored.Key, "POST", "/v1/responses", 401)
	for i, k := range keys {
		check(k.Key, "POST", "/v1/responses", 204)
		u := repository.EmployeeUsage{ID: k.ID, EmployeeID: e.ID, KeyID: k.ID, Model: "model", Source: "actual", Time: time.Now().UTC(), TotalTokens: 5}
		if err := repo.RecordUsage(t.Context(), u); err != nil {
			t.Fatal(i, err)
		}
	}
	check(keys[1].Key, "POST", "/v1/responses", 429)
	admin("POST", "/api/employees/"+e.ID, gin.H{"daily": 0, "monthly": 10}, nil)
	check(keys[1].Key, "POST", "/v1/responses", 429)
	admin("POST", "/api/employees/"+e.ID, gin.H{"enabled": false}, nil)
	check(keys[1].Key, "POST", "/v1/responses", 401)
	admin("DELETE", "/api/auth/users/"+keys[0].ID, nil, nil)
	var report struct{ Usage []repository.EmployeeSummary }
	admin("GET", "/api/employees", nil, &report)
	if len(report.Usage) != 1 || report.Usage[0].TotalTokens != 10 || report.Usage[0].Calls != 2 {
		t.Fatal(report)
	}
	id := service.Identity{ID: keys[1].ID, Employee: e}
	l := service.NewLogService(repo).NewCallLog(id, "/v1/responses", "model", "测试", "我的问题", time.Now())
	l.Save("完成", "success", nil)
	res := doAuthJSON(t, engine, "GET", "/api/employees/"+e.ID+"/logs", nil)
	if !strings.Contains(res.Body.String(), "我的问题") {
		t.Fatal(res.Body.String())
	}
	res = doAuthJSON(t, engine, "GET", "/api/employees/other/logs", nil)
	if strings.Contains(res.Body.String(), "我的问题") {
		t.Fatal("leaked prompt")
	}
}
