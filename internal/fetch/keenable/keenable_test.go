package keenable

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchKeylessBatch(t *testing.T) {
	var gotPath, gotTitle string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotTitle = r.Header.Get("X-Keenable-Title")
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		io.WriteString(w, `{"results":[
			{"url":"https://a.example/final","title":"A","content":"a body","truncated":true,"total_chars":900},
			{"url":"https://b.example","error":{"status":404,"code":"page_not_found","message":"missing"}},
			{"url":"https://c.example","title":"C","content":"c body"}
		]}`)
	}))
	defer srv.Close()

	p := New("") // keyless
	p.BaseURL = srv.URL

	pages, err := p.Fetch(context.Background(), []string{"https://a.example", "https://b.example", "https://c.example"}, 0)
	if err != nil {
		t.Fatalf("Fetch returned error: %v", err)
	}
	if gotPath != "/v1/fetch/public" {
		t.Errorf("path = %q, want /v1/fetch/public", gotPath)
	}
	if gotTitle != "srchq" {
		t.Errorf("title header = %q, want srchq", gotTitle)
	}
	if len(pages) != 3 {
		t.Fatalf("pages = %d, want 3", len(pages))
	}

	a := pages[0]
	if !a.OK || a.Content != "a body" || !a.Truncated || a.Format != "markdown" || a.Tier != "keyless" {
		t.Errorf("page a = %+v", a)
	}
	// Page URL must stay the sent URL for engine matching.
	if a.URL != "https://a.example" {
		t.Errorf("page a URL = %q, want the sent URL", a.URL)
	}
	b := pages[1]
	if b.OK || b.Error != "page_not_found" {
		t.Errorf("page b = %+v", b)
	}
	c := pages[2]
	if !c.OK || c.Content != "c body" {
		t.Errorf("page c = %+v", c)
	}
}

func TestFetchKeyedSendsKeyAndMaxChars(t *testing.T) {
	var gotKey string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("X-API-Key")
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		io.WriteString(w, `{"results":[{"url":"https://a.example","content":"x"}]}`)
	}))
	defer srv.Close()

	p := New("keen_test")
	p.BaseURL = srv.URL

	if _, err := p.Fetch(context.Background(), []string{"https://a.example"}, 4000); err != nil {
		t.Fatalf("Fetch returned error: %v", err)
	}
	if gotKey != "keen_test" {
		t.Errorf("key header = %q", gotKey)
	}
	content, ok := gotBody["content"].(map[string]any)
	if !ok || content["max_chars"] != float64(4000) {
		t.Errorf("content = %v, want max_chars=4000", gotBody["content"])
	}
}

func TestFetchNoMaxCharsOmitsContent(t *testing.T) {
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		io.WriteString(w, `{"results":[{"url":"https://a.example","content":"x","truncated":false}]}`)
	}))
	defer srv.Close()

	p := New("k")
	p.BaseURL = srv.URL

	pages, err := p.Fetch(context.Background(), []string{"https://a.example"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if gotBody["content"] != nil {
		t.Errorf("content = %v, want omitted", gotBody["content"])
	}
	if pages[0].Truncated {
		t.Errorf("truncated = true, want false")
	}
}

func TestFetchSupportsPDFDefaultTrue(t *testing.T) {
	p := New("")
	if !p.SupportsPDF() {
		t.Errorf("SupportsPDF = false, want true (upstream extracts PDFs as markdown)")
	}
}

func TestFetchReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"error":"Rate limited","message":"hourly pool exhausted"}`)
	}))
	defer srv.Close()

	p := New("")
	p.BaseURL = srv.URL

	_, err := p.Fetch(context.Background(), []string{"https://a.example"}, 0)
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("err = %v, want HTTP 429", err)
	}
}
