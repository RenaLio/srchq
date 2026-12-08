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
	"github.com/RenaLio/srchq/internal/search"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestFirecrawlCLIAndMCP(t *testing.T) {
	for _, tc := range []struct{ name, key, env, auth string }{
		{"keyless", "", "", ""}, {"config", "file-key", "", "Bearer file-key"}, {"env", "file-key", "env-key", "Bearer env-key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != tc.auth {
					t.Error("auth mismatch")
				}
				switch r.URL.Path {
				case "/v2/search":
					io.WriteString(w, `{"success":true,"data":{"web":[{"title":"Firecrawl result","url":"https://example.com","description":"summary"}]}}`)
				case "/v2/scrape":
					io.WriteString(w, `{"success":true,"data":{"markdown":"hello world","metadata":{"title":"Title","statusCode":200}}}`)
				case "/v2/team/credit-usage":
					io.WriteString(w, `{"success":true,"data":{"remainingCredits":1200,"planCredits":1000}}`)
				default:
					t.Errorf("path=%s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			writeConfig(t, `[defaults]
search_order = ["firecrawl"]
fetch_order = ["firecrawl", "local"]
[providers.firecrawl]
key = "`+tc.key+`"
base_url = "`+srv.URL+`"
`)
			t.Setenv("FIRECRAWL_API_KEY", tc.env)
			for _, extra := range [][]string{{"-p", "firecrawl"}, {"--aggregate", "firecrawl"}, nil} {
				args := append([]string{"search", "q", "--json", "--raw", "--lang", "zh"}, extra...)
				var stdout, stderr bytes.Buffer
				if code := execute(args, &stdout, &stderr); code != 0 {
					t.Fatalf("exit=%d stderr=%s", code, stderr.String())
				}
				var resp search.Response
				if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
					t.Fatal(err)
				}
				if len(resp.Providers) != 1 || !resp.Providers[0].OK || len(resp.Providers[0].RawResults) != 1 || strings.Join(resp.Providers[0].Unsupported, ",") != "lang" {
					t.Fatalf("resp=%+v", resp)
				}
			}
			var stdout, stderr bytes.Buffer
			if code := execute([]string{"fetch", "https://example.com/a.pdf", "-p", "firecrawl", "--json", "--max-chars", "5"}, &stdout, &stderr); code != 0 {
				t.Fatalf("fetch exit=%d stderr=%s", code, stderr.String())
			}
			if !strings.Contains(stdout.String(), `"content": "hello"`) || !strings.Contains(stdout.String(), `"truncated": true`) {
				t.Fatalf("fetch=%s", stdout.String())
			}
			stdout.Reset()
			stderr.Reset()
			if code := execute([]string{"status", "--json"}, &stdout, &stderr); code != 0 {
				t.Fatalf("status exit=%d", code)
			}
			var out statusOutput
			if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, p := range out.Providers {
				if p.Name == "firecrawl" {
					count++
					want := "keyless"
					if tc.auth != "" {
						want = "keyed"
					}
					if p.Tier != want {
						t.Errorf("status=%+v", p)
					}
				}
			}
			if count != 2 || strings.Contains(stdout.String(), "file-key") || strings.Contains(stdout.String(), "env-key") {
				t.Fatal("status rows or secret leak")
			}
			stdout.Reset()
			stderr.Reset()
			if code := execute([]string{"usage", "--json"}, &stdout, &stderr); code != 0 {
				t.Fatalf("usage exit=%d stderr=%s", code, stderr.String())
			}
			var report usageReport
			if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, entry := range report.Providers {
				if entry.Provider == "firecrawl" {
					found = true
					if entry.Snapshot == nil || (tc.auth != "" && (entry.Snapshot.Remaining == nil || *entry.Snapshot.Remaining != 1200)) {
						t.Errorf("usage=%+v", entry)
					}
				}
			}
			if !found {
				t.Fatal("firecrawl usage missing")
			}
			cfg := config.DefaultConfig()
			cfg.Defaults.SearchOrder = []string{"firecrawl"}
			cfg.Defaults.FetchOrder = []string{"firecrawl"}
			cfg.Providers.Firecrawl.Key = tc.key
			cfg.Providers.Firecrawl.BaseURL = srv.URL
			cs := connectMCP(t, cfg)
			for name, args := range map[string]map[string]any{"srchq_web_search": {"query": "q"}, "srchq_web_fetch": {"urls": []string{"https://example.com"}}} {
				call, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
				if err != nil {
					t.Fatal(err)
				}
				if call.IsError {
					t.Fatalf("call=%+v", call)
				}
			}
		})
	}
}
