package exa

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"

	"srchq/internal/search"
	"strings"
	"testing"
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
	results := out.Results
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
	if !ok || contents["highlights"] != true {
		t.Errorf("contents = %v, want highlights=true", gotBody["contents"])
	}
	if !ok || contents["summary"] != true {
		t.Errorf("contents = %v, want summary=true", gotBody["contents"])
	}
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
