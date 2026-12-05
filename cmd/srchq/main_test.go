package main

import (
	"bytes"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"srchq/internal/search"
)

func mockTavily(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"title":"Hono","url":"https://hono.dev","content":"routing","score":0.7,"published_date":"2026-11-30"}]}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("SRCHQ_TAVILY_URL", srv.URL)
	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("EXA_API_KEY", "")
	// Keep the keyless providers off the real network in tests.
	t.Setenv("SRCHQ_EXA_MCP_URL", "http://127.0.0.1:1")
	t.Setenv("SRCHQ_KEENABLE_URL", "http://127.0.0.1:1")
	return srv
}

func TestRunEndToEndJSON(t *testing.T) {
	mockTavily(t)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"search", "hono", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}

	var resp search.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode output: %v\n%s", err, stdout.String())
	}
	if resp.Query != "hono" || resp.Mode != "order" {
		t.Errorf("unexpected response header: %+v", resp)
	}
	if len(resp.Providers) != 4 {
		t.Fatalf("providers = %d, want 4 (chain order, tavily answers third)", len(resp.Providers))
	}
	for i, want := range []string{"exa", "keenable", "tavily", "deepseek"} {
		if resp.Providers[i].Name != want {
			t.Fatalf("provider %d = %s, want %s (chain order)", i, resp.Providers[i].Name, want)
		}
	}
	last := resp.Providers[2]
	if !last.OK {
		t.Fatalf("unexpected third provider: %+v, want tavily ok", last)
	}
	for _, pr := range resp.Providers[:2] {
		if len(pr.Results) != 0 {
			t.Errorf("failed provider %s must not carry results", pr.Name)
		}
	}
	if ds := resp.Providers[3]; ds.Attempted || ds.Error != "not configured" {
		t.Errorf("keyless-only deepseek without a key must be skipped: %+v", ds)
	}
	if got := last.Results[0]; got.Title != "Hono" || got.Date != "2026-11-30T00:00:00Z" {
		t.Errorf("unexpected result: %+v", got)
	}
}

func TestVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := execute([]string{"--version"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "srchq v0.0.1") {
		t.Errorf("stdout = %q", stdout.String())
	}
}

func TestRunNoKeysStillAttemptsKeylessTavily(t *testing.T) {
	t.Setenv("TAVILY_API_KEY", "")
	t.Setenv("EXA_API_KEY", "")
	t.Setenv("KEENABLE_API_KEY", "")
	t.Setenv("SRCHQ_TAVILY_URL", "http://127.0.0.1:1") // deterministically unreachable
	t.Setenv("SRCHQ_EXA_MCP_URL", "http://127.0.0.1:1")
	t.Setenv("SRCHQ_KEENABLE_URL", "http://127.0.0.1:1")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"search", "q", "--json"}, &stdout, &stderr)
	if code != 3 {
		t.Fatalf("exit = %d, want 3; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "all providers failed") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestRunExaKeylessAttemptedWithoutKey(t *testing.T) {
	t.Setenv("EXA_API_KEY", "")
	t.Setenv("SRCHQ_EXA_MCP_URL", "http://127.0.0.1:1") // deterministically unreachable

	var stdout, stderr bytes.Buffer
	code := execute([]string{"search", "q", "-p", "exa", "--json"}, &stdout, &stderr)
	if code != 3 {
		t.Fatalf("exit = %d, want 3; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "all providers failed") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestRunRejectsBadInput(t *testing.T) {
	cases := [][]string{
		{"search", "q", "-n", "99"},
		{"search"},
		{"search", "q", "-p", "brave"},
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		if code := execute(args, &stdout, &stderr); code != 2 {
			t.Errorf("args %v: exit = %d, want 2 (stderr: %s)", args, code, stderr.String())
		}
	}
}
