// Package migrations embeds the SQL migrations of the delivery database.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
