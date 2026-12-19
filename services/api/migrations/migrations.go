// Package migrations embeds the SQL files so the service can apply them on startup.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
