package searxng

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RenaLio/srchq/internal/search"
)

var _ search.Provider = (*Provider)(nil)

func TestSearchRequestFilteringAndMapping(t *testing.T) {
	content := strings.Repeat("摘要", 150)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/instance/search" {
			t.Errorf("request=%s %s", r.Method, r.URL.Path)
		}
		want := map[string]string{"q": "Go language", "format": "json", "categories": "general", "pageno": "1", "language": "zh-CN"}
		for key, value := range want {
			if r.URL.Query().Get(key) != value {
				t.Errorf("query=%s", r.URL.RawQuery)
			}
		}
		if len(r.URL.Query()) != len(want) || r.Header.Get("Authorization") != "" {
			t.Error("unexpected parameters or authorization")
		}
		json.MarshalWrite(w, map[string]any{"results": []any{
			map[string]any{"title": "Wrong", "url": "https://notgo.dev/path"},
			map[string]any{"title": "Excluded", "url": "https://bad.go.dev/path"},
			map[string]any{"title": "Go", "url": "https://go.dev/doc/", "content": content, "score": 2.5, "publishedDate": "2026-12-01T08:00:00", "engines": []string{"google", "bing"}},
			map[string]any{"title": "Extra", "url": "https://blog.go.dev/"},
		}, "unresponsive_engines": [][]string{{"duckduckgo", "timeout"}}})
	}))
	defer srv.Close()
	p := New(srv.URL + "/instance/")
	out, err := p.Search(context.Background(), search.Request{Query: "Go language", Lang: "zh-CN", Limit: 1, After: "2026-01-01", Sites: []string{"GO.DEV"}, ExcludeSites: []string{"bad.go.dev"}, Raw: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Results) != 1 || len(out.Raw) != 1 || out.Tier != "keyless" {
		t.Fatalf("out=%+v", out)
	}
	r := out.Results[0]
	if r.Title != "Go" || r.URL != "https://go.dev/doc/" || r.Content != "" || r.Summary != content || r.Snippet != search.Truncate(content, 200) || r.Score == nil || *r.Score != 2.5 || r.Date != "2026-12-01T08:00:00Z" {
		t.Errorf("result=%+v", r)
	}
	if !strings.Contains(string(out.Raw[0]), `"engines"`) {
		t.Error("raw metadata missing")
	}
}

func TestSearchOptionalAndEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("language") {
			t.Error("empty language must be omitted")
		}
		io.WriteString(w, `{"results":[]}`)
	}))
	defer srv.Close()
	p := New(srv.URL)
	out, err := p.Search(context.Background(), search.Request{Query: "Go", Limit: 10})
	if err != nil || len(out.Results) != 0 || len(out.Raw) != 0 {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestSearchErrors(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"disabled JSON", 403, "Forbidden", "JSON output may be disabled"},
		{"rate limit", 429, "Too many requests", "HTTP 429"},
		{"HTML challenge", 200, "<html>challenge</html>", "decode JSON"},
		{"JSON error", 200, `{"error":"invalid language"}`, "invalid language"},
		{"missing results", 200, `{}`, "missing results"},
		{"null results", 200, `{"results":null}`, "missing results"},
		{"engine failures", 200, `{"results":[],"unresponsive_engines":[["google","timeout"]]}`, "upstream engines failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); io.WriteString(w, tc.body) }))
			defer srv.Close()
			p := New(srv.URL)
			if _, err := p.Search(context.Background(), search.Request{Query: "Go", Limit: 5}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestConfigurationAndFilterSupport(t *testing.T) {
	p := New("")
	if p.Configured() {
		t.Fatal("empty base URL must not be configured")
	}
	if _, err := p.Search(context.Background(), search.Request{Query: "Go"}); !errors.Is(err, search.ErrNotConfigured) {
		t.Fatalf("err=%v", err)
	}
	for _, base := range []string{"not-a-url", "ftp://example.com", "https://example.com?a=b", "https://example.com/#fragment", "https://user:pass@example.com"} {
		p = New(base)
		if _, err := p.Search(context.Background(), search.Request{Query: "Go"}); err == nil {
			t.Errorf("invalid base accepted: %s", base)
		}
	}
	support := p.FilterSupport()
	if !support["lang"] || !support["site"] || !support["exclude-site"] || support["after"] || support["before"] {
		t.Errorf("support=%v", support)
	}
}

func TestSiteMatching(t *testing.T) {
	for _, tc := range []struct {
		url              string
		include, exclude []string
		want             bool
	}{
		{"https://go.dev", []string{"go.dev"}, nil, true},
		{"https://blog.go.dev", []string{"go.dev"}, nil, true},
		{"https://notgo.dev", []string{"go.dev"}, nil, false},
		{"https://go.dev.attacker.example", []string{"go.dev"}, nil, false},
		{"https://go.dev", []string{"other.dev", "go.dev"}, nil, true},
		{"https://blog.go.dev", nil, []string{"go.dev"}, false},
		{"https://go.dev", []string{"go.dev"}, []string{"go.dev"}, false},
		{"javascript:alert(1)", nil, nil, false},
	} {
		if got := matchesSites(tc.url, tc.include, tc.exclude); got != tc.want {
			t.Errorf("%s=%v want %v", tc.url, got, tc.want)
		}
	}
}
