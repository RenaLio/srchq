package brave

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/RenaLio/srchq/internal/search"
)

var _ search.Provider = (*Provider)(nil)

func TestSearchRequestAndResults(t *testing.T) {
	description := strings.Repeat("内容", 120)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/res/v1/web/search" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Subscription-Token") != "test-key" || r.Header.Get("Accept") != "application/json" {
			t.Error("missing authentication or accept header")
		}
		want := map[string]string{
			"q":     "Go (site:go.dev OR site:golang.org) -site:spam.example",
			"count": "5", "search_lang": "zh-hans", "freshness": "2026-01-01to2026-12-01",
			"result_filter": "web", "extra_snippets": "true", "text_decorations": "false", "operators_fallback": "false",
		}
		for key, value := range want {
			if got := r.URL.Query().Get(key); got != value {
				t.Errorf("%s = %q, want %q", key, got, value)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		body := `{"web":{"results":[{"title":"Go","url":"https://go.dev","description":` + string(mustJSON(t, description)) + `,"extra_snippets":["extra context"],"page_age":"2026-11-30","meta_url":{"favicon":"https://go.dev/favicon.ico"},"custom":"native"}]}}`
		io.WriteString(w, body)
	}))
	defer srv.Close()
	p := New("test-key")
	p.BaseURL = srv.URL
	out, err := p.Search(context.Background(), search.Request{
		Query: "Go", Limit: 5, Lang: "zh", After: "2026-01-01", Before: "2026-12-01",
		Sites: []string{"go.dev", "golang.org"}, ExcludeSites: []string{"spam.example"}, Raw: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Tier != "keyed" || len(out.Results) != 1 || len(out.Raw) != 1 {
		t.Fatalf("output = %+v", out)
	}
	r := out.Results[0]
	if r.Title != "Go" || r.URL != "https://go.dev" || r.Favicon != "https://go.dev/favicon.ico" || r.Date != "2026-11-30T00:00:00Z" {
		t.Errorf("result = %+v", r)
	}
	if utf8.RuneCountInString(r.Snippet) != search.SnippetMaxChars || r.Summary != description+"\nextra context" || r.Content != "" || r.Score != nil {
		t.Errorf("text mapping = %+v", r)
	}
	if !strings.Contains(string(out.Raw[0]), `"custom":"native"`) {
		t.Errorf("raw = %s", out.Raw[0])
	}
}

func mustJSON(t *testing.T, value string) []byte {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSearchRawDisabledAndOptionalFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("freshness") || r.URL.Query().Has("search_lang") || r.URL.Query().Get("q") != "Go" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		io.WriteString(w, `{"web":{"results":[{"title":"Go","url":"https://go.dev"}]}}`)
	}))
	defer srv.Close()
	p := New("test-key")
	p.BaseURL = srv.URL
	out, err := p.Search(context.Background(), search.Request{Query: "Go", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Raw) != 0 || len(out.Results) != 1 || out.Results[0].Favicon != "" || out.Results[0].Date != "" {
		t.Fatalf("output = %+v", out)
	}
}

func TestSearchErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"unauthorized", 422, `{"error":{"code":"SUBSCRIPTION_TOKEN_INVALID"}}`, "SUBSCRIPTION_TOKEN_INVALID"},
		{"rate limit", 429, `{"error":{"code":"RATE_LIMITED"}}`, "RATE_LIMITED"},
		{"quota", 429, `{"error":{"code":"QUOTA_LIMITED"}}`, "QUOTA_LIMITED"},
		{"invalid JSON", 200, "not JSON", "decode response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			p := New("test-key")
			p.BaseURL = srv.URL
			if _, err := p.Search(context.Background(), search.Request{Query: "Go", Limit: 1}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %s", err, tc.want)
			}
		})
	}
}

func TestSearchValidationDoesNotSendRequests(t *testing.T) {
	p := New("")
	p.BaseURL = "http://127.0.0.1:1"
	if p.Configured() {
		t.Fatal("provider without key must not be configured")
	}
	if _, err := p.Search(context.Background(), search.Request{Query: "Go", Limit: 1}); !errors.Is(err, search.ErrNotConfigured) {
		t.Fatalf("err = %v", err)
	}
	p.APIKey = "test-key"
	for _, query := range []string{"", "   ", strings.Repeat("中", 601), strings.Repeat("Go ", 76)} {
		if _, err := p.Search(context.Background(), search.Request{Query: query, Limit: 1}); err == nil || !strings.Contains(err.Error(), "query must") {
			t.Fatalf("err = %v, want query validation error", err)
		}
	}
}

func TestFreshnessAndLanguage(t *testing.T) {
	for _, tc := range []struct{ after, before, want string }{
		{"2026-01-01", "2026-02-01", "2026-01-01to2026-02-01"},
		{"2026-01-01", "", "2026-01-01to" + time.Now().UTC().Format("2006-01-02")},
		{"", "2026-02-01", "1970-01-01to2026-02-01"},
	} {
		if got := freshness(tc.after, tc.before); got != tc.want {
			t.Errorf("freshness = %q, want %q", got, tc.want)
		}
	}
	for input, want := range map[string]string{"zh": "zh-hans", "zh-TW": "zh-hant", "en": "en", "pt": "pt-pt", "no": "nb"} {
		if got := searchLanguage(input); got != want {
			t.Errorf("language %s = %s, want %s", input, got, want)
		}
	}
}
