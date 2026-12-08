package firecrawl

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
	"github.com/RenaLio/srchq/internal/usage"
)

var _ search.Provider = (*Provider)(nil)
var _ fetch.Provider = (*Provider)(nil)
var _ usage.Provider = (*Provider)(nil)

func TestSearchRequestAndMapping(t *testing.T) {
	for _, key := range []string{"", "test-key"} {
		t.Run(key, func(t *testing.T) {
			content := "  # untouched\nbody\n "
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				auth := ""
				if key != "" {
					auth = "Bearer " + key
				}
				if r.Method != "POST" || r.URL.Path != "/v2/search" || r.Header.Get("Authorization") != auth {
					t.Error("request or auth mismatch")
				}
				if key == "" && len(r.Header.Values("Authorization")) != 0 {
					t.Error("keyless must omit header")
				}
				var body map[string]any
				if err := json.UnmarshalRead(r.Body, &body); err != nil {
					t.Fatal(err)
				}
				if body["query"] != "Go docs" || body["limit"] != float64(3) || body["tbs"] != "cdr:1,cd_min:01/02/2026,cd_max:12/01/2026" || body["highlights"] != false {
					t.Errorf("body=%v", body)
				}
				if _, ok := body["scrapeOptions"]; ok {
					t.Error("search must not silently add scraping cost")
				}
				if _, ok := body["excludeDomains"]; ok {
					t.Error("mutually exclusive domain parameters")
				}
				if len(body["includeDomains"].([]any)) != 1 {
					t.Error("missing include domains")
				}
				json.MarshalWrite(w, map[string]any{"success": true, "data": map[string]any{"web": []any{
					map[string]any{"title": "Bad", "url": "https://bad.go.dev"},
					map[string]any{"title": "Go", "url": "https://go.dev/doc", "description": strings.Repeat("摘要", 130), "markdown": content, "metadata": map[string]any{"publishedTime": "2026-11-30T00:00:00Z"}, "native": true},
				}}})
			}))
			defer srv.Close()
			p := New(key)
			p.BaseURL = srv.URL
			out, err := p.Search(context.Background(), search.Request{Query: "Go docs", Limit: 3, Sites: []string{"go.dev"}, ExcludeSites: []string{"bad.go.dev"}, After: "2026-01-02", Before: "2026-12-01", Raw: true})
			if err != nil {
				t.Fatal(err)
			}
			tier := "keyless"
			if key != "" {
				tier = "keyed"
			}
			if out.Tier != tier || len(out.Results) != 1 || len(out.Raw) != 1 {
				t.Fatalf("out=%+v", out)
			}
			if out.Results[0].Content != content || out.Results[0].Date != "2026-11-30T00:00:00Z" || out.Results[0].Snippet != strings.Repeat("摘要", 100) {
				t.Fatalf("result=%+v", out.Results[0])
			}
			if !strings.Contains(string(out.Raw[0]), `"native":true`) {
				t.Error("raw missing")
			}
		})
	}
}

func TestSearchErrorsAndUnsupportedLanguage(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{429, `{"error":"limited"}`, "HTTP 429"},
		{200, `{"success":false,"error":"failed"}`, "failed"},
		{200, `{"success":true}`, "unsuccessful"},
		{200, `broken`, "decode response"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); io.WriteString(w, tc.body) }))
		p := New("")
		p.BaseURL = srv.URL
		_, err := p.Search(context.Background(), search.Request{Query: "q", Limit: 1})
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("err=%v", err)
		}
	}
	p := New("")
	p.BaseURL = "http://127.0.0.1:1"
	_, err := p.Search(context.Background(), search.Request{Query: strings.Repeat("中", 501), Limit: 1})
	if err == nil || !strings.Contains(err.Error(), "1-500") {
		t.Fatalf("err=%v", err)
	}
	if p.FilterSupport()["lang"] {
		t.Error("language not supported by search")
	}
	for _, tc := range []struct{ after, before, want string }{
		{"", "", ""}, {"2026-01-02", "", "cdr:1,cd_min:01/02/2026"}, {"", "2026-12-01", "cdr:1,cd_max:12/01/2026"},
	} {
		if got := freshness(tc.after, tc.before); got != tc.want {
			t.Errorf("freshness=%s", got)
		}
	}
}

func TestFetchPartialFailureAndPDF(t *testing.T) {
	for _, key := range []string{"", "test-key"} {
		t.Run(key, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v2/scrape" {
					t.Error("path")
				}
				auth := ""
				if key != "" {
					auth = "Bearer " + key
				}
				if r.Header.Get("Authorization") != auth {
					t.Error("auth")
				}
				var body map[string]any
				json.UnmarshalRead(r.Body, &body)
				if body["onlyMainContent"] != true || body["formats"].([]any)[0] != "markdown" {
					t.Errorf("body=%v", body)
				}
				if body["url"] == "https://bad.example" {
					w.WriteHeader(422)
					io.WriteString(w, `{"error":"failed"}`)
					return
				}
				io.WriteString(w, `{"success":true,"data":{"markdown":"你好世界","metadata":{"title":"PDF title","statusCode":200,"numPages":2,"totalPages":3}}}`)
			}))
			defer srv.Close()
			p := New(key)
			p.BaseURL = srv.URL
			pages, err := p.Fetch(context.Background(), []string{"https://example.com/doc.pdf", "https://bad.example"}, 2)
			if err != nil {
				t.Fatal(err)
			}
			if !p.SupportsPDF() || !p.Metered() || len(pages) != 2 || !pages[0].OK || pages[0].Content != "你好" || !pages[0].Truncated || pages[0].Format != "markdown" || pages[1].OK || pages[1].Error == "" {
				t.Fatalf("pages=%+v", pages)
			}
		})
	}
}

func TestFetchContentAndErrors(t *testing.T) {
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{"success":true,"data":{"markdown":"  # exact\n ","metadata":{"statusCode":200}}}`, true},
		{`{"success":true,"data":{"markdown":""}}`, false},
		{`{"success":false,"error":"failed"}`, false},
		{`{"success":true,"data":{"markdown":"not found","metadata":{"statusCode":404}}}`, false},
		{`{"success":true,"data":{"markdown":"body","metadata":{"error":"blocked"}}}`, false},
		{`broken`, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, tc.body) }))
		p := New("")
		p.BaseURL = srv.URL
		pg := p.fetchOne(context.Background(), "https://example.com", 0)
		srv.Close()
		if pg.OK != tc.ok || (!tc.ok && pg.Error == "") {
			t.Fatalf("page=%+v", pg)
		}
		if tc.ok && pg.Content != "  # exact\n " {
			t.Fatal("content changed")
		}
	}
}

func TestUsageSnapshot(t *testing.T) {
	p := New("")
	p.BaseURL = "http://127.0.0.1:1"
	snap, err := p.UsageSnapshot(context.Background())
	if err != nil || snap.PlanName != "keyless" || snap.Note == "" {
		t.Fatalf("snap=%+v err=%v", snap, err)
	}
	for _, tc := range []struct {
		status int
		body   string
		ok     bool
	}{
		{200, `{"success":true,"data":{"remainingCredits":1200,"planCredits":1000}}`, true},
		{200, `{"success":true,"data":{"remainingCredits":0}}`, true},
		{200, `{"success":true,"data":{}}`, false},
		{200, `{"success":false,"error":"failed"}`, false},
		{401, `{"error":"invalid key"}`, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/v2/team/credit-usage" || r.Header.Get("Authorization") != "Bearer test-key" {
				t.Error("usage request")
			}
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.body)
		}))
		p := New("test-key")
		p.BaseURL = srv.URL
		snap, err := p.UsageSnapshot(context.Background())
		srv.Close()
		if tc.ok {
			if err != nil || snap.Remaining == nil || snap.Unit != "credits" || snap.Used != nil || snap.Total != nil {
				t.Fatalf("snap=%+v err=%v", snap, err)
			}
		} else if err == nil {
			t.Fatal("expected error")
		}
	}
}
