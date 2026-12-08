package anysearch

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/RenaLio/srchq/internal/fetch"
)

var _ fetch.Provider = (*Provider)(nil)

func TestFetchAuthenticationAndPartialFailure(t *testing.T) {
	for _, key := range []string{"", "test-key"} {
		t.Run(key, func(t *testing.T) {
			content := "  # original\nbody\n "
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/v1/extract" {
					t.Errorf("request=%s %s", r.Method, r.URL.Path)
				}
				auth := ""
				if key != "" {
					auth = "Bearer " + key
				}
				if r.Header.Get("Authorization") != auth || (key == "" && len(r.Header.Values("Authorization")) != 0) {
					t.Error("authentication mismatch")
				}
				var body map[string]string
				if err := json.UnmarshalRead(r.Body, &body); err != nil {
					t.Error(err)
				}
				if len(body) != 1 {
					t.Errorf("body=%v", body)
				}
				if body["url"] == "https://bad.example" {
					w.WriteHeader(422)
					io.WriteString(w, `{"code":-1,"message":"Extraction failed","error_code":"extract_failed"}`)
					return
				}
				json.MarshalWrite(w, map[string]any{"code": 0, "data": map[string]any{"url": "https://different.example", "title": "Title", "content": content}})
			}))
			defer srv.Close()
			p := New(key)
			p.BaseURL = srv.URL
			urls := []string{"https://ok.example", "https://bad.example"}
			pages, err := p.Fetch(context.Background(), urls, 0)
			if err != nil {
				t.Fatal(err)
			}
			if len(pages) != 2 || pages[0].URL != urls[0] || !pages[0].OK || pages[0].Content != content || pages[0].Format != "text" || pages[0].Truncated {
				t.Fatalf("pages=%+v", pages)
			}
			if pages[1].URL != urls[1] || pages[1].OK || !strings.Contains(pages[1].Error, "extract_failed") {
				t.Fatalf("failed=%+v", pages[1])
			}
			tier := "keyless"
			if key != "" {
				tier = "keyed"
			}
			if pages[0].Tier != tier || p.SupportsPDF() || !p.Metered() {
				t.Fatal("tier or capabilities mismatch")
			}
		})
	}
}

func TestExtractTruncationAndFailures(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		max        int
		want       string
		truncated  bool
	}{
		{"local truncation", `{"code":0,"data":{"content":"你好世界"}}`, 2, "你好", true},
		{"upstream marker", `{"code":0,"data":{"content":"body...(content truncated)"}}`, 0, "body...(content truncated)", true},
		{"upstream limit", `{"code":0,"data":{"content":"` + strings.Repeat("中", 50000) + `"}}`, 0, strings.Repeat("中", 50000), true},
		{"empty", `{"code":0,"data":{"content":" "}}`, 0, "", false},
		{"business error", `{"code":-1,"message":"failed"}`, 0, "", false},
		{"missing code", `{"data":{"content":"body"}}`, 0, "", false},
		{"malformed", `not JSON`, 0, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, tc.body) }))
			defer srv.Close()
			p := New("")
			p.BaseURL = srv.URL
			pg := p.extract(context.Background(), "https://example.com", tc.max)
			if tc.want == "" {
				if pg.OK || pg.Error == "" {
					t.Fatalf("page=%+v", pg)
				}
				return
			}
			if !pg.OK || pg.Content != tc.want || pg.Truncated != tc.truncated {
				t.Fatalf("ok=%v chars=%d truncated=%v error=%s", pg.OK, len(pg.Content), pg.Truncated, pg.Error)
			}
		})
	}
}

func TestFetchCancellationAndPacing(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"code":0,"data":{"content":"ok"}}`)
	}))
	defer srv.Close()
	p := New("")
	p.BaseURL = srv.URL
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	urls := []string{"https://a.example", "https://b.example", "https://c.example"}
	pages, err := p.Fetch(ctx, urls, 0)
	if err != nil || len(pages) != len(urls) || calls.Load() != 0 {
		t.Fatalf("err=%v calls=%d", err, calls.Load())
	}
	for i, pg := range pages {
		if pg.URL != urls[i] || pg.OK || pg.Error == "" {
			t.Fatalf("page=%+v", pg)
		}
	}
	start := time.Now()
	pages, err = p.Fetch(context.Background(), urls, 0)
	if err != nil || calls.Load() != 3 || time.Since(start) < 3*fetchRequestInterval {
		t.Fatal("fetch pacing missing")
	}
	for _, pg := range pages {
		if !pg.OK {
			t.Fatalf("page=%+v", pg)
		}
	}
}
