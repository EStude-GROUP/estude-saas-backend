package backup

import (
	"context"
	"errors"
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
	report, err := inv.Report(context.Background(), time.Now(), 20, 0)
	if err != nil || report.Configured || report.Backups == nil || report.StaleAfterHours != 26 {
		t.Fatalf("unexpected report %+v, %v", report, err)
	}
	for _, page := range [][2]int{{0, 0}, {MaxPageSize + 1, 0}, {20, -1}} {
		if _, err := inv.Report(context.Background(), time.Now(), page[0], page[1]); !errors.Is(err, ErrInvalidPage) {
			t.Errorf("page %v accepted: %v", page, err)
		}
	}
}

func TestReportPagingLatestAndStaleness(t *testing.T) {
	base := time.Date(2026, 12, 4, 19, 15, 0, 0, time.UTC)
	key := func(name string, at time.Time) string {
		return "estude-saas/postgres/" + at.Format("2006/01/02/") + name + "-" + at.Format("20060102T150405Z") + "-abcd1234" + objectSuffix
	}
	objects := []listedObject{
		{Key: key("database", base.Add(-24*time.Hour)), Size: 100, LastModified: base.Add(-24 * time.Hour)},
		{Key: key("roles", base), Size: 3, LastModified: base},
		{Key: key("database", base), Size: 120, LastModified: base},
		{Key: "estude-saas/postgres/notes.txt", Size: 9, LastModified: base.Add(time.Hour)},
	}
	sorted := sortedBackups(objects)
	if len(sorted) != 3 || sorted[0].Key != key("roles", base) || sorted[1].Key != key("database", base) {
		t.Fatalf("backups only, newest first with stable ties: %+v", sorted)
	}
	if p := pageOf(sorted, 2, 2); len(p) != 1 || p[0].Key != key("database", base.Add(-24*time.Hour)) {
		t.Fatalf("second page wrong: %+v", p)
	}
	if p := pageOf(sorted, 2, 10); len(p) != 0 || p == nil {
		t.Fatal("offset past end must give an empty page")
	}

	until := base.AddDate(0, 0, 35)
	locked := retention{Mode: "COMPLIANCE", Until: &until}
	databases := newestDatabases(sorted, latestProbe)
	if len(databases) != 2 || databases[0].Key != key("database", base) {
		t.Fatalf("database candidates wrong: %+v", databases)
	}
	// The newest database version is unlocked (e.g. an attacker's upload):
	// the latest recovery point falls back to the older locked one.
	latest := latestLocked(databases, []retention{{}, locked}, base.Add(time.Hour))
	if latest == nil || !latest.Equal(base.Add(-24*time.Hour)) {
		t.Fatalf("unlocked version counted as latest: %v", latest)
	}
	if expired := latestLocked(databases, []retention{locked, locked}, until.Add(time.Second)); expired != nil {
		t.Fatal("expired lock counted as recovery point")
	}

	page := pageOf(sorted, 2, 0)
	report := buildReport(InventoryReport{Configured: true, ObjectLock: "Enabled", Versioning: "Enabled"}, sorted, page, []retention{locked, {}}, latest, base.Add(time.Hour))
	if !report.Protected || report.Stale || report.Total != 3 || report.DatabaseCount != 2 || report.TotalBytes != 223 || len(report.Backups) != 2 {
		t.Fatalf("unexpected summary %+v", report)
	}
	if report.Backups[0].Kind != "roles" || report.Backups[0].Mode != "COMPLIANCE" || report.Backups[1].RetainUntil != nil {
		t.Fatalf("unexpected entries %+v", report.Backups)
	}
	if stale := buildReport(InventoryReport{}, sorted, page, nil, latest, base.Add(49*time.Hour)); !stale.Stale || stale.Protected {
		t.Fatal("old backup or unlocked bucket must be flagged")
	}
	if empty := buildReport(InventoryReport{}, []listedObject{}, []listedObject{}, nil, nil, base); !empty.Stale || empty.Backups == nil || empty.Total != 0 {
		t.Fatal("no backups must be stale with an empty list")
	}
}
