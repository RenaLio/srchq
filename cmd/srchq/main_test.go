package main

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/RenaLio/srchq/internal/search"
)

// keylessOffline / exaOffline 把 keyless 通道指向不可达地址，测试与真实
// 网络隔离。注意两者是独立的 TOML table，测试自定义 [providers.exa] 时
// 要把 mcp_url 离线行写进自己的表里，不能追加 exaOffline。
const keylessOffline = `
[providers.keenable]
base_url = "http://127.0.0.1:1"
[providers.anysearch]
base_url = "http://127.0.0.1:1"
[providers.firecrawl]
base_url = "http://127.0.0.1:1"
`

const exaOffline = `
[providers.exa]
mcp_url = "http://127.0.0.1:1"
`

func TestMain(m *testing.M) {
	for _, key := range []string{
		"TAVILY_API_KEY", "EXA_API_KEY", "KEENABLE_API_KEY", "DEEPSEEK_API_KEY", "BRAVE_API_KEY", "ANYSEARCH_API_KEY", "FIRECRAWL_API_KEY", "PARALLEL_API_KEY", "SRCHQ_CONFIG",
	} {
		if err := os.Unsetenv(key); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	dir, err := os.MkdirTemp("", "srchq-test-config-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.Setenv("XDG_CONFIG_HOME", dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	if err := os.RemoveAll(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

func mockTavily(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"title":"Hono","url":"https://hono.dev","content":"routing","score":0.7,"published_date":"2026-11-30"}]}`)
	}))
	t.Cleanup(srv.Close)
	writeConfig(t, `
[providers.tavily]
base_url = "`+srv.URL+`"
`+keylessOffline+exaOffline)
	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("EXA_API_KEY", "")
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
	if len(resp.Providers) != 3 {
		t.Fatalf("providers = %d, want 3 attempted providers", len(resp.Providers))
	}
	for i, want := range []string{"exa", "keenable", "tavily"} {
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
	// 全部 keyless 通道指向不可达地址，确定性地验证"全部失败"路径。
	writeConfig(t, `
[providers.tavily]
base_url = "http://127.0.0.1:1"
`+keylessOffline+exaOffline)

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
	// exa MCP 指向不可达地址，确定性地验证失败路径。
	writeConfig(t, `
[providers.exa]
mcp_url = "http://127.0.0.1:1"
`)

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
		{"search", "q", "-p", "unknown-provider"},
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		if code := execute(args, &stdout, &stderr); code != 2 {
			t.Errorf("args %v: exit = %d, want 2 (stderr: %s)", args, code, stderr.String())
		}
	}
}
