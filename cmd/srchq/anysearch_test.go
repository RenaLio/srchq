package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RenaLio/srchq/internal/config"
	"github.com/RenaLio/srchq/internal/fetch"
	"github.com/RenaLio/srchq/internal/search"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func anysearchMock(t *testing.T, auth string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/search" || r.Header.Get("Authorization") != auth {
			t.Error("unexpected AnySearch path or authentication")
		}
		io.WriteString(w, `{"code":0,"data":{"results":[{"title":"AnySearch result","url":"https://go.dev","snippet":"short summary","content":"# Full content","published_at":"2026-12-01T08:00:00Z","native":true}]}}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAnySearchCLI(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		args                 []string
		key, env, auth, tier string
	}{
		{"anonymous", []string{"-p", "anysearch"}, "", "", "", "keyless"},
		{"config", []string{"-p", "anysearch"}, "file-key", "", "Bearer file-key", "keyed"},
		{"environment", []string{"-p", "anysearch"}, "file-key", "env-key", "Bearer env-key", "keyed"},
		{"aggregate", []string{"--aggregate", "anysearch"}, "", "", "", "keyless"},
		{"count", []string{"--aggregate", "1"}, "", "", "", "keyless"},
		{"fallback", nil, "", "", "", "keyless"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := anysearchMock(t, tc.auth)
			writeConfig(t, `[defaults]
search_order = ["anysearch"]
[providers.anysearch]
key = "`+tc.key+`"
base_url = "`+srv.URL+`"
`)
			t.Setenv("ANYSEARCH_API_KEY", tc.env)
			args := append([]string{"search", "Go docs", "--json", "--raw", "--after", "2026-01-01", "--site", "go.dev"}, tc.args...)
			var stdout, stderr bytes.Buffer
			if code := execute(args, &stdout, &stderr); code != 0 {
				t.Fatalf("exit=%d stderr=%s", code, stderr.String())
			}
			var resp search.Response
			if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}
			if len(resp.Providers) != 1 {
				t.Fatalf("providers=%+v", resp.Providers)
			}
			p := resp.Providers[0]
			if p.Name != "anysearch" || !p.OK || p.Tier != tc.tier || len(p.Results) != 1 || p.Results[0].Content != "# Full content" || len(p.RawResults) != 1 {
				t.Fatalf("provider=%+v", p)
			}
			if strings.Join(p.Unsupported, ",") != "after,site" {
				t.Errorf("unsupported=%v", p.Unsupported)
			}
			stdout.Reset()
			stderr.Reset()
			if code := execute([]string{"status", "--json"}, &stdout, &stderr); code != 0 {
				t.Fatalf("status exit=%d", code)
			}
			var status statusOutput
			if err := json.Unmarshal(stdout.Bytes(), &status); err != nil {
				t.Fatal(err)
			}
			found := 0
			for _, p := range status.Providers {
				if p.Name == "anysearch" {
					found++
					wantFrom := ""
					if tc.key != "" {
						wantFrom = "config"
					}
					if tc.env != "" {
						wantFrom = "env"
					}
					if (p.Surface != "search" && p.Surface != "fetch") || p.Tier != tc.tier || p.KeyFrom != wantFrom {
						t.Errorf("status=%+v", p)
					}
				}
			}
			if found != 2 || strings.Contains(stdout.String(), "file-key") || strings.Contains(stdout.String(), "env-key") {
				t.Fatal("missing search/fetch status or secret leaked")
			}
		})
	}
}

func TestMCPAnySearch(t *testing.T) {
	srv := anysearchMock(t, "")
	cfg := config.DefaultConfig()
	cfg.Defaults.SearchOrder = []string{"anysearch"}
	cfg.Providers.AnySearch.BaseURL = srv.URL
	cs := connectMCP(t, cfg)
	call, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "srchq_web_search", Arguments: map[string]any{"query": "Go docs"}})
	if err != nil {
		t.Fatal(err)
	}
	if call.IsError || !strings.Contains(firstText(call), "AnySearch result") {
		t.Fatalf("result=%+v", call)
	}
}

func TestAnySearchFetchCLIAndMCP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/extract" {
			t.Errorf("path=%s", r.URL.Path)
		}
		io.WriteString(w, `{"code":0,"data":{"url":"https://example.com","title":"Example","content":"hello world"}}`)
	}))
	defer srv.Close()
	writeConfig(t, `[defaults]
fetch_order = ["anysearch", "local"]
[providers.anysearch]
base_url = "`+srv.URL+`"
`)
	for _, extra := range [][]string{{"-p", "anysearch"}, nil} {
		args := append([]string{"fetch", "https://example.com", "--json", "--max-chars", "5"}, extra...)
		var stdout, stderr bytes.Buffer
		if code := execute(args, &stdout, &stderr); code != 0 {
			t.Fatalf("exit=%d stderr=%s", code, stderr.String())
		}
		var resp fetch.Response
		if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if len(resp.Pages) != 1 || resp.Pages[0].Source != "anysearch" || resp.Pages[0].Content != "hello" || !resp.Pages[0].Truncated || resp.Pages[0].Tier != "keyless" {
			t.Fatalf("resp=%+v", resp)
		}
	}
	cfg := config.DefaultConfig()
	cfg.Defaults.FetchOrder = []string{"anysearch"}
	cfg.Providers.AnySearch.BaseURL = srv.URL
	cs := connectMCP(t, cfg)
	call, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "srchq_web_fetch", Arguments: map[string]any{"urls": []string{"https://example.com"}}})
	if err != nil || call.IsError || !strings.Contains(firstText(call), "hello world") {
		t.Fatalf("err=%v result=%+v", err, call)
	}
}
