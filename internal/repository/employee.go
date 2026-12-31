package repository

import (
	"context"
	"time"
)

type Employee struct {
	ID         string `gorm:"size:32;primaryKey" json:"id"`
	Number     string `gorm:"size:64;not null;uniqueIndex" json:"number"`
	Name       string `gorm:"size:128;not null" json:"name"`
	Department string `gorm:"size:128" json:"department"`
	Enabled    bool   `json:"enabled"`
	Daily      int64  `json:"daily"`
	Monthly    int64  `json:"monthly"`
}

// Independent of log retention and key deletion. Never store prompts or responses here.
type EmployeeUsage struct {
	ID           string    `gorm:"size:32;primaryKey"`
	EmployeeID   string    `gorm:"size:32;index:idx_employee_time,priority:1"`
	Time         time.Time `gorm:"index:idx_employee_time,priority:2;index"`
	KeyID        string    `gorm:"size:32"`
	Model        string    `gorm:"size:255"`
	Source       string    `gorm:"size:16"`
	Status       string    `gorm:"size:16"`
	InputTokens  int64
	OutputTokens int64
	TotalTokens  int64
	Images       int
}

type EmployeeSummary struct {
	EmployeeID   string `json:"employee_id"`
	Model        string `json:"model"`
	Source       string `json:"source"`
	Calls        int64  `json:"calls"`
	Failed       int64  `json:"failed"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
	TotalTokens  int64  `json:"total_tokens"`
	Images       int64  `json:"images"`
}

func (r *Repository) Employees(ctx context.Context) ([]Employee, error) {
	items := []Employee{}
	err := r.db.WithContext(ctx).Order("number").Find(&items).Error
	return items, err
}
func (r *Repository) Employee(ctx context.Context, id string) (Employee, error) {
	var e Employee
	err := r.db.WithContext(ctx).First(&e, "id = ?", id).Error
	return e, err
}
func (r *Repository) SaveEmployee(ctx context.Context, e Employee, create bool) error {
	db := r.db.WithContext(ctx)
	if create {
		return db.Create(&e).Error
	}
	return db.Model(&e).Select("Number", "Name", "Department", "Enabled", "Daily", "Monthly").Updates(e).Error
}
func (r *Repository) RecordUsage(ctx context.Context, u EmployeeUsage) error {
	return r.db.WithContext(ctx).Create(&u).Error
}
func (r *Repository) EmployeeSummary(ctx context.Context, start, end time.Time) ([]EmployeeSummary, error) {
	rows := []EmployeeSummary{}
	db := r.db.WithContext(ctx).Model(&EmployeeUsage{})
	if !start.IsZero() {
		db = db.Where("time >= ?", start)
	}
	if !end.IsZero() {
		db = db.Where("time < ?", end)
	}
	err := db.Select(`employee_id, model, source, count(*) as calls,
 sum(case when status = 'failed' then 1 else 0 end) as failed,
 sum(input_tokens) as input_tokens,sum(output_tokens) as output_tokens,
 sum(total_tokens) as total_tokens,sum(images) as images`).
		Group("employee_id, model, source").Order("total_tokens desc").Scan(&rows).Error
	return rows, err
}
func (r *Repository) QuotaReached(ctx context.Context, e Employee, now time.Time) (bool, error) {
	if e.Daily == 0 && e.Monthly == 0 {
		return false, nil
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	month := day.AddDate(0, 0, 1-day.Day())
	var used struct{ Daily, Monthly int64 }
	err := r.db.WithContext(ctx).Model(&EmployeeUsage{}).
		Where("employee_id = ? AND source = ? AND time >= ?", e.ID, "actual", month.UTC()).
		Select("coalesce(sum(case when time >= ? then total_tokens else 0 end),0) as daily, coalesce(sum(total_tokens),0) as monthly", day.UTC()).Scan(&used).Error
	return e.Daily > 0 && used.Daily >= e.Daily || e.Monthly > 0 && used.Monthly >= e.Monthly, err
}
func (r *Repository) EmployeeLogs(ctx context.Context, id string, start, end time.Time, page, size int) ([]Log, int64, error) {
	var items []Log
	var total int64
	db := r.db.WithContext(ctx).Model(&Log{}).Where("employee_id = ?", id)
	if !start.IsZero() {
		db = db.Where("time >= ?", start)
	}
	if !end.IsZero() {
		db = db.Where("time < ?", end)
	}
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := db.Order("time desc, id desc").Offset((page - 1) * size).Limit(size).Find(&items).Error
	return items, total, err
}
