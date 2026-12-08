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
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestParallelCLIAndMCP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "key" {
			t.Error("key")
		}
		if r.URL.Path == "/v1/search" {
			io.WriteString(w, `{"results":[{"url":"https://example.com","title":"Parallel","excerpts":["excerpt"]}]}`)
			return
		}
		if r.URL.Path == "/v1/extract" {
			io.WriteString(w, `{"results":[{"url":"https://example.com","title":"Parallel","full_content":"content"}],"errors":[]}`)
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	writeConfig(t, `[defaults]
search_order=["parallel"]
fetch_order=["parallel"]
[providers.parallel]
key="key"
base_url="`+srv.URL+`"
`)
	for _, args := range [][]string{{"search", "q", "-p", "parallel", "--json"}, {"fetch", "https://example.com", "-p", "parallel", "--json"}} {
		var stdout, stderr bytes.Buffer
		if code := execute(args, &stdout, &stderr); code != 0 {
			t.Fatalf("args=%v exit=%d stderr=%s", args, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "parallel") && !strings.Contains(stdout.String(), "Parallel") {
			t.Fatalf("output=%s", stdout.String())
		}
	}
	cfg := config.DefaultConfig()
	cfg.Defaults.SearchOrder = []string{"parallel"}
	cfg.Defaults.FetchOrder = []string{"parallel"}
	cfg.Providers.Parallel.Key = "key"
	cfg.Providers.Parallel.BaseURL = srv.URL
	cs := connectMCP(t, cfg)
	for name, args := range map[string]map[string]any{"srchq_web_search": {"query": "q"}, "srchq_web_fetch": {"urls": []string{"https://example.com"}}} {
		call, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil || call.IsError {
			t.Fatalf("%s err=%v call=%+v", name, err, call)
		}
	}
}

func TestParallelStatusAndUsage(t *testing.T) {
	writeConfig(t, "")
	var stdout, stderr bytes.Buffer
	if code := execute([]string{"status", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("status=%d", code)
	}
	var status statusOutput
	json.Unmarshal(stdout.Bytes(), &status)
	found := 0
	for _, p := range status.Providers {
		if p.Name == "parallel" {
			found++
			if p.Mode != "no key" || p.Tier != "" {
				t.Errorf("p=%+v", p)
			}
		}
	}
	if found != 2 {
		t.Fatalf("found=%d", found)
	}
}

func TestParallelEnvironmentPrecedenceAndMissingKey(t *testing.T) {
	writeConfig(t, `[providers.parallel]
key="file-key"
base_url="http://127.0.0.1:1"
supports_pdf=false
`)
	path, _ := config.ResolvePath("")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PARALLEL_API_KEY", "env-key")
	p := newParallel(cfg)
	if p.APIKey != "env-key" || p.BaseURL != "http://127.0.0.1:1" || p.SupportsPDF() {
		t.Fatal("config/environment wiring mismatch")
	}
	status := parallelStatus("search", p.APIKey)
	if status.KeyFrom != "env" || status.Tier != "keyed" {
		t.Fatalf("status=%+v", status)
	}
	t.Setenv("PARALLEL_API_KEY", "")
	writeConfig(t, "")
	var stdout, stderr bytes.Buffer
	if code := execute([]string{"search", "q", "-p", "parallel", "--json"}, &stdout, &stderr); code != 5 {
		t.Fatalf("code=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"error": "not configured"`) {
		t.Fatalf("payload=%s", stdout.String())
	}
}
