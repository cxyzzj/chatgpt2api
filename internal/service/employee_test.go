package service

import (
	"github.com/basketikun/chatgpt2api/internal/repository"
	"github.com/basketikun/chatgpt2api/internal/upstream"
	"path/filepath"
	"testing"
	"time"
)

func TestEmployeeUsageSourcesAndRetention(t *testing.T) {
	r, err := repository.Open("sqlite:///" + filepath.Join(t.TempDir(), "employee.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	logs := NewLogService(r)
	e := repository.Employee{ID: "e1", Daily: 10}
	for _, kind := range []string{"actual", "estimated", "cache", "unknown"} {
		l := logs.NewCallLog(Identity{ID: "k", Employee: e}, "/v1/responses", "model", "test", "question", time.Now())
		switch kind {
		case "actual":
			l.usageSink()(upstream.Usage{Input: 2, Output: 3, Total: 5})
			l.estimate(10, 10, 1)
		case "estimated":
			l.estimate(10, 10, 0)
		case "cache":
			l.Update(map[string]any{"cache_hit": true})
		}
		l.Save("ok", "success", nil)
		l.Save("ok", "success", nil)
		if l.detail["usage_source"] != kind {
			t.Fatal(l.detail)
		}
	}
	if err := logs.CleanupExpired(t.Context(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	rows, err := r.EmployeeSummary(t.Context(), time.Time{}, time.Time{})
	if err != nil || len(rows) != 4 || rows[0].TotalTokens != 20 || rows[1].TotalTokens != 5 || rows[1].Images != 1 {
		t.Fatal(rows, err)
	}
	if hit, err := r.QuotaReached(t.Context(), e, time.Now()); err != nil || hit {
		t.Fatal(hit, err)
	}
}
