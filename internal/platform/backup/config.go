package backup

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const (
	ModeCompliance   = "COMPLIANCE"
	ModeGovernance   = "GOVERNANCE"
	maxRetentionDays = 3650
)

// Config is read only by the backup command. Credentials are deliberately
// separate from STORAGE_*: application credentials must not reach backups.
type Config struct {
	Endpoint, Region, Bucket, Prefix string
	AccessKey, SecretKey             string
	Mode                             string
	RetentionDays                    int
	EncryptionKey                    []byte
}

func LoadConfig() (Config, error) { return parseConfig(os.Getenv) }

func parseConfig(getenv func(string) string) (Config, error) {
	c := Config{
		Endpoint:  strings.TrimSpace(getenv("BACKUP_S3_ENDPOINT")),
		Region:    strings.TrimSpace(getenv("BACKUP_S3_REGION")),
		Bucket:    strings.TrimSpace(getenv("BACKUP_S3_BUCKET")),
		Prefix:    strings.TrimSpace(getenv("BACKUP_S3_PREFIX")),
		AccessKey: getenv("BACKUP_S3_ACCESS_KEY"),
		SecretKey: getenv("BACKUP_S3_SECRET_KEY"),
		Mode:      strings.ToUpper(strings.TrimSpace(getenv("BACKUP_LOCK_MODE"))),
	}
	if c.Region == "" || c.Bucket == "" || c.AccessKey == "" || c.SecretKey == "" {
		return c, errors.New("BACKUP_S3_REGION, BACKUP_S3_BUCKET, BACKUP_S3_ACCESS_KEY and BACKUP_S3_SECRET_KEY are required")
	}
	if c.Endpoint == "" {
		c.Endpoint = "https://s3." + c.Region + ".amazonaws.com"
	}
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return c, errors.New("BACKUP_S3_ENDPOINT must be an http(s) origin without path or credentials")
	}
	if c.Prefix == "" {
		c.Prefix = "estude-saas/postgres/"
	}
	if !validPrefix(c.Prefix) {
		return c, errors.New("BACKUP_S3_PREFIX must be a relative path ending in '/' without '..' segments")
	}
	if c.Mode == "" {
		c.Mode = ModeCompliance
	}
	if c.Mode != ModeCompliance && c.Mode != ModeGovernance {
		return c, errors.New("BACKUP_LOCK_MODE must be COMPLIANCE or GOVERNANCE")
	}
	days := strings.TrimSpace(getenv("BACKUP_RETENTION_DAYS"))
	if days == "" {
		days = "35"
	}
	c.RetentionDays, err = strconv.Atoi(days)
	if err != nil || c.RetentionDays < 1 || c.RetentionDays > maxRetentionDays {
		return c, fmt.Errorf("BACKUP_RETENTION_DAYS must be an integer from 1 to %d", maxRetentionDays)
	}
	c.EncryptionKey, err = base64.StdEncoding.DecodeString(strings.TrimSpace(getenv("BACKUP_ENCRYPTION_KEY")))
	if err != nil || len(c.EncryptionKey) != 32 {
		return c, errors.New("BACKUP_ENCRYPTION_KEY requires base64 of 32 random bytes")
	}
	return c, nil
}

func validPrefix(prefix string) bool {
	if strings.HasPrefix(prefix, "/") || !strings.HasSuffix(prefix, "/") || len(prefix) > 200 {
		return false
	}
	for _, part := range strings.Split(strings.TrimSuffix(prefix, "/"), "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
				return false
			}
		}
	}
	return true
}
