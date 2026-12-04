package backup

import (
	"context"
	"testing"
	"time"
)

func readerEnv(overrides map[string]string) func(string) string {
	values := map[string]string{
		"BACKUP_S3_REGION":         "ap-southeast-1",
		"BACKUP_S3_BUCKET":         "estude-saas-backup",
		"BACKUP_READER_ACCESS_KEY": "reader",
		"BACKUP_READER_SECRET_KEY": "reader-secret",
	}
	for k, v := range overrides {
		values[k] = v
	}
	return func(key string) string { return values[key] }
}

func TestInventoryConfig(t *testing.T) {
	if inv, err := newInventory(func(string) string { return "" }); inv != nil || err != nil {
		t.Fatalf("unset config must mean not configured, got %v %v", inv, err)
	}
	// Bucket settings shared with backup.sh must not break control startup.
	if inv, err := newInventory(readerEnv(map[string]string{"BACKUP_READER_ACCESS_KEY": "", "BACKUP_READER_SECRET_KEY": ""})); inv != nil || err != nil {
		t.Fatalf("bucket without reader key must mean not configured, got %v %v", inv, err)
	}
	if inv, err := newInventory(readerEnv(nil)); inv == nil || err != nil || inv.prefix != "estude-saas/postgres/" {
		t.Fatalf("valid reader config rejected: %v", err)
	}
	for name, override := range map[string]map[string]string{
		"partial":           {"BACKUP_READER_SECRET_KEY": ""},
		"missing bucket":    {"BACKUP_S3_BUCKET": ""},
		"writer secret":     {"BACKUP_S3_SECRET_KEY": "writer"},
		"encryption key":    {"BACKUP_ENCRYPTION_KEY": "key"},
		"endpoint path":     {"BACKUP_S3_ENDPOINT": "https://s3.example.com/x"},
		"prefix traversal":  {"BACKUP_S3_PREFIX": "a/../b/"},
		"prefix not folder": {"BACKUP_S3_PREFIX": "backups"},
	} {
		if _, err := newInventory(readerEnv(override)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestNilInventoryReportsNotConfigured(t *testing.T) {
	var inv *Inventory
	report, err := inv.Report(context.Background(), time.Now())
	if err != nil || report.Configured || report.Backups == nil || report.StaleAfterHours != 26 {
		t.Fatalf("unexpected report %+v, %v", report, err)
	}
}

func TestBuildReportOrdersAndFlagsStaleness(t *testing.T) {
	base := time.Date(2026, 12, 4, 19, 15, 0, 0, time.UTC)
	key := func(name string, at time.Time) string {
		return "estude-saas/postgres/" + at.Format("2006/01/02/") + name + "-" + at.Format("20060102T150405Z") + "-abcd1234" + objectSuffix
	}
	all := []listedObject{
		{Key: key("database", base.Add(-24*time.Hour)), Size: 100, LastModified: base.Add(-24 * time.Hour)},
		{Key: key("roles", base), Size: 3, LastModified: base},
		{Key: key("database", base), Size: 120, LastModified: base},
		{Key: "estude-saas/postgres/notes.txt", Size: 9, LastModified: base.Add(time.Hour)},
	}
	newest := newestBackups(all, 2)
	if len(newest) != 2 || newest[0].Key != key("roles", base) || newest[1].Key != key("database", base) {
		t.Fatalf("newest must be backups only, newest first with stable ties: %+v", newest)
	}
	until := base.AddDate(0, 0, 35)
	locks := []retention{{Mode: "COMPLIANCE", Until: &until}, {Mode: "COMPLIANCE", Until: &until}}
	report := buildReport(InventoryReport{Configured: true, ObjectLock: "Enabled", Versioning: "Enabled"}, all, newest, locks, base.Add(25*time.Hour))
	if !report.Protected || report.Stale || report.DatabaseCount != 2 || report.TotalBytes != 223 || !report.LatestDatabase.Equal(base) {
		t.Fatalf("unexpected summary %+v", report)
	}
	if report.Backups[0].Kind != "roles" || report.Backups[0].Mode != "COMPLIANCE" || report.Backups[1].RetainUntil == nil {
		t.Fatalf("unexpected entries %+v", report.Backups)
	}
	if stale := buildReport(InventoryReport{}, all, newest, locks, base.Add(27*time.Hour)); !stale.Stale || stale.Protected {
		t.Fatal("old backup or unlocked bucket must be flagged")
	}
	// A fresh database object without a lock (e.g. written by an attacker) is
	// listed but never counts as the latest recovery point.
	unlocked := buildReport(InventoryReport{}, all, newest, []retention{{Mode: "COMPLIANCE", Until: &until}, {}}, base.Add(time.Hour))
	if unlocked.LatestDatabase != nil || !unlocked.Stale || unlocked.Backups[1].RetainUntil != nil {
		t.Fatalf("unlocked backup counted as recovery point: %+v", unlocked)
	}
	if empty := buildReport(InventoryReport{}, nil, nil, nil, base); !empty.Stale || empty.Backups == nil {
		t.Fatal("no backups must be stale with an empty list")
	}
}
