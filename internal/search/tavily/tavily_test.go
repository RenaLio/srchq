package tavily

import (
	"context"
	"encoding/json/v2"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"srchq/internal/search"
)

func TestSearchSendsExpectedRequestAndMapsResults(t *testing.T) {
	var gotAuth, gotPath string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"title":"Hono routing","url":"https://hono.dev/docs/api/routing","favicon":"https://hono.dev/favicon.ico","content":"router matches paths","score":0.81,"published_date":"2026-11-30"}]}`)
	}))
	defer srv.Close()

	p := New("test-key")
	p.BaseURL = srv.URL

	out, err := p.Search(context.Background(), search.Request{Query: "hono routing", Limit: 5})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	results := out.Results
	if gotPath != "/search" {
		t.Errorf("path = %q, want /search", gotPath)
	}
	if gotAuth != "Bearer test-key" {
		t.Errorf("authorization = %q, want Bearer test-key", gotAuth)
	}
	if gotBody["max_results"] != float64(5) {
		t.Errorf("max_results = %v, want 5", gotBody["max_results"])
	}
	if gotBody["include_published_date"] != true {
		t.Errorf("include_published_date = %v, want true", gotBody["include_published_date"])
	}
	if gotBody["include_favicon"] != true {
		t.Errorf("include_favicon = %v, want true", gotBody["include_favicon"])
	}
	if len(results) != 1 {
		t.Fatalf("results = %d, want 1", len(results))
	}
	got := results[0]
	if got.Title != "Hono routing" || got.URL != "https://hono.dev/docs/api/routing" {
		t.Errorf("unexpected result: %+v", got)
	}
	if got.Snippet != "router matches paths" {
		t.Errorf("snippet = %q", got.Snippet)
	}
	if got.Favicon != "https://hono.dev/favicon.ico" {
		t.Errorf("favicon = %q", got.Favicon)
	}
	if got.Date != "2026-11-30T00:00:00Z" {
		t.Errorf("date = %q, want 2026-11-30T00:00:00Z", got.Date)
	}
	if got.Content != "router matches paths" {
		t.Errorf("content = %q", got.Content)
	}
	if got.Score == nil || math.Abs(*got.Score-0.81) > 1e-9 {
		t.Errorf("score = %v", got.Score)
	}
}

func TestSearchReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"detail":"rate limited"}`)
	}))
	defer srv.Close()

	p := New("test-key")
	p.BaseURL = srv.URL

	_, err := p.Search(context.Background(), search.Request{Query: "q", Limit: 1})
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("err = %v, want HTTP 429", err)
	}
}

func TestFilterSupportAllTrue(t *testing.T) {
	p := New("")
	support := p.FilterSupport()
	for _, name := range []string{"lang", "after", "before", "site", "exclude-site"} {
		if !support[name] {
			t.Errorf("filter %q should be supported natively", name)
		}
	}
}
