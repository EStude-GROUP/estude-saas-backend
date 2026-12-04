package backup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

const (
	partSize        = 16 << 20 // bounds upload memory for the small backup container
	objectSuffix    = ".dump.estbk"
	formatMetadata  = "estude-backup-v1"
	maxListedBackup = 500
)

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

type Store struct {
	client *minio.Client
	cfg    Config
}

// Uploaded describes a stored recovery point. Values are safe to log: they
// contain no credentials or plaintext.
type Uploaded struct {
	Key           string    `json:"key"`
	VersionID     string    `json:"versionId"`
	Size          int64     `json:"size"`
	PlaintextSize int64     `json:"plaintextSize"`
	Mode          string    `json:"mode"`
	RetainUntil   time.Time `json:"retainUntil"`
}

type Listed struct {
	Key          string    `json:"key"`
	VersionID    string    `json:"versionId,omitempty"`
	Size         int64     `json:"size"`
	LastModified time.Time `json:"lastModified"`
}

type LockStatus struct {
	Bucket          string `json:"bucket"`
	ObjectLock      string `json:"objectLock"`
	Versioning      string `json:"versioning"`
	DefaultMode     string `json:"defaultMode,omitempty"`
	DefaultValidity string `json:"defaultValidity,omitempty"`
}

func NewStore(cfg Config) (*Store, error) {
	u, err := url.Parse(cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	client, err := minio.New(u.Host, &minio.Options{Creds: credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""), Secure: u.Scheme == "https", Region: cfg.Region})
	if err != nil {
		return nil, err
	}
	return &Store{client: client, cfg: cfg}, nil
}

// CheckBucket refuses to back up into a bucket that cannot enforce retention.
func (s *Store) CheckBucket(ctx context.Context) (LockStatus, error) {
	status := LockStatus{Bucket: s.cfg.Bucket}
	enabled, mode, validity, unit, err := s.client.GetObjectLockConfig(ctx, s.cfg.Bucket)
	if err != nil {
		return status, fmt.Errorf("read object lock configuration: %w", err)
	}
	status.ObjectLock = enabled
	if mode != nil {
		status.DefaultMode = mode.String()
	}
	if validity != nil && unit != nil {
		status.DefaultValidity = strconv.FormatUint(uint64(*validity), 10) + " " + unit.String()
	}
	versioning, err := s.client.GetBucketVersioning(ctx, s.cfg.Bucket)
	if err != nil {
		return status, fmt.Errorf("read bucket versioning: %w", err)
	}
	status.Versioning = versioning.Status
	if enabled != "Enabled" || !versioning.Enabled() {
		return status, errors.New("backup bucket must have versioning and S3 Object Lock enabled")
	}
	return status, nil
}

// Upload seals plaintextSize bytes from src and stores them as a new locked
// object. The size must be known so a short dump is rejected, not stored.
func (s *Store) Upload(ctx context.Context, name string, src io.Reader, plaintextSize int64, now time.Time) (Uploaded, error) {
	if !namePattern.MatchString(name) {
		return Uploaded{}, errors.New("backup name must be 1-40 lowercase letters, digits or '-'")
	}
	if plaintextSize < 1 {
		return Uploaded{}, errors.New("backup input is empty")
	}
	if _, err := s.CheckBucket(ctx); err != nil {
		return Uploaded{}, err
	}
	key, err := s.objectKey(name, now)
	if err != nil {
		return Uploaded{}, err
	}
	// A short input makes the sealed stream shorter than size, so the S3
	// client aborts the upload instead of storing a truncated dump.
	counted := &countingReader{r: src}
	sealed, err := Encrypt(io.LimitReader(counted, plaintextSize), s.cfg.EncryptionKey)
	if err != nil {
		return Uploaded{}, err
	}
	until := RetainUntil(now, s.cfg.RetentionDays)
	size := EncryptedSize(plaintextSize)
	info, err := s.client.PutObject(ctx, s.cfg.Bucket, key, sealed, size, minio.PutObjectOptions{
		ContentType:     "application/octet-stream",
		Mode:            minio.RetentionMode(s.cfg.Mode),
		RetainUntilDate: until,
		SendContentMd5:  true, // Object Lock writes require an integrity header
		PartSize:        partSize,
		UserMetadata:    map[string]string{"format": formatMetadata, "plaintext-size": strconv.FormatInt(plaintextSize, 10)},
	})
	if err != nil {
		return Uploaded{}, fmt.Errorf("upload backup: %w", err)
	}
	if counted.n != plaintextSize {
		return Uploaded{}, fmt.Errorf("backup input ended after %d of %d bytes", counted.n, plaintextSize)
	}
	result := Uploaded{Key: key, VersionID: info.VersionID, Size: info.Size, PlaintextSize: plaintextSize, Mode: s.cfg.Mode, RetainUntil: until}
	if info.Size != size {
		return result, fmt.Errorf("stored size %d differs from sealed size %d", info.Size, size)
	}
	return result, s.verifyRetention(ctx, result)
}

func (s *Store) verifyRetention(ctx context.Context, u Uploaded) error {
	mode, until, err := s.client.GetObjectRetention(ctx, s.cfg.Bucket, u.Key, u.VersionID)
	if err != nil {
		return fmt.Errorf("read object retention: %w", err)
	}
	if mode == nil || until == nil || mode.String() != u.Mode || until.Before(u.RetainUntil.Add(-time.Second)) {
		return errors.New("stored backup is not locked with the requested retention")
	}
	return nil
}

// List returns the newest backups first, at most limit entries.
func (s *Store) List(ctx context.Context, limit int) ([]Listed, error) {
	if limit < 1 || limit > maxListedBackup {
		return nil, fmt.Errorf("limit must be from 1 to %d", maxListedBackup)
	}
	var items []Listed
	for object := range s.client.ListObjects(ctx, s.cfg.Bucket, minio.ListObjectsOptions{Prefix: s.cfg.Prefix, Recursive: true}) {
		if object.Err != nil {
			return nil, object.Err
		}
		if strings.HasSuffix(object.Key, objectSuffix) {
			items = append(items, Listed{Key: object.Key, VersionID: object.VersionID, Size: object.Size, LastModified: object.LastModified})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].LastModified.Equal(items[j].LastModified) {
			return items[i].LastModified.After(items[j].LastModified)
		}
		return items[i].Key > items[j].Key
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

// Open returns the decrypted dump. Callers must read to io.EOF before trusting it.
func (s *Store) Open(ctx context.Context, key, versionID string) (io.ReadCloser, error) {
	if !strings.HasPrefix(key, s.cfg.Prefix) || !strings.HasSuffix(key, objectSuffix) || strings.Contains(key, "..") {
		return nil, errors.New("key is not a backup under BACKUP_S3_PREFIX")
	}
	object, err := s.client.GetObject(ctx, s.cfg.Bucket, key, minio.GetObjectOptions{VersionID: versionID})
	if err != nil {
		return nil, err
	}
	plain, err := Decrypt(object, s.cfg.EncryptionKey)
	if err != nil {
		object.Close()
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{plain, object}, nil
}

// Retention reports the lock on one object version.
func (s *Store) Retention(ctx context.Context, key, versionID string) (string, time.Time, error) {
	mode, until, err := s.client.GetObjectRetention(ctx, s.cfg.Bucket, key, versionID)
	if err != nil {
		return "", time.Time{}, err
	}
	if mode == nil || until == nil {
		return "", time.Time{}, errors.New("backup has no retention")
	}
	return mode.String(), *until, nil
}

func (s *Store) objectKey(name string, now time.Time) (string, error) {
	random := make([]byte, 4)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	utc := now.UTC()
	return s.cfg.Prefix + utc.Format("2006/01/02/") + name + "-" + utc.Format("20060102T150405Z") + "-" + hex.EncodeToString(random) + objectSuffix, nil
}

// RetainUntil rounds up to whole seconds, the precision S3 stores.
func RetainUntil(now time.Time, days int) time.Time {
	until := now.UTC().AddDate(0, 0, days)
	if truncated := until.Truncate(time.Second); !truncated.Equal(until) {
		return truncated.Add(time.Second)
	}
	return until
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}
