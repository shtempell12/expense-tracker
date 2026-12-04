// Package migrations - sql миграции auth, таблица версий своя чтобы не мешать ledger
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS

const TableName = "auth_goose_db_version"
