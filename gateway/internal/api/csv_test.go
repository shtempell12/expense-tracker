package api

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestExportCSV(t *testing.T) {
	t.Parallel()
	router, _ := newTestRouter(t)
	doRequest(t, router, http.MethodPost, "/api/transactions", `{"amount":450,"category":"еда","description":"ланч","date":"2025-09-10"}`)
	doRequest(t, router, http.MethodPost, "/api/transactions", `{"amount":100,"category":"кафе","date":"2025-10-01"}`)

	rec := doRequest(t, router, http.MethodGet, "/api/transactions/export.csv?from=2025-09-01&to=2025-09-30", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/csv; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "transactions.csv") {
		t.Errorf("Content-Disposition = %q", cd)
	}
	want := "id,date,category,amount,description\n1,2025-09-10,еда,450.00,ланч\n"
	if rec.Body.String() != want || rec.Header().Get("X-Rows") != "1" {
		t.Errorf("body = %q, X-Rows = %s", rec.Body.String(), rec.Header().Get("X-Rows"))
	}

	t.Run("ledger error is json", func(t *testing.T) {
		f := newFakeLedger()
		f.err = status.Error(codes.InvalidArgument, "invalid period: from must not be after to")
		rec := doRequest(t, testRouter(t, startFake(t, f), nil, DefaultRequestTimeout), http.MethodGet, "/api/transactions/export.csv?from=2025-10-01&to=2025-09-01", "")
		checkResponse(t, rec, http.StatusBadRequest)
		checkErrorBody(t, rec, "invalid period")
	})
}

func TestImportCSV(t *testing.T) {
	t.Parallel()
	const file = "date,category,amount\n2025-09-10,еда,300\n2025-09-11,еда,-1\n2025-09-12,еда,300\n"

	check := func(t *testing.T, rec *httptest.ResponseRecorder) {
		t.Helper()
		checkResponse(t, rec, http.StatusOK)
		resp := decode[CSVImportResponse](t, rec)
		if resp.Total != 3 || resp.Accepted != 1 || resp.Rejected != 2 {
			t.Fatalf("summary = %+v", resp)
		}
		if resp.Errors[0].Line != 3 || !strings.Contains(resp.Errors[0].Error, "amount") ||
			resp.Errors[1].Line != 4 || resp.Errors[1].Error != "budget exceeded" {
			t.Errorf("errors = %+v", resp.Errors)
		}
	}

	t.Run("raw body", func(t *testing.T) {
		t.Parallel()
		router, svc := newTestRouter(t)
		doRequest(t, router, http.MethodPost, "/api/budgets", `{"category":"еда","limit":500}`)
		req := httptest.NewRequest(http.MethodPost, "/api/transactions/import.csv?workers=2", strings.NewReader(file))
		req.Header.Set("Content-Type", "text/csv")
		authorize(t, req)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		check(t, rec)
		if svc.lastCSV.GetWorkers() != 2 || string(svc.lastCSV.GetData()) != file {
			t.Errorf("grpc request = %v", svc.lastCSV)
		}
	})

	t.Run("multipart", func(t *testing.T) {
		t.Parallel()
		router, _ := newTestRouter(t)
		doRequest(t, router, http.MethodPost, "/api/budgets", `{"category":"еда","limit":500}`)
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile("file", "bank.csv")
		fw.Write([]byte(file))
		mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/transactions/import.csv", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		authorize(t, req)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		check(t, rec)
	})

	bad := []struct {
		name, query, ctype, body string
		want                     int
		wantErr                  string
	}{
		{"empty", "", "text/csv", "", http.StatusBadRequest, "empty"},
		{"bad header from ledger", "", "text/csv", "foo,bar\n1,2\n", http.StatusBadRequest, "invalid csv"},
		{"bad workers", "?workers=0", "text/csv", file, http.StatusBadRequest, "workers"},
		{"multipart without file", "", "multipart/form-data; boundary=x", "--x--\r\n", http.StatusBadRequest, "field \"file\""},
		{"too large", "", "text/csv", "date,category,amount\n" + strings.Repeat("2025-09-10,еда,1\n", maxCSVBody/16), http.StatusRequestEntityTooLarge, "too large"},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			router, _ := newTestRouter(t)
			req := httptest.NewRequest(http.MethodPost, "/api/transactions/import.csv"+tt.query, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", tt.ctype)
			authorize(t, req)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			checkResponse(t, rec, tt.want)
			checkErrorBody(t, rec, tt.wantErr)
		})
	}

	t.Run("timeout returns partial", func(t *testing.T) {
		t.Parallel()
		f := newFakeLedger()
		f.hangImport = true
		router := testRouter(t, startFake(t, f), nil, 300*time.Millisecond)
		rec := doRequest(t, router, http.MethodPost, "/api/transactions/import.csv", file)
		checkResponse(t, rec, http.StatusGatewayTimeout)
		resp := decode[CSVImportTimeoutResponse](t, rec)
		if resp.Error != "request timeout" || resp.Partial.Accepted != 2 {
			t.Errorf("response = %+v", resp)
		}
	})

	t.Run("method not allowed", func(t *testing.T) {
		t.Parallel()
		router, _ := newTestRouter(t)
		checkResponse(t, doRequest(t, router, http.MethodGet, "/api/transactions/import.csv", ""), http.StatusMethodNotAllowed)
		checkResponse(t, doRequest(t, router, http.MethodPost, "/api/transactions/export.csv", ""), http.StatusMethodNotAllowed)
	})
}
