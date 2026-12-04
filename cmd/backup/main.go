// Backup seals PostgreSQL dumps and stores them in an S3 Object Lock bucket.
// It never connects to the database: the operator script pipes a verified
// pg_dump file so the client version always matches the server.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/EStude-IUH/estude-backend/internal/platform/backup"
)

const usage = "commands: check, upload --size BYTES [--name database] < dump, list [--limit 30], verify --key KEY [--version-id ID], download --key KEY [--version-id ID] --output PATH"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "backup:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) < 1 {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet("backup "+args[0], flag.ContinueOnError)
	size := flags.Int64("size", 0, "exact plaintext size in bytes")
	name := flags.String("name", "database", "backup name used in the object key")
	limit := flags.Int("limit", 30, "maximum backups to list")
	key := flags.String("key", "", "backup object key")
	versionID := flags.String("version-id", "", "object version ID (defaults to current)")
	output := flags.String("output", "", "restored dump path; must not exist")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	cfg, err := backup.LoadConfig()
	if err != nil {
		return err
	}
	store, err := backup.NewStore(cfg)
	if err != nil {
		return err
	}
	out := json.NewEncoder(os.Stdout)
	switch args[0] {
	case "check":
		status, err := store.CheckBucket(ctx)
		if err != nil {
			return err
		}
		return out.Encode(status)
	case "upload":
		result, err := store.Upload(ctx, *name, os.Stdin, *size, time.Now())
		if err != nil {
			return err
		}
		return out.Encode(result)
	case "list":
		items, err := store.List(ctx, *limit)
		if err != nil {
			return err
		}
		return out.Encode(items)
	case "verify":
		n, err := copyBackup(ctx, store, *key, *versionID, io.Discard)
		if err != nil {
			return err
		}
		mode, until, err := store.Retention(ctx, *key, *versionID)
		if err != nil {
			return err
		}
		return out.Encode(map[string]any{"key": *key, "plaintextSize": n, "mode": mode, "retainUntil": until, "intact": true})
	case "download":
		return download(ctx, store, *key, *versionID, *output)
	default:
		return errors.New(usage)
	}
}

func copyBackup(ctx context.Context, store *backup.Store, key, versionID string, dst io.Writer) (int64, error) {
	if key == "" {
		return 0, errors.New("--key is required")
	}
	plain, err := store.Open(ctx, key, versionID)
	if err != nil {
		return 0, err
	}
	defer plain.Close()
	return io.Copy(dst, plain)
}

// download writes to a temporary sibling and renames only after every chunk
// authenticated, so a partial or tampered dump never appears at the target.
func download(ctx context.Context, store *backup.Store, key, versionID, output string) error {
	if output == "" || output == "-" {
		return errors.New("--output must be a file path")
	}
	if _, err := os.Lstat(output); !errors.Is(err, os.ErrNotExist) {
		return errors.New("--output already exists")
	}
	tmp, err := os.CreateTemp(filepath.Dir(output), ".restore-*.partial")
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	n, err := copyBackup(ctx, store, key, versionID, tmp)
	if err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Link(tmp.Name(), output); err != nil {
		return err
	}
	os.Remove(tmp.Name())
	keep = true
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"output": output, "plaintextSize": n})
}
