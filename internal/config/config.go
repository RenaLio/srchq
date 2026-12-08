// Package config loads and validates the srchq config file. It is the only
// place in the codebase that touches the file; callers receive a fully
// defaulted Config and merge it with flags/env themselves.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// ResolvePath returns the config file path and whether it was explicitly
// specified (--config flag wins over SRCHQ_CONFIG over the XDG-style default).
// The default is ~/.config/srchq/config.toml on all platforms (XDG_CONFIG_HOME
// is honored when set).
func ResolvePath(explicit string) (string, bool) {
	if explicit != "" {
		return explicit, true
	}
	if v := os.Getenv("SRCHQ_CONFIG"); v != "" {
		return v, true
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "srchq.toml", false
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "srchq", "config.toml"), false
}

type Config struct {
	Providers Providers `toml:"providers"`
	Defaults  Defaults  `toml:"defaults"`
	Engine    Engine    `toml:"engine"`
}

type Providers struct {
	Tavily    TavilyConfig    `toml:"tavily"`
	Exa       ExaConfig       `toml:"exa"`
	Keenable  KeenableConfig  `toml:"keenable"`
	DeepSeek  DeepSeekConfig  `toml:"deepseek"`
	Brave     BraveConfig     `toml:"brave"`
	AnySearch AnySearchConfig `toml:"anysearch"`
	SearXNG   SearXNGConfig   `toml:"searxng"`
	Firecrawl FirecrawlConfig `toml:"firecrawl"`
	Parallel  ParallelConfig  `toml:"parallel"`
	Local     LocalConfig     `toml:"local"`
}

type ParallelConfig struct {
	Key         string `toml:"key"`
	BaseURL     string `toml:"base_url"`
	SupportsPDF *bool  `toml:"supports_pdf"`
}

type FirecrawlConfig struct {
	Key         string `toml:"key"`
	BaseURL     string `toml:"base_url"`
	SupportsPDF *bool  `toml:"supports_pdf"`
}

type SearXNGConfig struct {
	BaseURL string `toml:"base_url"`
}

type AnySearchConfig struct {
	Key     string `toml:"key"`
	BaseURL string `toml:"base_url"`
}

type BraveConfig struct {
	Key     string `toml:"key"`
	BaseURL string `toml:"base_url"`
}

type TavilyConfig struct {
	Key          string `toml:"key"`
	BaseURL      string `toml:"base_url"`
	SearchDepth  string `toml:"search_depth"`
	ExtractDepth string `toml:"extract_depth"`
	SupportsPDF  *bool  `toml:"supports_pdf"`
}

type ExaConfig struct {
	Key         string `toml:"key"`
	BaseURL     string `toml:"base_url"`
	MCPURL      string `toml:"mcp_url"`
	SupportsPDF *bool  `toml:"supports_pdf"`
}

type KeenableConfig struct {
	Key         string `toml:"key"`
	BaseURL     string `toml:"base_url"`
	SupportsPDF *bool  `toml:"supports_pdf"`
}

type DeepSeekConfig struct {
	Key     string `toml:"key"`
	BaseURL string `toml:"base_url"`
}

type LocalConfig struct {
	UserAgent    string `toml:"user_agent"`
	AllowPrivate *bool  `toml:"allow_private"`
	SupportsPDF  *bool  `toml:"supports_pdf"`
}

type Defaults struct {
	SearchLimit int      `toml:"search_limit"`
	SearchOrder []string `toml:"search_order"`
	FetchOrder  []string `toml:"fetch_order"`
}

type Engine struct {
	SearchTimeout string `toml:"search_timeout"`
	FetchTimeout  string `toml:"fetch_timeout"`
	Concurrency   int    `toml:"concurrency"`
	// MaxTryFetchProviders caps the metered (remote) providers a single
	// fetch may try; local never counts toward the cap. 0 = default 3.
	MaxTryFetchProviders int `toml:"max_try_fetch_providers"`
}

var validSearchDepths = map[string]bool{
	"basic": true, "advanced": true, "fast": true, "ultra-fast": true,
}

var validExtractDepths = map[string]bool{
	"basic": true, "advanced": true,
}

// Load reads the TOML file at path. A missing file yields the built-in
// defaults; parse or validation errors are returned. Unknown keys are
// rejected so typos never silently do nothing.
func Load(path string) (*Config, error) {
	cfg := DefaultConfig()

	md, err := toml.DecodeFile(path, cfg)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, err
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		names := make([]string, 0, len(undecoded))
		for _, k := range undecoded {
			names = append(names, k.String())
		}
		return nil, fmt.Errorf("unknown config keys: %s", strings.Join(names, ", "))
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	cfg.fillDefaults()
	return cfg, nil
}

func DefaultConfig() *Config {
	t := true
	cfg := &Config{
		Defaults: Defaults{
			SearchLimit: 10,
			SearchOrder: []string{"exa", "keenable", "tavily", "deepseek", "brave", "anysearch", "searxng", "firecrawl", "parallel"},
			FetchOrder:  []string{"exa", "keenable", "tavily", "deepseek", "anysearch", "firecrawl", "parallel", "local"},
		},
		Engine: Engine{
			SearchTimeout:        "90s",
			FetchTimeout:         "90s",
			Concurrency:          4,
			MaxTryFetchProviders: 3,
		},
	}
	cfg.Providers.Local.AllowPrivate = &t
	return cfg
}

func (c *Config) validate() error {
	if c.Defaults.SearchLimit < 0 {
		return fmt.Errorf("defaults.search_limit must be >= 0")
	}
	if c.Engine.Concurrency < 0 {
		return fmt.Errorf("engine.concurrency must be >= 0")
	}
	for name, v := range map[string]string{
		"engine.search_timeout": c.Engine.SearchTimeout,
		"engine.fetch_timeout":  c.Engine.FetchTimeout,
	} {
		if v != "" {
			if _, err := time.ParseDuration(v); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	if d := c.Providers.Tavily.SearchDepth; d != "" && !validSearchDepths[d] {
		return fmt.Errorf("providers.tavily.search_depth %q (want basic, advanced, fast or ultra-fast)", d)
	}
	if d := c.Providers.Tavily.ExtractDepth; d != "" && !validExtractDepths[d] {
		return fmt.Errorf("providers.tavily.extract_depth %q (want basic or advanced)", d)
	}
	return nil
}

func (c *Config) fillDefaults() {
	if c.Defaults.SearchLimit == 0 {
		c.Defaults.SearchLimit = 10
	}
	if len(c.Defaults.SearchOrder) == 0 {
		c.Defaults.SearchOrder = []string{"exa", "keenable", "tavily", "deepseek", "brave", "anysearch", "searxng", "firecrawl", "parallel"}
	}
	if len(c.Defaults.FetchOrder) == 0 {
		c.Defaults.FetchOrder = []string{"exa", "keenable", "tavily", "deepseek", "anysearch", "firecrawl", "parallel", "local"}
	}
	if c.Engine.SearchTimeout == "" {
		c.Engine.SearchTimeout = "90s"
	}
	if c.Engine.FetchTimeout == "" {
		c.Engine.FetchTimeout = "90s"
	}
	if c.Engine.Concurrency == 0 {
		c.Engine.Concurrency = 4
	}
	if c.Engine.MaxTryFetchProviders == 0 {
		c.Engine.MaxTryFetchProviders = 3
	}
	if c.Providers.Local.AllowPrivate == nil {
		t := true
		c.Providers.Local.AllowPrivate = &t
	}
}

const initTemplate = `# srchq configuration. Docs: srchq config path, then edit the file by hand.
#
# Keys are commented out: fill them in to enable keyed-only providers or
# upgrade quota on keyless providers. Leaving them commented keeps the
# keyless fallback working. Full docs: config.toml.example.

[providers.tavily]
# key = "tvly-xxx"
#     申请：https://app.tavily.com（免费 1,000 credits/月）
# base_url = "https://api.tavily.com"
# search_depth = "basic"
#     可选：basic | advanced | fast | ultra-fast（advanced 消耗 2 credits/次）
# extract_depth = "basic"
#     可选：basic | advanced（advanced 消耗 2 credits/5 成功 URL）
# supports_pdf = false
#     默认：false（tavily extract 对 PDF 会把二进制垃圾标成成功，实测；
#     上游修复后无需改代码，在这里开 true 即可）

[providers.exa]
# key = "exa-xxx"
#     默认：无（fetch/search 走托管 MCP 匿名调用，免费但有限流）
#     申请：https://dashboard.exa.ai/api-keys（免费 $10 credits/月）
# base_url = "https://api.exa.ai"
# mcp_url = "https://mcp.exa.ai/mcp?tools=web_search_exa,web_fetch_exa,web_search_advanced_exa"
#     显式 tools 列表会替换默认工具集，自定义时务必带全
# supports_pdf = true

[providers.keenable]
# key = "keen_xxx"
#     默认：无（search/fetch 走 /public 端点匿名调用，per-IP 共享池
#     1,000 次/小时）；申请：控制台创建或 device login，免费 key 100k 请求/月
# base_url = "https://api.keenable.ai"
# supports_pdf = true

[providers.parallel]
# key = "parallel-api-key"
#     默认：无（Search/Extract 仅 keyed，需要 PARALLEL_API_KEY）；usage 需要独立 Account OAuth token
# base_url = "https://api.parallel.ai"
# supports_pdf = true

[providers.firecrawl]
# key = "fc-YOUR-API-KEY"
#     默认：无（search/fetch 可用 keyless，有按 IP 的动态额度限制）
#     FIRECRAWL_API_KEY 优先于此配置；usage 需要 key
# base_url = "https://api.firecrawl.dev"
# supports_pdf = true

[providers.searxng]
# base_url = "http://localhost:8080"
#     默认：无，需配置启用 JSON 输出的 SearXNG 实例；仅用于 search

[providers.anysearch]
# key = "your-anysearch-key"
#     默认：无（匿名每 IP 每天 20 次，UTC 00:00 重置）；ANYSEARCH_API_KEY 优先
# base_url = "https://api.anysearch.com"
#     search/fetch 共用认证与端点，端点 URL 只从配置文件读取

[providers.brave]
# key = "BSA-xxx"
#     申请：https://api-dashboard.search.brave.com/app/keys
#     Brave Web Search API 需要 key，仅用于 search
# base_url = "https://api.search.brave.com"
#     默认：https://api.search.brave.com

[providers.deepseek]
# key = "sk-xxx"
#     默认：无（tools API 仅 keyed，无 key 时不发请求，轮到时返回 not configured）
#     计费：search/fetch 均 5 元/1000 次成功请求，失败不计费
# base_url = "https://api.deepseek.com"

[providers.local]
# user_agent = "chrome"
#     可选：chrome | curl | srchq | 任意自定义串
# allow_private = true
#     默认：true（允许抓取内网地址——本地 CLI 的设计；拦截逻辑尚未实现）
# supports_pdf = false

[defaults]
search_limit = 10
search_order = ["exa", "keenable", "tavily", "deepseek", "brave", "anysearch", "searxng", "firecrawl", "parallel"]
fetch_order = ["exa", "keenable", "tavily", "deepseek", "anysearch", "firecrawl", "parallel", "local"]

[engine]
search_timeout = "90s"
fetch_timeout = "90s"
concurrency = 4
max_try_fetch_providers = 3
`

// InitFile writes the template to path. It fails if the file exists.
func InitFile(path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("config file already exists: %s", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(initTemplate), 0o600)
}
