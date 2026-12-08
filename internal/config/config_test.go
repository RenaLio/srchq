package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFirecrawlConfig(t *testing.T) {
	cfg, err := Load(writeTemp(t, `[providers.firecrawl]
key = "test-key"
base_url = "http://127.0.0.1:12345"
supports_pdf = false
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Providers.Firecrawl.Key != "test-key" || cfg.Providers.Firecrawl.BaseURL != "http://127.0.0.1:12345" || cfg.Providers.Firecrawl.SupportsPDF == nil || *cfg.Providers.Firecrawl.SupportsPDF {
		t.Fatalf("firecrawl=%+v", cfg.Providers.Firecrawl)
	}
	cfg, err = Load(writeTemp(t, initTemplate))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Providers.Firecrawl.Key != "" {
		t.Fatal("init must not write active credentials")
	}
}

func TestParallelConfig(t *testing.T) {
	cfg, err := Load(writeTemp(t, `[providers.parallel]
key = "parallel-key"
base_url = "http://127.0.0.1:12345"
supports_pdf = false
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Providers.Parallel.Key != "parallel-key" || cfg.Providers.Parallel.BaseURL != "http://127.0.0.1:12345" || cfg.Providers.Parallel.SupportsPDF == nil || *cfg.Providers.Parallel.SupportsPDF {
		t.Fatalf("parallel=%+v", cfg.Providers.Parallel)
	}
}

func TestSearXNGConfig(t *testing.T) {
	cfg, err := Load(writeTemp(t, `[providers.searxng]
base_url = "http://localhost:8080"
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Providers.SearXNG.BaseURL != "http://localhost:8080" {
		t.Fatalf("searxng=%+v", cfg.Providers.SearXNG)
	}
	for _, name := range cfg.Defaults.FetchOrder {
		if name == "searxng" {
			t.Fatal("SearXNG must not enter fetch order")
		}
	}
	cfg, err = Load(writeTemp(t, initTemplate))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Providers.SearXNG.BaseURL != "" {
		t.Fatal("must not default to a public instance")
	}
}

func TestAnySearchConfig(t *testing.T) {
	cfg, err := Load(writeTemp(t, `[providers.anysearch]
key = "test-key"
base_url = "http://127.0.0.1:12345"
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Providers.AnySearch.Key != "test-key" || cfg.Providers.AnySearch.BaseURL != "http://127.0.0.1:12345" {
		t.Fatalf("anysearch = %+v", cfg.Providers.AnySearch)
	}
	if got := strings.Join(cfg.Defaults.FetchOrder, ","); got != "exa,keenable,tavily,deepseek,anysearch,firecrawl,parallel,local" {
		t.Errorf("fetch_order = %s", got)
	}
}

func TestBraveConfigAndDefaults(t *testing.T) {
	p := writeTemp(t, `[providers.brave]
key = "test-key"
base_url = "http://127.0.0.1:12345"
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Providers.Brave.Key != "test-key" || cfg.Providers.Brave.BaseURL != "http://127.0.0.1:12345" {
		t.Fatalf("brave = %+v", cfg.Providers.Brave)
	}
	if got := strings.Join(cfg.Defaults.SearchOrder, ","); got != "exa,keenable,tavily,deepseek,brave,anysearch,searxng,firecrawl,parallel" {
		t.Errorf("search_order = %s", got)
	}
	for _, provider := range cfg.Defaults.FetchOrder {
		if provider == "brave" {
			t.Fatal("Brave must not be added to fetch order")
		}
	}
	cfg, err = Load(writeTemp(t, initTemplate))
	if err != nil || cfg.Providers.Brave.Key != "" {
		t.Fatalf("init template: cfg = %+v, err = %v", cfg, err)
	}
}

func TestLoadMissingFileYieldsDefaults(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Defaults.SearchLimit != 10 {
		t.Errorf("search_limit = %d, want 10", cfg.Defaults.SearchLimit)
	}
	if cfg.Engine.SearchTimeout != "90s" || cfg.Engine.FetchTimeout != "90s" || cfg.Engine.Concurrency != 4 {
		t.Errorf("engine defaults not filled: %+v", cfg.Engine)
	}
	if cfg.Providers.Local.AllowPrivate == nil || !*cfg.Providers.Local.AllowPrivate {
		t.Errorf("allow_private = %v", cfg.Providers.Local.AllowPrivate)
	}
}

func TestLoadParsesAndFillsDefaults(t *testing.T) {
	p := writeTemp(t, `
[providers.tavily]
key = "tvly-file"
search_depth = "advanced"
extract_depth = "advanced"

[defaults]
search_limit = 3
`)
	cfg, err := Load(p)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Providers.Tavily.Key != "tvly-file" {
		t.Errorf("key = %q", cfg.Providers.Tavily.Key)
	}
	if cfg.Providers.Tavily.SearchDepth != "advanced" {
		t.Errorf("search_depth = %q", cfg.Providers.Tavily.SearchDepth)
	}
	if cfg.Providers.Tavily.ExtractDepth != "advanced" {
		t.Errorf("extract_depth = %q", cfg.Providers.Tavily.ExtractDepth)
	}
	if cfg.Defaults.SearchLimit != 3 {
		t.Errorf("search_limit = %d, want 3", cfg.Defaults.SearchLimit)
	}
	if cfg.Engine.Concurrency != 4 {
		t.Errorf("concurrency = %d, want default 4", cfg.Engine.Concurrency)
	}
}

func TestLoadRejectsUnknownKeys(t *testing.T) {
	p := writeTemp(t, `
[defaults]
defalut = 1
`)
	_, err := Load(p)
	if err == nil || !strings.Contains(err.Error(), "unknown config keys") {
		t.Fatalf("err = %v, want unknown keys error", err)
	}
}

func TestLoadValidatesSearchDepth(t *testing.T) {
	p := writeTemp(t, `
[providers.tavily]
search_depth = "deep"
`)
	_, err := Load(p)
	if err == nil || !strings.Contains(err.Error(), "search_depth") {
		t.Fatalf("err = %v, want search_depth validation error", err)
	}
}

func TestLoadValidatesTimeout(t *testing.T) {
	p := writeTemp(t, `
[engine]
fetch_timeout = "soon"
`)
	_, err := Load(p)
	if err == nil || !strings.Contains(err.Error(), "engine.fetch_timeout") {
		t.Fatalf("err = %v, want timeout validation error", err)
	}
}

func TestResolvePathPrecedence(t *testing.T) {
	t.Setenv("SRCHQ_CONFIG", "")
	p, explicit := ResolvePath("/tmp/flag.toml")
	if !explicit || p != "/tmp/flag.toml" {
		t.Errorf("flag: p = %q explicit = %v", p, explicit)
	}

	t.Setenv("SRCHQ_CONFIG", "/tmp/env.toml")
	p, explicit = ResolvePath("")
	if !explicit || p != "/tmp/env.toml" {
		t.Errorf("env: p = %q explicit = %v", p, explicit)
	}

	t.Setenv("SRCHQ_CONFIG", "")
	p, explicit = ResolvePath("")
	if explicit || !strings.HasSuffix(p, filepath.Join("srchq", "config.toml")) &&
		!strings.Contains(p, "srchq") {
		t.Errorf("default: p = %q explicit = %v", p, explicit)
	}
}

func TestInitFileFailsWhenExists(t *testing.T) {
	p := writeTemp(t, "already here")
	if err := InitFile(p); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("err = %v, want already-exists error", err)
	}
}

func TestLoadValidatesExtractDepth(t *testing.T) {
	p := writeTemp(t, `
[providers.tavily]
extract_depth = "deep"
`)
	_, err := Load(p)
	if err == nil || !strings.Contains(err.Error(), "extract_depth") {
		t.Fatalf("err = %v, want extract_depth validation error", err)
	}
}
