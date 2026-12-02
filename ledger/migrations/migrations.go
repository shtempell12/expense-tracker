// Package migrations — SQL-миграции Goose, вшитые в бинарь ledger
// (команда `ledger migrate up`, сервис migrate в docker-compose).
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
