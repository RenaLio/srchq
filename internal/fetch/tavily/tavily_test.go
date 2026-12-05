package tavily

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestFetchSendsExpectedRequestAndMapsPages(t *testing.T) {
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
		io.WriteString(w, `{"results":[{"url":"https://a.example","raw_content":"hello world"}],"failed_results":[{"url":"https://b.example","error":"403 Forbidden"}]}`)
	}))
	defer srv.Close()

	p := New("test-key")
	p.BaseURL = srv.URL

	pages, err := p.Fetch(context.Background(), []string{"https://a.example", "https://b.example"}, 5)
	if err != nil {
		t.Fatalf("Fetch returned error: %v", err)
	}
	if gotPath != "/extract" {
		t.Errorf("path = %q, want /extract", gotPath)
	}
	if gotAuth != "Bearer test-key" {
		t.Errorf("authorization = %q", gotAuth)
	}
	if gotBody["format"] != "markdown" {
		t.Errorf("format = %v", gotBody["format"])
	}
	if urls, ok := gotBody["urls"].([]any); !ok || len(urls) != 2 {
		t.Errorf("urls = %v", gotBody["urls"])
	}

	byURL := make(map[string]int, len(pages))
	for i, pg := range pages {
		byURL[pg.URL] = i
	}
	a := pages[byURL["https://a.example"]]
	if !a.OK || a.Content != "hello" || !a.Truncated || a.Format != "markdown" || a.Tier != "keyed_basic" {
		t.Errorf("page a = %+v", a)
	}
	b := pages[byURL["https://b.example"]]
	if b.OK || b.Error != "403 Forbidden" {
		t.Errorf("page b = %+v", b)
	}
}

func TestFetchUsesConfiguredExtractDepth(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"url":"https://a.example","raw_content":"hello"}]}`)
	}))
	defer srv.Close()

	p := New("test-key")
	p.BaseURL = srv.URL
	p.ExtractDepth = "advanced"

	pages, err := p.Fetch(context.Background(), []string{"https://a.example"}, 0)
	if err != nil {
		t.Fatalf("Fetch returned error: %v", err)
	}
	if gotBody["extract_depth"] != "advanced" {
		t.Errorf("extract_depth = %v, want advanced", gotBody["extract_depth"])
	}
	if pages[0].Tier != "keyed_advanced" {
		t.Errorf("tier = %q, want keyed_advanced", pages[0].Tier)
	}
}

func TestFetchReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"detail":"bad key"}`)
	}))
	defer srv.Close()

	p := New("bad-key")
	p.BaseURL = srv.URL

	_, err := p.Fetch(context.Background(), []string{"https://a.example"}, 0)
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v, want HTTP 401", err)
	}
}

func TestFetchChunksWhenOverLimit(t *testing.T) {
	var mu sync.Mutex
	var calls int
	var seen []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			URLs []string `json:"urls"`
		}
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &body)
		mu.Lock()
		calls++
		seen = append(seen, body.URLs...)
		mu.Unlock()

		var results []map[string]string
		for _, u := range body.URLs {
			results = append(results, map[string]string{"url": u, "raw_content": "content " + u})
		}
		w.Header().Set("Content-Type", "application/json")
		data, _ := json.Marshal(map[string]any{"results": results})
		w.Write(data)
	}))
	defer srv.Close()

	p := New("test-key")
	p.BaseURL = srv.URL

	var urls []string
	for i := 0; i < 25; i++ {
		urls = append(urls, fmt.Sprintf("https://example.com/%d", i))
	}

	pages, err := p.Fetch(context.Background(), urls, 0)
	if err != nil {
		t.Fatalf("Fetch returned error: %v", err)
	}
	mu.Lock()
	gotCalls, gotSeen := calls, append([]string(nil), seen...)
	mu.Unlock()
	if gotCalls != 2 {
		t.Errorf("calls = %d, want 2 (chunks of 20 + 5)", gotCalls)
	}
	if len(pages) != 25 {
		t.Errorf("pages = %d, want 25", len(pages))
	}
	if len(gotSeen) != 25 {
		t.Errorf("requested urls = %d, want 25", len(gotSeen))
	}
}

func TestFetchKeylessSendsAccessModeHeader(t *testing.T) {
	var gotAuth, gotMode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotMode = r.Header.Get("X-Tavily-Access-Mode")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"url":"https://a.example","raw_content":"hello"}]}`)
	}))
	defer srv.Close()

	p := New("")
	p.BaseURL = srv.URL
	if !p.Configured() {
		t.Fatal("tavily must be configured even without a key (keyless extract)")
	}

	pages, err := p.Fetch(context.Background(), []string{"https://a.example"}, 0)
	if err != nil {
		t.Fatalf("Fetch returned error: %v", err)
	}
	if gotAuth != "" {
		t.Errorf("authorization = %q, want empty for keyless request", gotAuth)
	}
	if gotMode != "keyless" {
		t.Errorf("x-tavily-access-mode = %q, want keyless", gotMode)
	}
	if len(pages) != 1 || !pages[0].OK {
		t.Fatalf("pages = %+v", pages)
	}
}
