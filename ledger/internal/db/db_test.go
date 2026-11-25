package db

import "testing"

func TestDSN(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "defaults",
			want: "postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable",
		},
		{
			name: "DATABASE_URL has priority",
			env: map[string]string{
				"DATABASE_URL": "postgres://u:p@db:5432/x?sslmode=disable",
				"DB_HOST":      "ignored",
			},
			want: "postgres://u:p@db:5432/x?sslmode=disable",
		},
		{
			name: "separate variables",
			env: map[string]string{
				"DB_HOST": "pg", "DB_PORT": "5433", "DB_USER": "app",
				"DB_PASS": "p@ss", "DB_NAME": "ledger",
			},
			want: "postgres://app:p%40ss@pg:5433/ledger?sslmode=disable",
		},
	}

	keys := []string{"DATABASE_URL", "DB_HOST", "DB_PORT", "DB_USER", "DB_PASS", "DB_NAME", "DB_SSLMODE"}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, k := range keys {
				t.Setenv(k, tt.env[k])
			}
			if got := DSN(); got != tt.want {
				t.Errorf("DSN() = %q, want %q", got, tt.want)
			}
		})
	}
}
