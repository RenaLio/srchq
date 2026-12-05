package deepseek

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func newTestProvider(srvURL string) *Provider {
	p := New("sk_test")
	p.BaseURL = srvURL
	p.MinGap = 0 // no pacing under test
	return p
}

func TestFetchBatchMapsPagesAndErrors(t *testing.T) {
	var gotPath, gotAuth string
	var bodies []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		var b map[string]any
		if err := json.Unmarshal(raw, &b); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		bodies = append(bodies, b)
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"error":{"message":"no readable content","code":"page_not_found","type":"target_error"}}`)
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)

	pages, err := p.Fetch(context.Background(), []string{"https://a.example", "https://b.example"}, 0)
	if err != nil {
		t.Fatalf("Fetch returned error: %v", err)
	}
	if gotPath != "/v1/tools/fetch" {
		t.Errorf("path = %q, want /v1/tools/fetch", gotPath)
	}
	if gotAuth != "Bearer sk_test" {
		t.Errorf("auth = %q", gotAuth)
	}
	if len(bodies) != 2 || bodies[0]["url"] != "https://a.example" {
		t.Errorf("single-URL requests = %v", bodies)
	}
	if len(pages) != 2 {
		t.Fatalf("pages = %d, want 2", len(pages))
	}
	for i, pg := range pages {
		if pg.OK || pg.Error != "page_not_found" {
			t.Errorf("page %d = %+v, want per-URL business failure", i, pg)
		}
		if pg.URL == "" {
			t.Errorf("page %d missing URL", i)
		}
	}
}

func TestFetchMapsPageAndClientTruncation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"title":"Doc","content":"abcdefghij"}`)
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)

	pages, err := p.Fetch(context.Background(), []string{"https://a.example"}, 5)
	if err != nil {
		t.Fatal(err)
	}
	pg := pages[0]
	if !pg.OK || pg.Content != "abcde" || !pg.Truncated || pg.Format != "markdown" || pg.Tier != "keyed" {
		t.Errorf("page = %+v", pg)
	}
}

func TestFetchPacesSameDomain(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"title":"t","content":"c"}`)
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)
	p.MinGap = 60 * time.Millisecond

	start := time.Now()
	if _, err := p.Fetch(context.Background(), []string{"https://a.example/1", "https://a.example/2"}, 0); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 60*time.Millisecond {
		t.Errorf("elapsed = %v, want paced >= MinGap between same-host requests", elapsed)
	}
}

func TestFetchPacesDifferentDomainsIndependently(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"title":"t","content":"c"}`)
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)
	p.MinGap = 60 * time.Millisecond

	start := time.Now()
	if _, err := p.Fetch(context.Background(), []string{"https://a.example/1", "https://b.example/1"}, 0); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed >= 60*time.Millisecond {
		t.Errorf("elapsed = %v, different hosts must not pace each other", elapsed)
	}
}

func TestFetchNotConfiguredWithoutKey(t *testing.T) {
	p := New("")
	if p.Configured() {
		t.Fatal("deepseek is keyed-only; empty key must be unconfigured")
	}
	if p.SupportsPDF() {
		t.Errorf("SupportsPDF = true, want false (PDFs are a separate upstream product)")
	}
	if !p.Metered() {
		t.Errorf("Metered = false, want true (paid per request)")
	}
}
