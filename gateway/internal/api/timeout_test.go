package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/shtempell12/expense-tracker/ledger"
)

// slowService — сервис, у которого отчёт считается долго и уважает ctx.
// Остальные методы берём из обычного in-memory сервиса.
type slowService struct {
	ledger.Service
	delay time.Duration
}

func (s slowService) GetReportSummary(ctx context.Context, from, to string) (ledger.ReportSummary, error) {
	select {
	case <-ctx.Done():
		return ledger.ReportSummary{}, ctx.Err()
	case <-time.After(s.delay):
		return s.Service.GetReportSummary(ctx, from, to)
	}
}

func TestReportSummaryTimeout(t *testing.T) {
	t.Parallel()
	svc := slowService{Service: ledger.NewInMemory(), delay: 5 * time.Second}
	router := NewRouter(svc, 50*time.Millisecond)

	start := time.Now()
	rec := doRequest(t, router, http.MethodGet, "/api/reports/summary?from=2025-09-01&to=2025-09-30", "")
	elapsed := time.Since(start)

	checkResponse(t, rec, http.StatusGatewayTimeout)
	if e := decode[ErrorResponse](t, rec); e.Error != "request timeout" {
		t.Errorf("error = %q, want %q", e.Error, "request timeout")
	}
	if elapsed > time.Second {
		t.Errorf("handler did not stop on timeout: took %s", elapsed)
	}
}

func TestReportSummaryWithinTimeout(t *testing.T) {
	t.Parallel()
	svc := slowService{Service: ledger.NewInMemory(), delay: 20 * time.Millisecond}
	router := NewRouter(svc, time.Second)

	doRequest(t, router, http.MethodPost, "/api/budgets", `{"category":"еда","limit":5000}`)
	doRequest(t, router, http.MethodPost, "/api/transactions", `{"amount":1234.56,"category":"еда","date":"2025-09-10"}`)
	doRequest(t, router, http.MethodPost, "/api/transactions", `{"amount":789,"category":"транспорт","date":"2025-09-11"}`)

	rec := doRequest(t, router, http.MethodGet, "/api/reports/summary?from=2025-09-01&to=2025-09-30", "")
	checkResponse(t, rec, http.StatusOK)
	rep := decode[ReportResponse](t, rec)
	if rep.ByCategory["еда"] != 1234.56 || rep.ByCategory["транспорт"] != 789 || len(rep.ByCategory) != 2 {
		t.Errorf("by_category = %v", rep.ByCategory)
	}
}

func TestTimeoutMiddleware(t *testing.T) {
	t.Parallel()

	t.Run("handler ignores response after deadline", func(t *testing.T) {
		t.Parallel()
		// обработчик ничего не пишет, просто ждёт отмены
		h := Timeout(30 * time.Millisecond)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}))
		rec := doRequest(t, h, http.MethodGet, "/", "")
		if rec.Code != http.StatusGatewayTimeout {
			t.Fatalf("status = %d, want 504", rec.Code)
		}
		checkErrorBody(t, rec, "request timeout")
	})

	t.Run("deadline is set in context", func(t *testing.T) {
		t.Parallel()
		var hasDeadline bool
		h := Timeout(time.Second)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, hasDeadline = r.Context().Deadline()
			writeJSON(w, http.StatusOK, map[string]string{"ok": "1"})
		}))
		rec := doRequest(t, h, http.MethodGet, "/", "")
		if rec.Code != http.StatusOK || !hasDeadline {
			t.Errorf("status = %d, hasDeadline = %v", rec.Code, hasDeadline)
		}
	})

	t.Run("fast handler is not touched", func(t *testing.T) {
		t.Parallel()
		h := Timeout(time.Second)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusConflict, "budget exceeded")
		}))
		rec := doRequest(t, h, http.MethodGet, "/", "")
		if rec.Code != http.StatusConflict {
			t.Errorf("status = %d, want 409", rec.Code)
		}
	})
}

func TestParsePeriod(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, from, to string
		wantErr        bool
	}{
		{"ok", "2025-09-01", "2025-09-30", false},
		{"same day", "2025-09-01", "2025-09-01", false},
		{"empty from", "", "2025-09-30", true},
		{"bad from", "2025/09/01", "2025-09-30", true},
		{"bad to", "2025-09-01", "30-09-2025", true},
		{"from after to", "2025-10-01", "2025-09-01", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, _, err := parsePeriod(tt.from, tt.to); (err != nil) != tt.wantErr {
				t.Errorf("parsePeriod(%q, %q) error = %v, wantErr %v", tt.from, tt.to, err, tt.wantErr)
			}
		})
	}
}
