package keenable

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/RenaLio/srchq/internal/search"
)

func TestSearchKeyedSendsRequestAndMapsResults(t *testing.T) {
	var gotKey, gotPath string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("X-API-Key")
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		io.WriteString(w, `{"results":[{"title":"Keenable doc","url":"https://docs.example/guide","snippet":"a guide","published_at":"2026-11-30T00:00:00Z"}]}`)
	}))
	defer srv.Close()

	p := New("keen_test")
	p.BaseURL = srv.URL

	out, err := p.Search(context.Background(), search.Request{
		Query: "golang error handling", Limit: 5,
		After: "2026-01-01", Before: "2026-06-30",
		ExcludeSites: []string{"medium.com"}, Raw: true,
	})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	if gotPath != "/v1/search" {
		t.Errorf("path = %q, want /v1/search", gotPath)
	}
	if gotKey != "keen_test" {
		t.Errorf("key header = %q", gotKey)
	}
	if gotBody["published_after"] != "2026-01-01" || gotBody["published_before"] != "2026-06-30" {
		t.Errorf("date filters = %v", gotBody)
	}
	if gotBody["exclude_domains"] == nil {
		t.Errorf("exclude_domains missing: %v", gotBody)
	}
	if out.Tier != "keyed" {
		t.Errorf("tier = %q, want keyed", out.Tier)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(out.Results))
	}
	got := out.Results[0]
	if got.Title != "Keenable doc" || got.URL != "https://docs.example/guide" {
		t.Errorf("unexpected result: %+v", got)
	}
	if got.Snippet != "a guide" {
		t.Errorf("snippet = %q", got.Snippet)
	}
	if got.Date != "2026-11-30T00:00:00Z" {
		t.Errorf("date = %q", got.Date)
	}
	if len(out.Raw) != 1 || !strings.Contains(string(out.Raw[0]), `"snippet"`) {
		t.Errorf("raw = %v", out.Raw)
	}
}

func TestSearchKeylessUsesPublicEndpointAndTitleHeader(t *testing.T) {
	var gotPath, gotTitle string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotTitle = r.Header.Get("X-Keenable-Title")
		io.WriteString(w, `{"results":[]}`)
	}))
	defer srv.Close()

	p := New("") // keyless
	p.BaseURL = srv.URL

	if _, err := p.Search(context.Background(), search.Request{Query: "q", Limit: 1}); err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	if gotPath != "/v1/search/public" {
		t.Errorf("path = %q, want /v1/search/public", gotPath)
	}
	if gotTitle != "srchq" {
		t.Errorf("title header = %q, want srchq", gotTitle)
	}
}

func TestSearchSingleSiteParamMultiSiteOperators(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var b map[string]any
		if err := json.Unmarshal(raw, &b); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		mu.Lock()
		bodies = append(bodies, b)
		mu.Unlock()
		io.WriteString(w, `{"results":[]}`)
	}))
	defer srv.Close()

	p := New("k")
	p.BaseURL = srv.URL

	if _, err := p.Search(context.Background(), search.Request{Query: "q", Limit: 1, Sites: []string{"go.dev"}}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	first := bodies[0]
	mu.Unlock()
	if first["site"] != "go.dev" {
		t.Errorf("single site: %v", first)
	}
	if _, err := p.Search(context.Background(), search.Request{Query: "q", Limit: 1, Sites: []string{"go.dev", "pkg.go.dev"}}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	second := bodies[1]
	mu.Unlock()
	if second["site"] != nil {
		t.Errorf("multi site should use operators, got %v", second)
	}
	if q, _ := second["query"].(string); !strings.Contains(q, "site:go.dev OR site:pkg.go.dev") {
		t.Errorf("query = %q, want site: operators", q)
	}
}

func TestSearchFilterSupport(t *testing.T) {
	p := New("")
	support := p.FilterSupport()
	if support["lang"] {
		t.Errorf("lang should be unsupported")
	}
	for _, name := range []string{"after", "before", "site", "exclude-site"} {
		if !support[name] {
			t.Errorf("filter %q should be supported", name)
		}
	}
}

func TestSearchReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"error":"Rate limited","message":"per-IP hourly pool exhausted"}`)
	}))
	defer srv.Close()

	p := New("")
	p.BaseURL = srv.URL

	_, err := p.Search(context.Background(), search.Request{Query: "q", Limit: 1})
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("err = %v, want HTTP 429", err)
	}
}
