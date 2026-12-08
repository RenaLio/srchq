package anysearch

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/RenaLio/srchq/internal/search"
)

var _ search.Provider = (*Provider)(nil)

func TestSearchAuthenticationAndMapping(t *testing.T) {
	for _, key := range []string{"", "test-key"} {
		name := "keyless"
		if key != "" {
			name = "keyed"
		}
		t.Run(name, func(t *testing.T) {
			content := "  # Content\n" + strings.Repeat("正文", 300) + "\n "
			snippet := strings.Repeat("摘要", 130)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/v1/search" {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				auth := ""
				if key != "" {
					auth = "Bearer " + key
				}
				if r.Header.Get("Authorization") != auth || (key == "" && len(r.Header.Values("Authorization")) != 0) {
					t.Error("unexpected authorization")
				}
				if r.Header.Get("Content-Type") != "application/json" {
					t.Error("content type")
				}
				var body map[string]any
				if err := json.UnmarshalRead(r.Body, &body); err != nil {
					t.Error(err)
				}
				if len(body) != 4 || body["query"] != "Go docs" || body["max_results"] != float64(10) || body["language"] != "zh-CN" || body["format"] != "markdown" {
					t.Errorf("body = %+v", body)
				}
				json.MarshalWrite(w, map[string]any{"code": 0, "data": map[string]any{"results": []any{map[string]any{"title": "Go", "url": "https://go.dev", "snippet": snippet, "content": content, "published_at": "2026-12-01T08:00:00Z", "native": true}}}})
			}))
			defer srv.Close()
			p := New(key)
			p.BaseURL = srv.URL
			out, err := p.Search(context.Background(), search.Request{Query: "Go docs", Limit: 20, Lang: "zh-CN", After: "2026-01-01", Sites: []string{"go.dev"}, Raw: true})
			if err != nil {
				t.Fatal(err)
			}
			if !p.Configured() || out.Tier != name || len(out.Results) != 1 || len(out.Raw) != 1 {
				t.Fatalf("out=%+v", out)
			}
			r := out.Results[0]
			if r.Content != content || r.Summary != snippet || utf8.RuneCountInString(r.Snippet) != 200 || r.Date != "2026-12-01T08:00:00Z" || r.Score != nil || r.Favicon != "" {
				t.Fatalf("result=%+v", r)
			}
			if !strings.Contains(string(out.Raw[0]), `"native":true`) {
				t.Error("native raw field missing")
			}
		})
	}
}

func TestSearchOptionalFieldsAndRawDisabled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.UnmarshalRead(r.Body, &body)
		if _, ok := body["language"]; ok {
			t.Error("empty language should be omitted")
		}
		if body["max_results"] != float64(3) {
			t.Error("count not forwarded")
		}
		io.WriteString(w, `{"code":0,"data":{"results":[{"title":"","url":"https://example.com","published_at":"3 hours ago"}]}}`)
	}))
	defer srv.Close()
	p := New("")
	p.BaseURL = srv.URL
	out, err := p.Search(context.Background(), search.Request{Query: "q", Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Raw) != 0 || len(out.Results) != 1 || out.Results[0].Date != "" || out.Results[0].Content != "" {
		t.Fatalf("out=%+v", out)
	}
	support := p.FilterSupport()
	if !support["lang"] || support["after"] || support["before"] || support["site"] || support["exclude-site"] {
		t.Fatalf("support=%v", support)
	}
}

func TestSearchFailures(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"quota", 402, `{"code":-1,"message":"quota exhausted"}`, "HTTP 402"},
		{"invalid key", 401, `{"code":-1}`, "HTTP 401"},
		{"limited", 429, `{"code":-1}`, "HTTP 429"},
		{"business error", 200, `{"code":-1,"message":"upstream failed","request_id":"abc"}`, "upstream failed"},
		{"missing code", 200, `{"data":{"results":[]}}`, "unsuccessful response"},
		{"missing data", 200, `{"code":0}`, "unsuccessful response"},
		{"invalid JSON", 200, `not JSON`, "decode response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("X-Request-ID", "abc")
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			p := New("test-key")
			p.BaseURL = srv.URL
			_, err := p.Search(context.Background(), search.Request{Query: "q", Limit: 1})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v", err)
			}
			if calls != 1 {
				t.Errorf("calls=%d; must not retry or fall back to anonymous", calls)
			}
		})
	}
}

func TestAbsoluteDate(t *testing.T) {
	for value, want := range map[string]string{"2026-12-01": "2026-12-01T00:00:00Z", "2026-12-01 08:00:00": "2026-12-01T08:00:00Z", "2026-12-01T08:00:00+08:00": "2026-12-01T08:00:00+08:00", "3 hours ago": "", "": ""} {
		if got := absoluteDate(value); got != want {
			t.Errorf("%s = %s, want %s", value, got, want)
		}
	}
}
