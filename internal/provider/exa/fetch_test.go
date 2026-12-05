package exa

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchSendsExpectedRequestAndMapsPages(t *testing.T) {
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
		io.WriteString(w, `{"results":[{"url":"https://a.example","title":"A","text":"hello world"},{"url":"https://b.example","title":"B","text":""}]}`)
	}))
	defer srv.Close()

	p := New("test-key")
	p.BaseURL = srv.URL

	pages, err := p.Fetch(context.Background(), []string{"https://a.example", "https://b.example"}, 5)
	if err != nil {
		t.Fatalf("Fetch returned error: %v", err)
	}
	if gotPath != "/contents" {
		t.Errorf("path = %q, want /contents", gotPath)
	}
	if gotKey != "test-key" {
		t.Errorf("x-api-key = %q", gotKey)
	}
	textOpts, ok := gotBody["text"].(map[string]any)
	if !ok || textOpts["maxCharacters"] != float64(5) {
		t.Errorf("text = %v, want maxCharacters=5", gotBody["text"])
	}

	byURL := make(map[string]int, len(pages))
	for i, pg := range pages {
		byURL[pg.URL] = i
	}
	a := pages[byURL["https://a.example"]]
	if !a.OK || a.Content != "hello" || !a.Truncated || a.Format != "text" || a.Title != "A" || a.Tier != "keyed" {
		t.Errorf("page a = %+v", a)
	}
	b := pages[byURL["https://b.example"]]
	if b.OK || b.Error != "empty content" {
		t.Errorf("page b = %+v", b)
	}
}

func TestFetchWithoutLimitSendsTextTrue(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[]}`)
	}))
	defer srv.Close()

	p := New("test-key")
	p.BaseURL = srv.URL
	if _, err := p.Fetch(context.Background(), []string{"https://a.example"}, 0); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotBody["text"] != true {
		t.Errorf("text = %v, want true", gotBody["text"])
	}
}

func TestFetchReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":"invalid api key"}`)
	}))
	defer srv.Close()

	p := New("bad-key")
	p.BaseURL = srv.URL

	_, err := p.Fetch(context.Background(), []string{"https://a.example"}, 0)
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v, want HTTP 401", err)
	}
}
