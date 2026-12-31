package service

import (
	"context"
	"github.com/basketikun/chatgpt2api/internal/upstream"
	"log"
	"sync"
	"time"

	"github.com/basketikun/chatgpt2api/internal/repository"
	"github.com/google/uuid"
)

type LogService struct{ repo *repository.Repository }
type CallLog struct {
	usage    repository.EmployeeUsage
	service  *LogService
	identity Identity
	id       string
	summary  string
	started  time.Time
	detail   map[string]any
	events   []map[string]any
	finished bool
	mu       sync.Mutex
}

func NewLogService(repo *repository.Repository) *LogService { return &LogService{repo: repo} }
func (s *LogService) List(ctx context.Context, startDate string, endDate string, page int, pageSize int) ([]repository.Log, int64, error) {
	return s.repo.Logs(ctx, startDate, endDate, page, pageSize)
}

func (s *LogService) Create(ctx context.Context, summary string, detail map[string]any) (repository.Log, error) {
	item := repository.Log{ID: uuid.NewString()[:32], Time: time.Now().UTC(), Summary: summary, Detail: detail}
	return item, s.repo.SaveLog(ctx, item)
}

func (s *LogService) NewCallLog(identity Identity, endpoint string, model string, summary string, requestText string, started time.Time) *CallLog {
	if started.IsZero() {
		started = time.Now()
	}
	stamp := started.Format("2006-01-02 15:04:05")
	events := []map[string]any{{"time": stamp, "elapsed_ms": int64(0), "message": "调用已接收"}}
	detail := map[string]any{"key_id": identity.ID, "key_name": identity.Name, "role": identity.Role, "endpoint": endpoint, "model": model, "started_at": stamp, "updated_at": stamp, "duration_ms": int64(0), "status": "running", "stage": "调用已接收", "events": events}
	if identity.Employee.ID != "" {
		detail["employee_id"] = identity.Employee.ID
		detail["employee_name"] = identity.Employee.Name
	}
	if requestText != "" {
		value := []rune(requestText)
		if len(value) > 16000 {
			requestText = string(value[:15999]) + "…"
		}
		detail["request_text"] = requestText
	}
	call := &CallLog{service: s, identity: identity, summary: summary, started: started, detail: detail, events: events}
	item, err := s.Create(context.Background(), summary+"调用已接收", detail)
	if err == nil {
		call.id = item.ID
	}
	return call
}

func (l *CallLog) Add(message string, detail map[string]any) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.finished {
		return
	}
	now := time.Now()
	event := map[string]any{"time": now.Format("2006-01-02 15:04:05"), "elapsed_ms": time.Since(l.started).Milliseconds(), "message": message}
	if l.identity.Employee.ID != "" {
		delete(detail, "url")
	}
	if len(detail) > 0 {
		event["detail"] = detail
	}
	l.events = append(l.events, event)
	l.detail["updated_at"], l.detail["duration_ms"], l.detail["stage"], l.detail["events"] = event["time"], event["elapsed_ms"], message, l.events
	l.persist(l.summary + message)
}

func (l *CallLog) Update(detail map[string]any) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.finished {
		return
	}
	for key, value := range detail {
		l.detail[key] = value
	}
	l.detail["updated_at"], l.detail["duration_ms"] = time.Now().Format("2006-01-02 15:04:05"), time.Since(l.started).Milliseconds()
}

func (l *CallLog) Save(suffix string, status string, detail map[string]any) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.finished {
		return
	}
	l.finished = true
	if l.identity.Employee.ID != "" {
		delete(detail, "urls")
	}
	for key, value := range detail {
		l.detail[key] = value
	}
	now := time.Now()
	event := map[string]any{"time": now.Format("2006-01-02 15:04:05"), "elapsed_ms": time.Since(l.started).Milliseconds(), "message": suffix}
	l.events = append(l.events, event)
	l.detail["ended_at"], l.detail["updated_at"], l.detail["duration_ms"], l.detail["status"], l.detail["stage"], l.detail["events"] = event["time"], event["time"], event["elapsed_ms"], status, suffix, l.events
	if l.identity.Employee.ID != "" {
		l.recordUsage(status)
	}
	l.persist(l.summary + suffix)
}

func (l *CallLog) persist(summary string) {
	if l.id != "" {
		l.service.repo.UpdateLog(context.Background(), l.id, summary, l.detail)
	}
}

func (s *LogService) Delete(ctx context.Context, ids []string) (int64, error) {
	return s.repo.DeleteLogs(ctx, ids)
}

func (s *LogService) CleanupExpired(ctx context.Context, cutoff time.Time) error {
	return s.repo.DeleteLogsBefore(ctx, cutoff)
}

func (l *CallLog) usageSink() upstream.UsageSink {
	if l == nil || l.identity.Employee.ID == "" {
		return nil
	}
	return func(u upstream.Usage) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.usage.Source = "actual"
		l.usage.InputTokens += u.Input
		l.usage.OutputTokens += u.Output
		l.usage.TotalTokens += u.Total
	}
}
func (l *CallLog) estimate(in, out, images int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.usage.Images = images
	if l.usage.Source == "" {
		l.usage.Source = "estimated"
		l.usage.InputTokens = int64(in)
		l.usage.OutputTokens = int64(out)
		l.usage.TotalTokens = int64(in + out)
	}
}
func (l *CallLog) recordUsage(status string) {
	u := l.usage
	u.ID = l.id
	if u.ID == "" {
		u.ID = uuid.NewString()[:32]
	}
	u.KeyID = l.identity.ID
	u.EmployeeID = l.identity.Employee.ID
	u.Time = l.started.UTC()
	u.Model, _ = l.detail["model"].(string)
	u.Status = status
	if u.Source == "" {
		u.Source = "unknown"
	}
	if l.detail["cache_hit"] == true {
		u.Source = "cache"
	}
	l.detail["usage_source"] = u.Source
	l.detail["input_tokens"] = u.InputTokens
	l.detail["output_tokens"] = u.OutputTokens
	l.detail["total_tokens"] = u.TotalTokens
	l.detail["images"] = u.Images
	if err := l.service.repo.RecordUsage(context.Background(), u); err != nil {
		log.Printf("员工用量写入失败 %s: %v", u.ID, err)
		l.detail["usage_error"] = "用量写入失败"
	}
}
