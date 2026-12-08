package parallel

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RenaLio/srchq/internal/fetch"
	"github.com/RenaLio/srchq/internal/search"
)

var _ search.Provider = (*Provider)(nil)
var _ fetch.Provider = (*Provider)(nil)

func TestSearchRequestMapping(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "parallel-key" || r.URL.Path != "/v1/search" {
			t.Error("request")
		}
		var body map[string]any
		json.UnmarshalRead(r.Body, &body)
		if body["search_queries"].([]any)[0] != "Go docs" || body["mode"] != "fast" {
			t.Errorf("body=%v", body)
		}
		advanced := body["advanced_settings"].(map[string]any)
		if advanced["max_results"] != float64(3) {
			t.Errorf("advanced=%v", advanced)
		}
		policy := advanced["source_policy"].(map[string]any)
		if policy["after_date"] != "2026-01-01" || len(policy["include_domains"].([]any)) != 1 || len(policy["exclude_domains"].([]any)) != 1 {
			t.Errorf("policy=%v", policy)
		}
		io.WriteString(w, `{"results":[{"url":"https://go.dev","title":"Go","publish_date":"2026-12-01","excerpts":["first","second"],"native":true}]}`)
	}))
	defer srv.Close()
	p := New("parallel-key")
	p.BaseURL = srv.URL
	out, err := p.Search(context.Background(), search.Request{Query: "Go docs", Limit: 3, After: "2026-01-01", Sites: []string{"go.dev"}, ExcludeSites: []string{"bad.example"}, Raw: true})
	if err != nil || out.Tier != "keyed" || len(out.Results) != 1 || len(out.Raw) != 1 {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	if out.Results[0].Summary != "first\n\nsecond" || out.Results[0].Date != "2026-12-01T00:00:00Z" || out.Results[0].Content != "" {
		t.Fatalf("result=%+v", out.Results[0])
	}
}

func TestSearchRequiresKeyAndErrors(t *testing.T) {
	p := New("")
	p.BaseURL = "http://127.0.0.1:1"
	if p.Configured() {
		t.Fatal("parallel must be keyed")
	}
	if _, err := p.Search(context.Background(), search.Request{Query: "q"}); err != search.ErrNotConfigured {
		t.Fatalf("err=%v", err)
	}
	for _, status := range []int{401, 422, 500} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			io.WriteString(w, `{"message":"bad"}`)
		}))
		p := New("key")
		p.BaseURL = srv.URL
		_, err := p.Search(context.Background(), search.Request{Query: "q"})
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), "HTTP") {
			t.Fatalf("status=%d err=%v", status, err)
		}
	}
}

func TestExtractBatchAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.UnmarshalRead(r.Body, &body)
		if r.URL.Path != "/v1/extract" || len(body["urls"].([]any)) != 2 || body["advanced_settings"].(map[string]any)["full_content"] != true {
			t.Error("extract request")
		}
		io.WriteString(w, `{"results":[{"url":"https://ok.example","title":"OK","full_content":"full body"}],"errors":[{"url":"https://bad.example","error_type":"fetch_error","http_status_code":404,"content":"missing"}]}`)
	}))
	defer srv.Close()
	p := New("key")
	p.BaseURL = srv.URL
	pages, err := p.Fetch(context.Background(), []string{"https://ok.example", "https://bad.example"}, 4)
	if err != nil || len(pages) != 2 || !pages[0].OK || pages[0].Content != "full" || !pages[0].Truncated || pages[1].OK || !strings.Contains(pages[1].Error, "fetch_error") {
		t.Fatalf("pages=%+v err=%v", pages, err)
	}
	if !p.SupportsPDF() || !p.Metered() {
		t.Fatal("capabilities")
	}
}

func TestExtractRequestFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500); io.WriteString(w, `bad`) }))
	defer srv.Close()
	p := New("key")
	p.BaseURL = srv.URL
	pages, err := p.Fetch(context.Background(), []string{"https://example.com"}, 0)
	if err != nil || len(pages) != 1 || pages[0].OK || !strings.Contains(pages[0].Error, "HTTP 500") {
		t.Fatalf("pages=%+v err=%v", pages, err)
	}
}

func TestExtractChunkingAndOriginalContent(t *testing.T) {
	var sizes []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req extractRequest
		if err := json.UnmarshalRead(r.Body, &req); err != nil {
			t.Error(err)
			return
		}
		sizes = append(sizes, len(req.URLs))
		results := make([]map[string]string, 0, len(req.URLs))
		for i := len(req.URLs) - 1; i >= 0; i-- {
			results = append(results, map[string]string{"url": req.URLs[i], "full_content": "  # original\nbody\n "})
		}
		if err := json.MarshalWrite(w, map[string]any{"results": results, "errors": []any{}}); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	urls := make([]string, 21)
	for i := range urls {
		urls[i] = "https://example.com/" + strings.Repeat("x", i+1)
	}
	p := New("key")
	p.BaseURL = srv.URL
	pages, err := p.Fetch(context.Background(), urls, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(sizes) != 2 || sizes[0] != 20 || sizes[1] != 1 {
		t.Fatalf("batches=%v", sizes)
	}
	for i, page := range pages {
		if !page.OK || page.URL != urls[i] || page.Content != "  # original\nbody\n " || page.Truncated {
			t.Fatalf("page=%+v", page)
		}
	}
}

func TestExtractMissingContentAndUnreturnedURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"results":[{"url":"https://example.com/a","excerpts":["not full content"]}],"errors":[]}`)
	}))
	defer srv.Close()
	p := New("key")
	p.BaseURL = srv.URL
	pages, err := p.Fetch(context.Background(), []string{"https://example.com/a", "https://example.com/b"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if pages[0].OK || !strings.Contains(pages[0].Error, "full_content") || pages[1].OK || !strings.Contains(pages[1].Error, "not returned") {
		t.Fatalf("pages=%+v", pages)
	}
}
