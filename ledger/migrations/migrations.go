// Package migrations - sql миграции
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
