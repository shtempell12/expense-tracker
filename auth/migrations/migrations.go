// Package migrations — миграции Auth, вшиты в бинарь (auth migrate up).
// Таблица версий своя (auth_goose_db_version), чтобы не мешать миграциям Ledger
// в той же базе.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS

const TableName = "auth_goose_db_version"
