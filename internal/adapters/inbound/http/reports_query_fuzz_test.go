package http_test

import (
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// FuzzCatalogGrowthQuery: any raw query string on GET /reports/catalog-growth never panics the handler and
// is answered 200 or an RFC 7807 400 (never 500 with a healthy store); a 200 means `from` and `to` are
// RFC 3339 timestamps and granularity is absent or `day`, and the store saw exactly those values.
func FuzzCatalogGrowthQuery(f *testing.F) {
	for _, q := range []string{
		"", "from=2026-06-01T00:00:00Z&to=2026-06-08T00:00:00Z",
		"from=2026-06-01T00:00:00Z&to=2026-06-08T00:00:00Z&granularity=day&scope=WH1",
		"from=2026-06-01T00:00:00Z&to=2026-06-08T00:00:00Z&granularity=week",
		"from=2026-06-01&to=x", "from=%zz", "from=2026-06-01T00:00:00.5Z&to=2026-06-08T00:00:00-03:00", "from=2026-06-01T00:00:00Z&from=bad&to=2026-06-08T00:00:00%2B02:00",
	} {
		f.Add(q)
	}
	f.Fuzz(func(t *testing.T, rawQuery string) {
		store := &fakeReportStore{}
		req := httptest.NewRequest(stdhttp.MethodGet, "/reports/catalog-growth", nil)
		req.URL.RawQuery = rawQuery
		rec := httptest.NewRecorder()
		newReportsServer(store).ServeHTTP(rec, req)
		checkCatalogGrowthAnswer(t, rawQuery, rec, store)
	})
}

// checkCatalogGrowthAnswer judges one answer against the documented query rules, written independently of
// the handler: `from` and `to` required RFC 3339, granularity absent or `day`.
func checkCatalogGrowthAnswer(t *testing.T, rawQuery string, rec *httptest.ResponseRecorder, store *fakeReportStore) {
	t.Helper()
	q, _ := url.ParseQuery(rawQuery)
	from, errFrom := time.Parse(time.RFC3339, q.Get("from"))
	to, errTo := time.Parse(time.RFC3339, q.Get("to"))
	wantOK := q.Get("from") != "" && q.Get("to") != "" && errFrom == nil && errTo == nil &&
		(q.Get("granularity") == "" || q.Get("granularity") == "day")

	switch rec.Code {
	case stdhttp.StatusOK:
		if !wantOK {
			t.Fatalf("query %q answered 200 but is not a valid report query", rawQuery)
		}
		if !store.lastQuery.From.Equal(from) || !store.lastQuery.To.Equal(to) || store.lastQuery.Scope != q.Get("scope") {
			t.Fatalf("query %q reached the store as %+v", rawQuery, store.lastQuery)
		}
	case stdhttp.StatusBadRequest:
		if wantOK {
			t.Fatalf("valid query %q answered 400: %s", rawQuery, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
			t.Fatalf("400 for %q is not a problem document: %q", rawQuery, ct)
		}
	default:
		t.Fatalf("query %q answered %d", rawQuery, rec.Code)
	}
}
