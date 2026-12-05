package main

import (
	"bytes"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RenaLio/srchq/internal/fetch"
	"github.com/RenaLio/srchq/internal/search"
)

func writeConfig(t *testing.T, content string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SRCHQ_CONFIG", p)
}

func TestFetchPDFSupportFromConfig(t *testing.T) {
	srv := newTavilyMock(t, `{"results":[{"url":"https://x/doc.pdf","raw_content":"pdf text"}]}`)
	writeConfig(t, `
[providers.tavily]
supports_pdf = true
base_url = "`+srv.URL+`"
`+keylessOffline+exaOffline)
	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("EXA_API_KEY", "")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", "https://x/doc.pdf", "-p", "tavily", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	var resp fetch.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !resp.Pages[0].Page.OK || resp.Pages[0].Page.Content != "pdf text" {
		t.Fatalf("page = %+v, want ok via configured supports_pdf", resp.Pages[0])
	}
}

func TestFetchPDFUnsupportedByDefault(t *testing.T) {
	fetchMockTavily(t, `{"results":[{"url":"https://x/doc.pdf","raw_content":"garbage"}]}`)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", "https://x/doc.pdf", "-p", "tavily"}, &stdout, &stderr)
	if code != 3 {
		t.Fatalf("exit = %d, want 3; stdout = %s stderr = %s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "PDF extraction not supported") {
		t.Errorf("stdout = %q, want PDF rejection", stdout.String())
	}
}

func TestFetchOrderFromConfig(t *testing.T) {
	writeConfig(t, `
[defaults]
fetch_order = ["local", "tavily"]
`)
	fetchMockTavily(t, `{"results":[{"url":"https://x","raw_content":"tavily wins"}]}`)
	site := htmlServer(t)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"fetch", site.URL, "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	var resp fetch.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Pages[0].Source != "local" {
		t.Fatalf("page = %+v, want local (config order puts local first)", resp.Pages[0])
	}
}

func TestSearchOrderFromConfig(t *testing.T) {
	exaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"url":"https://e.example","title":"E","text":"exa text"}]}`)
	}))
	defer exaSrv.Close()
	tavSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"url":"https://t.example","title":"T","content":"tavily text"}]}`)
	}))
	defer tavSrv.Close()
	writeConfig(t, `
[defaults]
search_order = ["exa", "tavily"]

[providers.exa]
base_url = "`+exaSrv.URL+`"
mcp_url = "http://127.0.0.1:1"

[providers.tavily]
base_url = "`+tavSrv.URL+`"
`+keylessOffline)
	t.Setenv("EXA_API_KEY", "k")
	t.Setenv("TAVILY_API_KEY", "k")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"search", "q", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	var resp search.Response
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Mode != "order" || resp.Providers[0].Name != "exa" {
		t.Fatalf("providers = %+v, want exa first (config order)", resp.Providers)
	}
}

func TestConfigKeyEnvPrecedence(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"url":"https://a.example","content":"x"}]}`)
	}))
	defer srv.Close()
	writeConfig(t, `
[providers.tavily]
key = "tvly-file"
base_url = "`+srv.URL+`"
`+keylessOffline+exaOffline)
	t.Setenv("TAVILY_API_KEY", "tvly-env")

	var stdout, stderr bytes.Buffer
	if code := execute([]string{"search", "q", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if gotAuth != "Bearer tvly-env" {
		t.Errorf("auth = %q, want env key to win", gotAuth)
	}
}

func TestConfigKeyFallbackToFile(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"results":[{"url":"https://a.example","content":"x"}]}`)
	}))
	defer srv.Close()
	writeConfig(t, `
[providers.tavily]
key = "tvly-file"
base_url = "`+srv.URL+`"
`+keylessOffline+exaOffline)
	t.Setenv("TAVILY_API_KEY", "")

	var stdout, stderr bytes.Buffer
	if code := execute([]string{"search", "q", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if gotAuth != "Bearer tvly-file" {
		t.Errorf("auth = %q, want file key", gotAuth)
	}
}
func TestFlagLimitBeatsConfig(t *testing.T) {
	var gotBody map[string]any
	var results []map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &gotBody)
		for i := 0; i < 10; i++ {
			results = append(results, map[string]string{
				"url":     "https://a.example/x",
				"content": "snippet",
			})
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.MarshalWrite(w, map[string]any{"results": results}); err != nil {
			t.Errorf("encode: %v", err)
		}
	}))
	defer srv.Close()
	writeConfig(t, `
[defaults]
search_limit = 3

[providers.tavily]
base_url = "`+srv.URL+`"
`+keylessOffline+exaOffline)
	t.Setenv("TAVILY_API_KEY", "k")

	var stdout, stderr bytes.Buffer
	if code := execute([]string{"search", "q", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if gotBody["max_results"] != float64(3) {
		t.Errorf("max_results = %v, want 3 from config", gotBody["max_results"])
	}

	stdout.Reset()
	stderr.Reset()
	if code := execute([]string{"search", "q", "-n", "5", "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if gotBody["max_results"] != float64(5) {
		t.Errorf("max_results = %v, want 5 from flag", gotBody["max_results"])
	}
}
func TestConfigPathAndInit(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.toml")
	t.Setenv("SRCHQ_CONFIG", p)

	var stdout, stderr bytes.Buffer
	if code := execute([]string{"config", "path"}, &stdout, &stderr); code != 0 {
		t.Fatalf("path: exit = %d", code)
	}
	if strings.TrimSpace(stdout.String()) != p {
		t.Errorf("path output = %q, want %q", stdout.String(), p)
	}

	stdout.Reset()
	stderr.Reset()
	if code := execute([]string{"config", "init"}, &stdout, &stderr); code != 0 {
		t.Fatalf("init: exit = %d, stderr = %s", code, stderr.String())
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("init did not write file: %v", err)
	}
	data, _ := os.ReadFile(p)
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "key = ") {
			t.Errorf("init template must not contain uncommented keys: %q", line)
		}
	}

	stdout.Reset()
	stderr.Reset()
	if code := execute([]string{"config", "init"}, &stdout, &stderr); code != 2 {
		t.Errorf("re-init: exit = %d, want 2", code)
	}
}

func TestConfigPrintsPathNeverShowsContent(t *testing.T) {
	writeConfig(t, `
[providers.tavily]
key = "tvly-secret-key"
`)

	var stdout, stderr bytes.Buffer
	if code := execute([]string{"config"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "config.toml") {
		t.Errorf("config output = %q, want the config file path", out)
	}
	// The config content must never be displayed, redacted or not.
	if strings.Contains(out, "providers") || strings.Contains(out, "tvly-secret-key") || strings.Contains(out, "REDACTED") {
		t.Errorf("config output leaks content:\n%s", out)
	}
}
