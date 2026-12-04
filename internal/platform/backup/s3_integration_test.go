package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
)

// Opt-in: TEST_BACKUP_S3_ENDPOINT must point to a disposable MinIO fixture
// (root credentials in TEST_BACKUP_S3_ACCESS_KEY/SECRET_KEY). The test creates
// its own buckets; never run it against production or the backup bucket.
func TestS3ObjectLockIntegration(t *testing.T) {
	endpoint := os.Getenv("TEST_BACKUP_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("TEST_BACKUP_S3_ENDPOINT not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	suffix := make([]byte, 4)
	rand.Read(suffix)
	cfg := Config{
		Endpoint: endpoint, Region: "us-east-1", Bucket: "backup-lock-" + hex.EncodeToString(suffix), Prefix: "estude-saas/postgres/",
		AccessKey: os.Getenv("TEST_BACKUP_S3_ACCESS_KEY"), SecretKey: os.Getenv("TEST_BACKUP_S3_SECRET_KEY"),
		Mode: ModeGovernance, RetentionDays: 1, EncryptionKey: testKey(t),
	}
	store, err := NewStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.client.MakeBucket(ctx, cfg.Bucket, minio.MakeBucketOptions{Region: cfg.Region, ObjectLocking: true}); err != nil {
		t.Fatal(err)
	}

	plain := make([]byte, 3*chunkSize+123)
	rand.Read(plain)
	uploaded, err := store.Upload(ctx, "database", bytes.NewReader(plain), int64(len(plain)), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if uploaded.VersionID == "" || uploaded.Size != EncryptedSize(int64(len(plain))) {
		t.Fatalf("unexpected upload result %+v", uploaded)
	}

	// The backup credential must not be able to delete a locked version.
	if err := store.client.RemoveObject(ctx, cfg.Bucket, uploaded.Key, minio.RemoveObjectOptions{VersionID: uploaded.VersionID}); err == nil {
		t.Fatal("locked backup version was deleted")
	}
	// Overwriting creates a new version; the locked one stays readable.
	if _, err := store.client.PutObject(ctx, cfg.Bucket, uploaded.Key, strings.NewReader("ransom"), 6, minio.PutObjectOptions{}); err != nil {
		t.Fatal(err)
	}
	plainReader, err := store.Open(ctx, uploaded.Key, uploaded.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(plainReader)
	plainReader.Close()
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("locked version not intact: %v", err)
	}
	// The current (overwritten) version is rejected as not a valid backup.
	if current, err := store.Open(ctx, uploaded.Key, ""); err == nil {
		_, err = io.ReadAll(current)
		current.Close()
		if err == nil {
			t.Fatal("tampered current version accepted")
		}
	}

	// A dump that ends early must not become a recovery point.
	if _, err := store.Upload(ctx, "short", bytes.NewReader(plain[:100]), int64(len(plain)), time.Now()); err == nil {
		t.Fatal("short input uploaded")
	}
	items, err := store.List(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Key != uploaded.Key {
		t.Fatalf("unexpected listing %+v", items)
	}

	// The console's read-only inventory sees the locked backup but not content.
	inventory := &Inventory{client: store.client, bucket: cfg.Bucket, prefix: cfg.Prefix}
	report, err := inventory.Report(ctx, time.Now(), 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Both versions are listed: the attacker's unlocked overwrite (current) and
	// the locked original, which alone counts as the latest recovery point.
	if !report.Protected || report.Stale || report.DatabaseCount != 2 || report.Total != 2 || len(report.Backups) != 2 {
		t.Fatalf("unexpected inventory %+v", report)
	}
	var locked, overwrite InventoryEntry
	for _, entry := range report.Backups {
		if entry.VersionID == uploaded.VersionID {
			locked = entry
		} else {
			overwrite = entry
		}
	}
	if locked.Mode != ModeGovernance || locked.RetainUntil == nil || locked.Current || overwrite.RetainUntil != nil || !overwrite.Current || !report.LatestDatabase.Equal(locked.CreatedAt) {
		t.Fatalf("locked version hidden or overwrite trusted: %+v", report.Backups)
	}

	// With a list/retention-only IAM user (TEST_BACKUP_S3_READER_*, policy
	// created by the fixture script) the inventory works but downloads fail.
	if readerKey := os.Getenv("TEST_BACKUP_S3_READER_ACCESS_KEY"); readerKey != "" {
		reader, err := newInventory(func(name string) string {
			return map[string]string{"BACKUP_S3_ENDPOINT": endpoint, "BACKUP_S3_REGION": cfg.Region, "BACKUP_S3_BUCKET": cfg.Bucket,
				"BACKUP_READER_ACCESS_KEY": readerKey, "BACKUP_READER_SECRET_KEY": os.Getenv("TEST_BACKUP_S3_READER_SECRET_KEY")}[name]
		})
		if err != nil {
			t.Fatal(err)
		}
		if report, err := reader.Report(ctx, time.Now(), 1, 1); err != nil || report.LatestDatabase == nil || report.Total != 2 || len(report.Backups) != 1 {
			t.Fatalf("reader inventory failed: %+v %v", report, err)
		}
		object, err := reader.client.GetObject(ctx, cfg.Bucket, uploaded.Key, minio.GetObjectOptions{})
		if err == nil {
			_, err = object.Stat()
		}
		if err == nil {
			t.Fatal("read-only inventory credential could download a backup")
		}
	}

	plainBucket := cfg
	plainBucket.Bucket = cfg.Bucket + "-nolock"
	if err := store.client.MakeBucket(ctx, plainBucket.Bucket, minio.MakeBucketOptions{Region: cfg.Region}); err != nil {
		t.Fatal(err)
	}
	unlocked, _ := NewStore(plainBucket)
	if _, err := unlocked.Upload(ctx, "database", bytes.NewReader(plain), int64(len(plain)), time.Now()); err == nil {
		t.Fatal("upload accepted into bucket without Object Lock")
	}
}
