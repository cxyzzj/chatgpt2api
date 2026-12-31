package repository

import (
	"path/filepath"
	"testing"
)

func TestLegacyEmployeeMigration(t *testing.T) {
	path := "sqlite:///" + filepath.Join(t.TempDir(), "upgrade.db")
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"DROP INDEX idx_logs_employee_id",
		"ALTER TABLE logs DROP COLUMN employee_id",
		"ALTER TABLE api_keys DROP COLUMN employee_id",
		"INSERT INTO api_keys(id,name,role,key,enabled,created_at) VALUES ('legacy','old','user','old-key',1,CURRENT_TIMESTAMP)",
		"INSERT INTO logs(id,time,summary,detail) VALUES ('legacy',CURRENT_TIMESTAMP,'old','{}')",
	} {
		if err := r.db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	r.Close()
	for range 2 {
		migrated, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		k, err := migrated.APIKeyByValue(t.Context(), "old-key")
		if err != nil || k.EmployeeID != "" || k.ID != "legacy" {
			t.Fatal(k, err)
		}
		_, count, err := migrated.Logs(t.Context(), "", "", 1, 10)
		if err != nil || count != 1 || !migrated.db.Migrator().HasIndex(&Log{}, "idx_logs_employee_id") {
			t.Fatal(count, err)
		}
		migrated.Close()
	}
}
