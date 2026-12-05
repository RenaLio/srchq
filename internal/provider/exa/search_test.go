package exa

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RenaLio/srchq/internal/search"
)

func TestSearchSendsExpectedRequestAndMapsResults(t *testing.T) {
	var gotKey, gotPath string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-api-key")
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"title":"Hono","url":"https://hono.dev","publishedDate":"2026-11-30T12:00:00.000Z","highlights":["routing","middleware"],"summary":"Hono is a small web framework"}]}`)
	}))
	defer srv.Close()

	p := New("test-key")
	p.BaseURL = srv.URL

	out, err := p.Search(context.Background(), search.Request{Query: "hono", Limit: 5})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	if gotPath != "/search" {
		t.Errorf("path = %q, want /search", gotPath)
	}
	if gotKey != "test-key" {
		t.Errorf("x-api-key = %q, want test-key", gotKey)
	}
	if gotBody["numResults"] != float64(5) {
		t.Errorf("numResults = %v, want 5", gotBody["numResults"])
	}
	contents, ok := gotBody["contents"].(map[string]any)
	if !ok {
		t.Fatalf("contents missing")
	}
	if contents["highlights"] != true {
		t.Errorf("contents = %v, want highlights=true", gotBody["contents"])
	}
	summary, ok := contents["summary"].(map[string]any)
	if !ok || len(summary) != 0 {
		t.Errorf("contents.summary = %v, want an empty object (default summary)", contents["summary"])
	}
	results := out.Results
	if len(results) != 1 {
		t.Fatalf("results = %d, want 1", len(results))
	}
	got := results[0]
	if got.Snippet != "routing middleware" {
		t.Errorf("snippet = %q", got.Snippet)
	}
	if got.Summary != "Hono is a small web framework" {
		t.Errorf("summary = %q", got.Summary)
	}
	if got.Date != "2026-11-30T12:00:00Z" {
		t.Errorf("date = %q, want 2026-11-30T12:00:00Z", got.Date)
	}
}

func TestSearchDateWindowCoversWholeDays(t *testing.T) {
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		io.WriteString(w, `{"results":[]}`)
	}))
	defer srv.Close()

	p := New("test-key")
	p.BaseURL = srv.URL

	if _, err := p.Search(context.Background(), search.Request{Query: "q", Limit: 1, After: "2024-01-01", Before: "2025-06-30"}); err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	// The spec requires ISO 8601 date-time; the window must cover the whole end day.
	if gotBody["startPublishedDate"] != "2024-01-01T00:00:00Z" {
		t.Errorf("startPublishedDate = %v", gotBody["startPublishedDate"])
	}
	if gotBody["endPublishedDate"] != "2025-06-30T23:59:59Z" {
		t.Errorf("endPublishedDate = %v", gotBody["endPublishedDate"])
	}
}

func TestSearchKeylessMCP(t *testing.T) {
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		payload := `{"result":{"content":[{"type":"text","text":"{\"results\":[{\"title\":\"Hono\",\"url\":\"https://hono.dev\",\"publishedDate\":\"2026-11-30T12:00:00.000Z\",\"highlights\":[\"routing\",\"middleware\"],\"score\":0.9},{\"title\":\"no url here\"}]}"}]}}`
		io.WriteString(w, "event: message\ndata: "+payload+"\n\n")
	}))
	defer srv.Close()

	p := New("") // keyless
	p.MCPURL = srv.URL

	req := search.Request{
		Query: "hono", Limit: 5,
		After: "2024-01-01", Before: "2025-06-30",
		Sites: []string{"hono.dev"}, ExcludeSites: []string{"example.com"},
		Raw: true,
	}
	out, err := p.Search(context.Background(), req)
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	params, ok := gotBody["params"].(map[string]any)
	if !ok || params["name"] != "web_search_advanced_exa" {
		t.Errorf("params = %v, want tool web_search_advanced_exa", gotBody["params"])
	}
	args, ok := params["arguments"].(map[string]any)
	if !ok {
		t.Fatalf("arguments missing")
	}
	if args["query"] != "hono" || args["numResults"] != float64(5) || args["enableHighlights"] != true {
		t.Errorf("arguments = %v", args)
	}
	if args["startPublishedDate"] != "2024-01-01" || args["endPublishedDate"] != "2025-06-30" {
		t.Errorf("date args = %v", args)
	}
	if args["includeDomains"] == nil || args["excludeDomains"] == nil {
		t.Errorf("domain args = %v", args)
	}
	if out.Tier != "keyless" {
		t.Errorf("tier = %q, want keyless", out.Tier)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want 2", len(out.Results))
	}
	got := out.Results[0]
	if got.Title != "Hono" || got.URL != "https://hono.dev" {
		t.Errorf("unexpected result: %+v", got)
	}
	if got.Snippet != "routing middleware" {
		t.Errorf("snippet = %q", got.Snippet)
	}
	if got.Date != "2026-11-30T12:00:00Z" {
		t.Errorf("date = %q, want 2026-11-30T12:00:00Z", got.Date)
	}
	if got.Score == nil || *got.Score != 0.9 {
		t.Errorf("score = %v, want 0.9", got.Score)
	}
	if out.Results[1].Title != "no url here" {
		t.Errorf("URL-less entry should still map: %+v", out.Results[1])
	}
	if len(out.Raw) != 2 {
		t.Fatalf("raw = %d entries, want 2", len(out.Raw))
	}
	if !strings.Contains(string(out.Raw[0]), `"highlights"`) {
		t.Errorf("raw[0] = %s, want the provider-native result JSON", out.Raw[0])
	}
}

// The keyless MCP channel supports the same domain and date filters as the
// REST API, so unsupported must stay empty even without a key.
func TestKeylessFilterSupport(t *testing.T) {
	p := New("")
	support := p.FilterSupport()
	for _, name := range []string{"after", "before", "site", "exclude-site"} {
		if !support[name] {
			t.Errorf("filter %q should be supported keyless", name)
		}
	}
	if support["lang"] {
		t.Errorf("lang should be unsupported")
	}
}

func TestSearchReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":"invalid api key"}`)
	}))
	defer srv.Close()

	p := New("bad-key")
	p.BaseURL = srv.URL

	_, err := p.Search(context.Background(), search.Request{Query: "q", Limit: 1})
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v, want HTTP 401", err)
	}
}
