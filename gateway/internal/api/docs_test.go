package api

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/shtempell12/expense-tracker/gateway/internal/docs"
)

func TestDocsEndpoints(t *testing.T) {
	t.Parallel()
	router, _ := newTestRouter(t)

	rec := doRequestAuth(t, router, http.MethodGet, "/docs", "", "")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") ||
		!strings.Contains(rec.Body.String(), "/docs/openapi.yaml") {
		t.Errorf("/docs: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	rec = doRequestAuth(t, router, http.MethodGet, "/docs/openapi.yaml", "", "")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/yaml") ||
		!strings.HasPrefix(rec.Body.String(), "openapi: 3.0.3") {
		t.Errorf("/docs/openapi.yaml: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}

// Спецификация должна совпадать с роутером: каждый маршрут описан,
// лишних нет, все $ref ведут на существующие компоненты.
func TestOpenAPISpecMatchesRouter(t *testing.T) {
	t.Parallel()
	var spec struct {
		OpenAPI    string                               `yaml:"openapi"`
		Paths      map[string]map[string]map[string]any `yaml:"paths"`
		Components map[string]map[string]any            `yaml:"components"`
	}
	if err := yaml.Unmarshal(docs.Spec(), &spec); err != nil {
		t.Fatalf("spec is not valid yaml: %v", err)
	}
	if spec.OpenAPI != "3.0.3" {
		t.Errorf("openapi = %q", spec.OpenAPI)
	}

	routes := map[string][]string{
		"/ping":                        {"get"},
		"/ready":                       {"get"},
		"/api/auth/register":           {"post"},
		"/api/auth/login":              {"post"},
		"/api/transactions":            {"get", "post"},
		"/api/transactions/bulk":       {"post"},
		"/api/transactions/export.csv": {"get"},
		"/api/transactions/import.csv": {"post"},
		"/api/budgets":                 {"get", "post"},
		"/api/reports/summary":         {"get"},
	}
	router, _ := newTestRouter(t)
	for path, methods := range routes {
		ops, ok := spec.Paths[path]
		if !ok {
			t.Errorf("path %s is not documented", path)
			continue
		}
		if len(ops) != len(methods) {
			t.Errorf("%s: documented %d methods, want %d", path, len(ops), len(methods))
		}
		for _, m := range methods {
			op, ok := ops[m]
			if !ok {
				t.Errorf("%s %s is not documented", m, path)
				continue
			}
			if _, ok := op["responses"]; !ok {
				t.Errorf("%s %s has no responses", m, path)
			}
			// маршрут действительно есть в роутере (не 404)
			rec := doRequest(t, router, strings.ToUpper(m), path, "")
			if rec.Code == http.StatusNotFound {
				t.Errorf("%s %s documented but router returns 404", m, path)
			}
		}
	}
	for path := range spec.Paths {
		if _, ok := routes[path]; !ok {
			t.Errorf("spec has path %s that is not in router", path)
		}
	}

	refs := regexp.MustCompile(`\$ref: "#/components/(\w+)/(\w+)"`).FindAllStringSubmatch(string(docs.Spec()), -1)
	if len(refs) == 0 {
		t.Fatal("no $ref found")
	}
	for _, r := range refs {
		if _, ok := spec.Components[r[1]][r[2]]; !ok {
			t.Errorf("broken $ref #/components/%s/%s", r[1], r[2])
		}
	}
}
