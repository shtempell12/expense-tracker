package api

import (
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	ledgerv1 "github.com/shtempell12/expense-tracker/gateway/ledger/v1"
)

const maxCSVBody = 8 << 20 // 8 МБ

// ExportCSV — GET /api/transactions/export.csv?from=YYYY-MM-DD&to=YYYY-MM-DD.
// from и to необязательные. Отдаёт файл text/csv.
func (h *Handlers) ExportCSV(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	file, err := h.ledger.ExportTransactionsCSV(r.Context(), &ledgerv1.ExportTransactionsCSVRequest{
		From: q.Get("from"),
		To:   q.Get("to"),
	})
	if err != nil {
		writeGRPCError(w, r, "export csv", err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="transactions.csv"`)
	w.Header().Set("X-Rows", strconv.Itoa(int(file.GetRows())))
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(file.GetData()); err != nil {
		log.Printf("export csv: write response: %v", err)
	}
}

type CSVImportError struct {
	Line  int    `json:"line"`
	Error string `json:"error"`
}

type CSVImportResponse struct {
	Total    int              `json:"total"`
	Accepted int              `json:"accepted"`
	Rejected int              `json:"rejected"`
	Errors   []CSVImportError `json:"errors"`
}

type CSVImportTimeoutResponse struct {
	Error   string            `json:"error"`
	Partial CSVImportResponse `json:"partial"`
}

func newCSVImportResponse(r *ledgerv1.ImportTransactionsResponse) CSVImportResponse {
	resp := CSVImportResponse{
		Total:    int(r.GetTotal()),
		Accepted: int(r.GetAccepted()),
		Rejected: int(r.GetRejected()),
		Errors:   make([]CSVImportError, 0, len(r.GetErrors())),
	}
	for _, e := range r.GetErrors() {
		resp.Errors = append(resp.Errors, CSVImportError{Line: int(e.GetIndex()), Error: e.GetError()})
	}
	return resp
}

// ImportCSV — POST /api/transactions/import.csv?workers=N.
// Файл можно прислать телом запроса (Content-Type: text/csv) или формой
// multipart/form-data в поле "file". Ответ — сводка, в ошибках номер строки
// файла (заголовок — строка 1).
func (h *Handlers) ImportCSV(w http.ResponseWriter, r *http.Request) {
	workers, err := parseWorkers(r.URL.Query().Get("workers"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxCSVBody)
	data, err := readCSVBody(r)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("file is too large, max %d MB", maxCSVBody>>20))
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusBadRequest, "csv file is empty")
		return
	}

	out, err := h.ledger.ImportTransactionsCSV(r.Context(), &ledgerv1.ImportTransactionsCSVRequest{
		Data:    data,
		Workers: int32(workers),
	})
	if err != nil {
		st := status.Convert(err)
		if st.Code() == codes.DeadlineExceeded || st.Code() == codes.Canceled {
			partial := CSVImportResponse{Errors: []CSVImportError{}}
			for _, d := range st.Details() {
				if p, ok := d.(*ledgerv1.ImportTransactionsResponse); ok {
					partial = newCSVImportResponse(p)
				}
			}
			log.Printf("%s %s: csv import aborted: %v (accepted %d)", r.Method, r.URL.Path, err, partial.Accepted)
			writeJSON(w, http.StatusGatewayTimeout, CSVImportTimeoutResponse{Error: "request timeout", Partial: partial})
			return
		}
		writeGRPCError(w, r, "import csv", err)
		return
	}
	writeJSON(w, http.StatusOK, newCSVImportResponse(out))
}

func readCSVBody(r *http.Request) ([]byte, error) {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "multipart/form-data" {
		return io.ReadAll(r.Body)
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return nil, err
		}
		return nil, errors.New(`multipart form must contain a csv file in field "file"`)
	}
	defer f.Close()
	return io.ReadAll(f)
}
