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

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/RenaLio/srchq/internal/config"
	"github.com/RenaLio/srchq/internal/search"
)

func braveMock(t *testing.T, auth string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/res/v1/web/search" || r.Header.Get("X-Subscription-Token") != auth {
			t.Error("unexpected Brave path or authentication")
		}
		io.WriteString(w, `{"web":{"results":[{"title":"Brave result","url":"https://example.com","description":"native snippet","extra_snippets":["extra context"]}]}}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestBraveSearchCLI(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		env     string
		wantKey string
	}{
		{"single config key", []string{"-p", "brave"}, "", "file-key"},
		{"single env override", []string{"-p", "brave"}, "env-key", "env-key"},
		{"named aggregate", []string{"--aggregate", "brave"}, "", "file-key"},
		{"count aggregate", []string{"--aggregate", "1"}, "", "file-key"},
		{"fallback", nil, "", "file-key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := braveMock(t, tc.wantKey)
			writeConfig(t, `
[defaults]
search_order = ["brave"]
[providers.brave]
key = "file-key"
base_url = "`+srv.URL+`"
`)
			t.Setenv("BRAVE_API_KEY", tc.env)
			args := append([]string{"search", "query", "--json", "--raw"}, tc.args...)
			var stdout, stderr bytes.Buffer
			if code := execute(args, &stdout, &stderr); code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
			}
			var resp search.Response
			if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}
			if len(resp.Providers) != 1 || resp.Providers[0].Name != "brave" || !resp.Providers[0].OK || len(resp.Providers[0].RawResults) != 1 {
				t.Fatalf("response = %+v", resp)
			}
		})
	}
}

func TestBraveMissingKey(t *testing.T) {
	writeConfig(t, "")
	var stdout, stderr bytes.Buffer
	if code := execute([]string{"search", "query", "-p", "brave", "--json"}, &stdout, &stderr); code != 5 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	var resp search.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Providers) != 1 || resp.Providers[0].Attempted || resp.Providers[0].Error != "not configured" {
		t.Fatalf("response = %+v", resp)
	}
}

func TestBraveStatus(t *testing.T) {
	for _, tc := range []struct{ name, key, env, mode, from string }{
		{"no key", "", "", "no key", ""},
		{"config", "file-key", "", "keyed", "config"},
		{"env", "file-key", "env-key", "keyed", "env"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeConfig(t, "[providers.brave]\nkey = \""+tc.key+"\"\n")
			t.Setenv("BRAVE_API_KEY", tc.env)
			var stdout, stderr bytes.Buffer
			if code := execute([]string{"status", "--json"}, &stdout, &stderr); code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
			}
			var out statusOutput
			if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			found := 0
			for _, p := range out.Providers {
				if p.Name == "brave" {
					found++
					if p.Surface != "search" || p.Mode != tc.mode || p.KeyFrom != tc.from {
						t.Errorf("status = %+v", p)
					}
				}
			}
			if found != 1 || strings.Contains(stdout.String(), "file-key") || strings.Contains(stdout.String(), "env-key") {
				t.Fatal("missing search-only Brave status or secret present")
			}
		})
	}
}

func TestMCPBraveSearch(t *testing.T) {
	srv := braveMock(t, "file-key")
	cfg := config.DefaultConfig()
	cfg.Defaults.SearchOrder = []string{"brave"}
	cfg.Providers.Brave = config.BraveConfig{Key: "file-key", BaseURL: srv.URL}
	cs := connectMCP(t, cfg)
	call, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "srchq_web_search", Arguments: map[string]any{"query": "query"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if call.IsError || !strings.Contains(firstText(call), "Brave result") {
		t.Fatalf("tool result = %+v", call)
	}
}
