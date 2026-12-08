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

func TestSearXNGCLIAndMCP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" || r.URL.Query().Get("format") != "json" {
			t.Error("unexpected search request")
		}
		io.WriteString(w, `{"results":[{"title":"Go","url":"https://go.dev/doc/","content":"Go docs","score":1.2,"publishedDate":"2026-12-01T00:00:00Z"}]}`)
	}))
	defer srv.Close()
	writeConfig(t, `[defaults]
search_order = ["searxng"]
[providers.searxng]
base_url = "`+srv.URL+`"
`)
	for _, extra := range [][]string{{"-p", "searxng"}, {"--aggregate", "searxng"}, {"--aggregate", "1"}, nil} {
		var stdout, stderr bytes.Buffer
		args := append([]string{"search", "Go docs", "--site", "go.dev", "--after", "2026-01-01", "--json", "--raw"}, extra...)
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
		if p.Name != "searxng" || !p.OK || p.Tier != "keyless" || len(p.Results) != 1 || len(p.RawResults) != 1 || strings.Join(p.Unsupported, ",") != "after" {
			t.Fatalf("provider=%+v", p)
		}
	}
	cfg := config.DefaultConfig()
	cfg.Defaults.SearchOrder = []string{"searxng"}
	cfg.Providers.SearXNG.BaseURL = srv.URL
	cs := connectMCP(t, cfg)
	call, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "srchq_web_search", Arguments: map[string]any{"query": "Go docs"}})
	if err != nil {
		t.Fatal(err)
	}
	if call.IsError || !strings.Contains(firstText(call), "Go docs") {
		t.Fatalf("call=%+v", call)
	}
}

func TestSearXNGMissingInstanceAndStatus(t *testing.T) {
	writeConfig(t, "")
	var stdout, stderr bytes.Buffer
	if code := execute([]string{"search", "q", "-p", "searxng", "--json"}, &stdout, &stderr); code != 5 {
		t.Fatalf("exit=%d stderr=%s", code, stderr.String())
	}
	var resp search.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Providers) != 1 || resp.Providers[0].Attempted || resp.Providers[0].Error != "not configured" {
		t.Fatalf("response=%+v", resp)
	}
	for _, base := range []string{"", "http://127.0.0.1:1"} {
		writeConfig(t, "[providers.searxng]\nbase_url = \""+base+"\"\n")
		stdout.Reset()
		stderr.Reset()
		if code := execute([]string{"status", "--json"}, &stdout, &stderr); code != 0 {
			t.Fatalf("status exit=%d", code)
		}
		var out statusOutput
		if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, p := range out.Providers {
			if p.Name == "searxng" {
				found++
				mode, tier := "not configured", ""
				if base != "" {
					mode, tier = "keyless", "keyless"
				}
				if p.Surface != "search" || p.Mode != mode || p.Tier != tier || p.KeyFrom != "" {
					t.Errorf("status=%+v", p)
				}
			}
		}
		if found != 1 {
			t.Errorf("rows=%d", found)
		}
	}
}
