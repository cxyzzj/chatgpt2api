package handler

import (
	"errors"
	"github.com/basketikun/chatgpt2api/internal/repository"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"strings"
	"time"
	"unicode/utf8"
)

type EmployeeHandler struct{ Repo *repository.Repository }

func (h EmployeeHandler) RegisterRoutes(admin *gin.RouterGroup) {
	admin.GET("/employees", h.list)
	admin.POST("/employees", h.save)
	admin.POST("/employees/:id", h.save)
	admin.GET("/employees/:id/logs", h.logs)
}

func employeeDates(c *gin.Context) (start, end time.Time, err error) {
	if v := c.Query("start_date"); v != "" {
		start, err = time.ParseInLocation(time.DateOnly, v, time.Local)
		if err != nil {
			return
		}
	}
	if v := c.Query("end_date"); v != "" {
		end, err = time.ParseInLocation(time.DateOnly, v, time.Local)
		if err != nil {
			return
		}
		end = end.AddDate(0, 0, 1)
		if !start.Before(end) {
			err = errors.New("起始日期不能晚于结束日期")
		}
	}
	return start.UTC(), end.UTC(), err
}
func (h EmployeeHandler) list(c *gin.Context) {
	ctx := c.Request.Context()
	start, end, err := employeeDates(c)
	if err != nil {
		writeError(c, 400, err)
		return
	}
	items, err := h.Repo.Employees(ctx)
	if err != nil {
		writeError(c, 500, err)
		return
	}
	rows, err := h.Repo.EmployeeSummary(ctx, start, end)
	writeResult(c, gin.H{"items": items, "usage": rows}, err)
}
func (h EmployeeHandler) save(c *gin.Context) {
	ctx := c.Request.Context()
	var item repository.Employee
	if id := c.Param("id"); id != "" {
		var err error
		item, err = h.Repo.Employee(ctx, id)
		if err != nil {
			writeError(c, 404, errors.New("员工不存在"))
			return
		}
	} else {
		item.Enabled = true
	}
	if err := c.ShouldBindJSON(&item); err != nil {
		writeError(c, 400, err)
		return
	}
	item.ID = c.Param("id")
	create := item.ID == ""
	if create {
		item.ID = strings.ReplaceAll(uuid.NewString(), "-", "")
	}
	item.Name = strings.TrimSpace(item.Name)
	item.Number = strings.TrimSpace(item.Number)
	item.Department = strings.TrimSpace(item.Department)
	if item.Name == "" || item.Number == "" || utf8.RuneCountInString(item.Name) > 128 || utf8.RuneCountInString(item.Number) > 64 || utf8.RuneCountInString(item.Department) > 128 || item.Daily < 0 || item.Monthly < 0 {
		writeError(c, 400, errors.New("请检查姓名、工号、部门长度及额度，额度须为非负整数"))
		return
	}
	if err := h.Repo.SaveEmployee(ctx, item, create); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			err = errors.New("工号已存在")
		}
		writeError(c, 400, err)
		return
	}
	c.JSON(200, item)
}
func (h EmployeeHandler) logs(c *gin.Context) {
	start, end, err := employeeDates(c)
	if err != nil {
		writeError(c, 400, err)
		return
	}
	page, size := max(1, intQuery(c.Query("page"), 1)), min(100, max(1, intQuery(c.Query("page_size"), 20)))
	logs, total, err := h.Repo.EmployeeLogs(c.Request.Context(), c.Param("id"), start, end, page, size)
	items := make([]LogResponse, 0, len(logs))
	for _, l := range logs {
		items = append(items, toLogResponse(l))
	}
	writeResult(c, gin.H{"items": items, "total": total}, err)
}

// Only settled upstream totals count. A request already in flight can cross the limit.
func (h EmployeeHandler) CheckQuota(c *gin.Context) {
	e := identity(c).Employee
	if e.ID == "" || c.Request.Method != "POST" || !(strings.HasPrefix(c.FullPath(), "/v1/") || strings.HasPrefix(c.FullPath(), "/api/tasks/")) {
		return
	}
	reached, err := h.Repo.QuotaReached(c.Request.Context(), e, time.Now())
	if err != nil {
		c.Abort()
		writeError(c, 503, errors.New("无法查询员工额度"))
		return
	}
	if reached {
		c.Abort()
		writeError(c, 429, errors.New("员工当日或当月实际 Token 额度已用完"))
	}
}
