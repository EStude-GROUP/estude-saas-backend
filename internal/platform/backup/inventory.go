package backup

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

const (
	// StaleAfter flags a missing daily run with an hour of slack for the timer's
	// randomized delay and a slow upload.
	StaleAfter = 26 * time.Hour
	// MaxPageSize bounds retention lookups per request (one S3 call per row).
	MaxPageSize = 50
	// latestProbe is how many newest database versions are checked for a
	// valid lock when deciding the latest recovery point.
	latestProbe       = 10
	retentionWorkers  = 4
	inventoryTimeout  = 20 * time.Second
	maxInventoryScans = 5000
)

// Inventory is the control API's read-only view of the backup bucket. Its
// credential may list objects and read retention only; it cannot download,
// decrypt or delete backups, and it never holds BACKUP_ENCRYPTION_KEY.
type Inventory struct {
	client *minio.Client
	bucket string
	prefix string
}

type InventoryEntry struct {
	Name        string     `json:"name"`
	VersionID   string     `json:"versionId,omitempty"`
	Current     bool       `json:"current"`
	Kind        string     `json:"kind"`
	Size        int64      `json:"size"`
	CreatedAt   time.Time  `json:"createdAt"`
	Mode        string     `json:"mode,omitempty"`
	RetainUntil *time.Time `json:"retainUntil,omitempty"`
}

type InventoryReport struct {
	Configured      bool             `json:"configured"`
	Bucket          string           `json:"bucket,omitempty"`
	ObjectLock      string           `json:"objectLock,omitempty"`
	Versioning      string           `json:"versioning,omitempty"`
	DefaultMode     string           `json:"defaultMode,omitempty"`
	DefaultValidity string           `json:"defaultValidity,omitempty"`
	Protected       bool             `json:"protected"`
	LatestDatabase  *time.Time       `json:"latestDatabase,omitempty"`
	Stale           bool             `json:"stale"`
	StaleAfterHours int              `json:"staleAfterHours"`
	DatabaseCount   int              `json:"databaseCount"`
	TotalBytes      int64            `json:"totalBytes"`
	Total           int              `json:"total"`
	Backups         []InventoryEntry `json:"backups"`
}

// ErrInvalidPage reports a limit outside 1..MaxPageSize or a negative offset.
var ErrInvalidPage = errors.New("invalid backup page")

// NewInventoryFromEnv returns nil, nil when the reader credential is absent,
// so the console can show "not configured" instead of failing startup. The
// bucket settings alone do not enable it: they are shared with backup.sh.
func NewInventoryFromEnv() (*Inventory, error) { return newInventory(os.Getenv) }

func newInventory(getenv func(string) string) (*Inventory, error) {
	region := strings.TrimSpace(getenv("BACKUP_S3_REGION"))
	bucket := strings.TrimSpace(getenv("BACKUP_S3_BUCKET"))
	key, secret := getenv("BACKUP_READER_ACCESS_KEY"), getenv("BACKUP_READER_SECRET_KEY")
	if key == "" && secret == "" {
		return nil, nil
	}
	if region == "" || bucket == "" || key == "" || secret == "" {
		return nil, errors.New("backup inventory requires BACKUP_S3_REGION, BACKUP_S3_BUCKET, BACKUP_READER_ACCESS_KEY and BACKUP_READER_SECRET_KEY")
	}
	if getenv("BACKUP_ENCRYPTION_KEY") != "" || getenv("BACKUP_S3_SECRET_KEY") != "" {
		return nil, errors.New("control API must not receive backup writer credentials or BACKUP_ENCRYPTION_KEY")
	}
	endpoint := strings.TrimSpace(getenv("BACKUP_S3_ENDPOINT"))
	if endpoint == "" {
		endpoint = "https://s3." + region + ".amazonaws.com"
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("BACKUP_S3_ENDPOINT must be an http(s) origin without path or credentials")
	}
	prefix := strings.TrimSpace(getenv("BACKUP_S3_PREFIX"))
	if prefix == "" {
		prefix = "estude-saas/postgres/"
	}
	if !validPrefix(prefix) {
		return nil, errors.New("BACKUP_S3_PREFIX must be a relative path ending in '/' without '..' segments")
	}
	client, err := minio.New(u.Host, &minio.Options{Creds: credentials.NewStaticV4(key, secret, ""), Secure: u.Scheme == "https", Region: region})
	if err != nil {
		return nil, err
	}
	return &Inventory{client: client, bucket: bucket, prefix: prefix}, nil
}

type listedObject struct {
	Key          string
	VersionID    string
	Latest       bool
	Size         int64
	LastModified time.Time
}

type retention struct {
	Mode  string
	Until *time.Time
}

// Report summarises the bucket and returns one page of backup versions,
// newest first, with their lock state. A nil Inventory reports "not configured".
func (i *Inventory) Report(ctx context.Context, now time.Time, limit, offset int) (InventoryReport, error) {
	if limit < 1 || limit > MaxPageSize || offset < 0 {
		return InventoryReport{}, ErrInvalidPage
	}
	if i == nil {
		return InventoryReport{StaleAfterHours: int(StaleAfter / time.Hour), Backups: []InventoryEntry{}}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, inventoryTimeout)
	defer cancel()
	report := InventoryReport{Configured: true, Bucket: i.bucket}
	enabled, mode, validity, unit, err := i.client.GetObjectLockConfig(ctx, i.bucket)
	if err != nil {
		return report, fmt.Errorf("read object lock configuration: %w", err)
	}
	report.ObjectLock = enabled
	if mode != nil {
		report.DefaultMode = mode.String()
	}
	if validity != nil && unit != nil {
		report.DefaultValidity = strconv.FormatUint(uint64(*validity), 10) + " " + unit.String()
	}
	versioning, err := i.client.GetBucketVersioning(ctx, i.bucket)
	if err != nil {
		return report, fmt.Errorf("read bucket versioning: %w", err)
	}
	report.Versioning = versioning.Status

	var objects []listedObject
	// Versions, not current objects: an overwrite must not hide the locked
	// recovery point underneath it.
	for object := range i.client.ListObjects(ctx, i.bucket, minio.ListObjectsOptions{Prefix: i.prefix, Recursive: true, WithVersions: true}) {
		if object.Err != nil {
			return report, fmt.Errorf("list backups: %w", object.Err)
		}
		if object.IsDeleteMarker {
			continue
		}
		if len(objects) >= maxInventoryScans {
			return report, errors.New("too many backup objects to summarise; check the bucket lifecycle rule")
		}
		objects = append(objects, listedObject{Key: object.Key, VersionID: object.VersionID, Latest: object.IsLatest, Size: object.Size, LastModified: object.LastModified})
	}
	sorted := sortedBackups(objects)
	page := pageOf(sorted, limit, offset)
	candidates := newestDatabases(sorted, latestProbe)
	latest := latestLocked(candidates, i.retentions(ctx, candidates), now)
	return buildReport(report, sorted, page, i.retentions(ctx, page), latest, now), nil
}

// retentions reads each lock with bounded concurrency. A failed read leaves the
// entry without a lock, which the console shows as unverified.
func (i *Inventory) retentions(ctx context.Context, objects []listedObject) []retention {
	result := make([]retention, len(objects))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < retentionWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range jobs {
				mode, until, err := i.client.GetObjectRetention(ctx, i.bucket, objects[n].Key, objects[n].VersionID)
				if err == nil && mode != nil && until != nil {
					result[n] = retention{Mode: mode.String(), Until: until}
				}
			}
		}()
	}
	for n := range objects {
		jobs <- n
	}
	close(jobs)
	wg.Wait()
	return result
}

func sortedBackups(objects []listedObject) []listedObject {
	backups := []listedObject{}
	for _, object := range objects {
		if strings.HasSuffix(object.Key, objectSuffix) {
			backups = append(backups, object)
		}
	}
	sort.Slice(backups, func(a, b int) bool {
		if !backups[a].LastModified.Equal(backups[b].LastModified) {
			return backups[a].LastModified.After(backups[b].LastModified)
		}
		if backups[a].Key != backups[b].Key {
			return backups[a].Key > backups[b].Key
		}
		return backups[a].VersionID > backups[b].VersionID
	})
	return backups
}

func pageOf(sorted []listedObject, limit, offset int) []listedObject {
	if offset >= len(sorted) {
		return []listedObject{}
	}
	return sorted[offset:min(offset+limit, len(sorted))]
}

func newestDatabases(sorted []listedObject, n int) []listedObject {
	var result []listedObject
	for _, object := range sorted {
		if len(result) == n {
			break
		}
		if backupKind(object.Key) == "database" {
			result = append(result, object)
		}
	}
	return result
}

// latestLocked returns the newest database version whose lock is still in
// force. An unlocked object (e.g. written by an attacker) never counts, so it
// cannot make the backups look current.
func latestLocked(candidates []listedObject, locks []retention, now time.Time) *time.Time {
	for n, object := range candidates {
		if n < len(locks) && locks[n].Until != nil && locks[n].Until.After(now) {
			created := object.LastModified.UTC()
			return &created
		}
	}
	return nil
}

func buildReport(report InventoryReport, sorted, page []listedObject, locks []retention, latest *time.Time, now time.Time) InventoryReport {
	report.StaleAfterHours = int(StaleAfter / time.Hour)
	report.Protected = report.ObjectLock == "Enabled" && report.Versioning == "Enabled"
	report.Total = len(sorted)
	for _, object := range sorted {
		report.TotalBytes += object.Size
		if backupKind(object.Key) == "database" {
			report.DatabaseCount++
		}
	}
	report.Backups = make([]InventoryEntry, 0, len(page))
	for n, object := range page {
		entry := InventoryEntry{Name: path.Base(object.Key), VersionID: object.VersionID, Current: object.Latest, Kind: backupKind(object.Key), Size: object.Size, CreatedAt: object.LastModified.UTC()}
		if n < len(locks) && locks[n].Until != nil && locks[n].Until.After(now) {
			until := locks[n].Until.UTC()
			entry.Mode, entry.RetainUntil = locks[n].Mode, &until
		}
		report.Backups = append(report.Backups, entry)
	}
	report.LatestDatabase = latest
	report.Stale = latest == nil || now.Sub(*latest) > StaleAfter
	return report
}

// backupKind reads the name the upload command embeds: <name>-<timestamp>-<random>.
func backupKind(key string) string {
	name := path.Base(key)
	if cut := strings.Index(name, "-20"); cut > 0 {
		switch name[:cut] {
		case "database", "roles":
			return name[:cut]
		}
	}
	return "other"
}
