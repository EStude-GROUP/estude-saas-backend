package migrations

import "embed"

//go:embed control/*.sql tenant/*.sql
var Files embed.FS
