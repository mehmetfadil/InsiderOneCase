// Package migrations embeds the SQL migrations of the tracking database.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
