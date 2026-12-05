package main

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RenaLio/srchq/internal/fetch"
	"github.com/RenaLio/srchq/internal/search"
)

func fetchMockTavily(t *testing.T, raw string) {
	t.Helper()
	srv := newTavilyMock(t, raw)
	writeConfig(t, `
[providers.tavily]
base_url = "`+srv.URL+`"
`+keylessOffline+exaOffline)
	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("EXA_API_KEY", "")
}

func newTavilyMock(t *testing.T, raw string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, raw)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func htmlServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<html><head><title>Local Page</title></head><body><main><p>local content</p></main></body></html>`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchJSONWithTavily(t *testing.T) {
	fetchMockTavily(t, `{"results":[{"url":"https://a.example","raw_content":"hello"}]}`)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", "https://a.example", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}

	var resp fetch.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v\n%s", err, stdout.String())
	}
	if len(resp.Pages) != 1 || !resp.Pages[0].OK || resp.Pages[0].Source != "tavily" {
		t.Fatalf("pages = %+v", resp.Pages)
	}
	if resp.Pages[0].Content != "hello" {
		t.Errorf("page = %+v", resp.Pages[0])
	}
}

func TestFetchHybridFallsBackToLocal(t *testing.T) {
	site := htmlServer(t)
	fetchMockTavily(t, fmt.Sprintf(`{"failed_results":[{"url":%q,"error":"403"}]}`, site.URL))

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", site.URL, "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}

	var resp fetch.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	pg := resp.Pages[0]
	if !pg.Page.OK || pg.Source != "local" {
		t.Fatalf("page = %+v, want local", pg)
	}
	if pg.Page.Title != "Local Page" || !strings.Contains(pg.Page.Content, "local content") {
		t.Errorf("page = %+v", pg)
	}
}

func TestFetchMaxTryFromConfig(t *testing.T) {
	site := htmlServer(t)
	srv := newTavilyMock(t, fmt.Sprintf(`{"failed_results":[{"url":%q,"error":"403"}]}`, site.URL))
	writeConfig(t, `
[engine]
max_try_fetch_providers = 1

[providers.tavily]
base_url = "`+srv.URL+`"
`+keylessOffline)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", site.URL, "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	var resp fetch.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v\n%s", err, stdout.String())
	}
	// Cap 1: tavily (metered) tried and failed, exa/keenable (metered)
	// skipped, local (non-metered) must still answer.
	if pg := resp.Pages[0]; !pg.Page.OK || pg.Source != "local" {
		t.Fatalf("page = %+v, want local beyond the configured cap", pg)
	}
}

func TestFetchPartialExitCode(t *testing.T) {
	fetchMockTavily(t, `{"results":[{"url":"https://ok.example","raw_content":"ok"}],"failed_results":[{"url":"https://bad.example","error":"403"}]}`)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", "https://ok.example", "https://bad.example", "-p", "tavily", "--json"}, &stdout, &stderr)
	if code != 6 {
		t.Fatalf("exit = %d, want 6; stderr = %s", code, stderr.String())
	}
	var resp fetch.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v\n%s", err, stdout.String())
	}
	if len(resp.Pages) != 2 || !resp.Pages[0].Page.OK || resp.Pages[1].Page.OK {
		t.Fatalf("pages = %+v, want one ok one failed", resp.Pages)
	}
}

func TestFetchLocalOnly(t *testing.T) {
	site := htmlServer(t)
	t.Setenv("TAVILY_API_KEY", "")
	t.Setenv("EXA_API_KEY", "")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", site.URL, "-p", "local", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	var resp fetch.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Pages[0].Source != "local" || !resp.Pages[0].OK {
		t.Fatalf("page = %+v", resp.Pages[0])
	}
}

func mcpMockServer(t *testing.T, raw string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, line := range strings.Split(raw, "\n") {
			io.WriteString(w, "data: "+line+"\n")
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchExaKeylessViaMCP(t *testing.T) {
	t.Setenv("TAVILY_API_KEY", "")
	t.Setenv("EXA_API_KEY", "")
	mcp := mcpMockServer(t, `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"# Local-like\nURL: https://a.example\n\nexa mcp content"}]}}`)
	writeConfig(t, `
[providers.exa]
mcp_url = "`+mcp.URL+`"

[providers.tavily]
base_url = "http://127.0.0.1:1"
`)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", "https://a.example", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	var resp fetch.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v\n%s", err, stdout.String())
	}
	pg := resp.Pages[0]
	if !pg.Page.OK || pg.Source != "exa" || pg.Page.Tier != "keyless" {
		t.Fatalf("page = %+v, want keyless exa", pg)
	}
	if pg.Page.Format != "markdown" {
		t.Errorf("format = %q, want markdown", pg.Page.Format)
	}
	if !strings.Contains(pg.Page.Content, "exa mcp content") {
		t.Errorf("content = %q", pg.Page.Content)
	}
}

func TestFetchExaKeylessWholeBatchError(t *testing.T) {
	t.Setenv("TAVILY_API_KEY", "")
	t.Setenv("EXA_API_KEY", "")
	mcp := mcpMockServer(t, `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"Error fetching URL(s): https://a.example: not_found"}],"isError":true}}`)
	writeConfig(t, `
[providers.exa]
mcp_url = "`+mcp.URL+`"
`)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", "https://a.example", "-p", "exa", "--json"}, &stdout, &stderr)
	if code != 3 {
		t.Fatalf("exit = %d, want 3; stderr = %s", code, stderr.String())
	}
	var resp fetch.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	pg := resp.Pages[0]
	if pg.Page.OK || pg.Page.Error == "" {
		t.Fatalf("page = %+v", pg)
	}
	if !strings.Contains(pg.Page.Error, "not_found") {
		t.Errorf("error = %q", pg.Page.Error)
	}
}

func TestFetchKeylessTavilyFirst(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"url":"https://a.example","raw_content":"hello"}]}`)
	}))
	defer srv.Close()
	writeConfig(t, `
[providers.tavily]
base_url = "`+srv.URL+`"
`+keylessOffline)
	t.Setenv("TAVILY_API_KEY", "")
	t.Setenv("EXA_API_KEY", "")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", "https://a.example", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	var resp fetch.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	pg := resp.Pages[0]
	if !pg.Page.OK || pg.Source != "tavily" {
		t.Fatalf("page = %+v, want keyless tavily", pg)
	}
	if pg.Page.Tier != "keyless_basic" {
		t.Errorf("tier = %q, want keyless_basic", pg.Page.Tier)
	}
}

func TestFetchMaxCharsTruncates(t *testing.T) {
	fetchMockTavily(t, `{"results":[{"url":"https://a.example","raw_content":"hello world"}]}`)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", "https://a.example", "--max-chars", "5", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	var resp fetch.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	pg := resp.Pages[0]
	if !pg.Page.OK || pg.Page.Content != "hello" || !pg.Page.Truncated {
		t.Fatalf("page = %+v", pg)
	}
}

func TestFetchNoTruncationByDefault(t *testing.T) {
	fetchMockTavily(t, `{"results":[{"url":"https://a.example","raw_content":"hello world"}]}`)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", "https://a.example", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	var resp fetch.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	pg := resp.Pages[0]
	if !pg.Page.OK || pg.Page.Content != "hello world" || pg.Page.Truncated {
		t.Fatalf("page = %+v, want full content without truncation", pg)
	}
}

func TestFetchUserAgentFlag(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body><p>ok</p></body></html>`)
	}))
	defer srv.Close()
	t.Setenv("TAVILY_API_KEY", "")
	t.Setenv("EXA_API_KEY", "")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", srv.URL, "-p", "local", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(gotUA, "Chrome/") {
		t.Errorf("default UA = %q, want browser preset", gotUA)
	}

	stdout.Reset()
	stderr.Reset()
	code = execute([]string{"fetch", srv.URL, "-p", "local", "--ua", "curl", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(gotUA, "curl/8.9.1") {
		t.Errorf("UA = %q, want curl preset", gotUA)
	}
}

func TestFetchOverallTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body><p>slow page</p></body></html>`)
	}))
	defer srv.Close()
	t.Setenv("TAVILY_API_KEY", "")
	t.Setenv("EXA_API_KEY", "")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", srv.URL, "-p", "local", "--timeout", "10ms", "--json"}, &stdout, &stderr)
	if code != 3 {
		t.Fatalf("exit = %d, want 3; stderr = %s", code, stderr.String())
	}
	var resp fetch.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Pages[0].OK || resp.Pages[0].Error != "overall timeout" {
		t.Fatalf("page = %+v, want overall timeout", resp.Pages[0])
	}
}

func TestFetchRejectsBadInput(t *testing.T) {
	args := []string{"fetch", "ftp://example.com/x"}
	var stdout, stderr bytes.Buffer
	if code := execute(args, &stdout, &stderr); code != 2 {
		t.Errorf("exit = %d, want 2", code)
	}

	many := []string{"fetch"}
	for i := 0; i < 11; i++ {
		many = append(many, fmt.Sprintf("https://example.com/%d", i))
	}
	stdout.Reset()
	stderr.Reset()
	if code := execute(many, &stdout, &stderr); code != 2 {
		t.Errorf("too many urls: exit = %d, want 2 (stderr: %s)", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := execute([]string{"fetch", "https://a.example", "--timeout", "-5s"}, &stdout, &stderr); code != 2 {
		t.Errorf("bad timeout: exit = %d, want 2", code)
	}
}

func TestFetchExtractDepthFromConfig(t *testing.T) {
	var gotAuth string
	var gotBody map[string]any
	t.Setenv("TAVILY_API_KEY", "")
	t.Setenv("EXA_API_KEY", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"url":"https://a.example","raw_content":"hello"}]}`)
	}))
	defer srv.Close()
	writeConfig(t, `
[providers.tavily]
key = "tvly-file"
extract_depth = "advanced"
base_url = "`+srv.URL+`"
`+keylessOffline)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", "https://a.example", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if gotBody["extract_depth"] != "advanced" {
		t.Errorf("extract_depth = %v, want advanced (from config)", gotBody["extract_depth"])
	}
	if gotAuth != "Bearer tvly-file" {
		t.Errorf("auth = %q, want config key", gotAuth)
	}
	var resp fetch.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Pages[0].Page.Tier != "keyed_advanced" {
		t.Errorf("tier = %q", resp.Pages[0].Page.Tier)
	}
}

func TestSearchAggregateCountIsExact(t *testing.T) {
	srv := newTavilyMock(t, `{"results":[{"url":"https://a.example","content":"x"}]}`)
	writeConfig(t, `
[defaults]
search_order = ["tavily", "exa"]

[providers.tavily]
base_url = "`+srv.URL+`"
`+keylessOffline)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"search", "q", "--aggregate", "1", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	var resp search.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v\n%s", err, stdout.String())
	}
	// N=1 selects exactly the first provider of the configured order.
	if len(resp.Providers) != 1 || resp.Providers[0].Name != "tavily" || !resp.Providers[0].OK {
		t.Fatalf("providers = %+v, want exactly tavily for --aggregate 1", resp.Providers)
	}
}

func TestSearchAggregateNamesAreExact(t *testing.T) {
	fetchMockTavily(t, `{"results":[{"url":"https://a.example","content":"x"}]}`)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"search", "q", "--aggregate", "tavily", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	var resp search.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v\n%s", err, stdout.String())
	}
	if len(resp.Providers) != 1 || resp.Providers[0].Name != "tavily" {
		t.Fatalf("providers = %+v, want exactly tavily for named aggregate", resp.Providers)
	}
}

func TestSearchOutputSavesToFile(t *testing.T) {
	fetchMockTavily(t, `{"results":[{"url":"https://a.example","content":"x"}]}`)
	out := filepath.Join(t.TempDir(), "out.json")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"search", "q", "-o", out}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if want := "Output saved to " + out + "\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}

	var resp search.Response
	data, _ := os.ReadFile(out)
	if err := json.Unmarshal(data, &resp); err != nil {
		t.Fatalf("file is not valid JSON: %v", err)
	}
	okProvider := false
	for _, pr := range resp.Providers {
		if pr.OK && len(pr.Results) > 0 {
			okProvider = true
		}
	}
	if !okProvider {
		t.Fatalf("no provider with results in file response = %+v", resp)
	}
}

func TestSearchJSONWithOutputSuppressesStdout(t *testing.T) {
	fetchMockTavily(t, `{"results":[{"url":"https://a.example","content":"x"}]}`)
	out := filepath.Join(t.TempDir(), "out.json")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"search", "q", "--json", "-o", out}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if want := "Output saved to " + out + "\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want only the save notice", stdout.String())
	}
}

func TestOutputNewDirGetsGitignore(t *testing.T) {
	fetchMockTavily(t, `{"results":[{"url":"https://a.example","raw_content":"hello"}]}`)
	root := t.TempDir()
	out := filepath.Join(root, "sub", "out.json")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", "https://a.example", "-o", out}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	data, err := os.ReadFile(filepath.Join(root, "sub", ".gitignore"))
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	if strings.TrimSpace(string(data)) != "*" {
		t.Errorf(".gitignore = %q, want \"*\"", data)
	}
}

func TestOutputExistingDirKeepsGitignore(t *testing.T) {
	fetchMockTavily(t, `{"results":[{"url":"https://a.example","raw_content":"hello"}]}`)
	sub := filepath.Join(t.TempDir(), "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	gitignore := filepath.Join(sub, ".gitignore")
	if err := os.WriteFile(gitignore, []byte("keepme\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", "https://a.example", "-o", filepath.Join(sub, "out.json")}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	data, err := os.ReadFile(gitignore)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "keepme\n" {
		t.Errorf(".gitignore = %q, want untouched", data)
	}
}

func TestFetchOutputSavesToFile(t *testing.T) {
	fetchMockTavily(t, `{"results":[{"url":"https://a.example","raw_content":"hello"}]}`)
	out := filepath.Join(t.TempDir(), "out.md")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", "https://a.example", "-o", out}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if want := "Output saved to " + out + "\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}
	data, _ := os.ReadFile(out)
	if !strings.Contains(string(data), "hello") {
		t.Errorf("file missing content: %s", string(data))
	}
}
