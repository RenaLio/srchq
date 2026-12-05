package exa

import (
	"net/http"
	"time"
)

const (
	DefaultBaseURL = "https://api.exa.ai"
	// The hosted MCP server enables only the default tools unless an explicit
	// ?tools= list is given, so the default URL opts in to the advanced
	// search tool; the list also keeps web_fetch_exa for the fetch side.
	// Search and fetch share this config value.
	DefaultMCPURL = "https://mcp.exa.ai/mcp?tools=web_search_exa,web_fetch_exa,web_search_advanced_exa"
)

const (
	mcpToolSearch = "web_search_advanced_exa"
	mcpToolFetch  = "web_fetch_exa"

	tierKeyed   = "keyed"
	tierKeyless = "keyless"
)

// Provider 同时实现 search.Provider（keyed REST /search + keyless MCP
// web_search_advanced_exa）与 fetch.Provider（keyed REST /contents +
// keyless MCP web_fetch_exa）。REST 只认 key；keyless 仅 MCP 通道支持。
type Provider struct {
	APIKey     string
	BaseURL    string // keyed REST 端点
	MCPURL     string // keyless MCP 端点（search/fetch 共用）
	PDFSupport bool   // fetch 侧：supports_pdf 配置可覆盖
	Client     *http.Client
}

func New(apiKey string) *Provider {
	return &Provider{
		APIKey:     apiKey,
		BaseURL:    DefaultBaseURL,
		MCPURL:     DefaultMCPURL,
		PDFSupport: true,
		Client:     &http.Client{Timeout: 15 * time.Second},
	}
}

func (p *Provider) Name() string { return "exa" }

// REST requires an API key, but the hosted MCP server works keyless with
// rate limits, so both surfaces are always usable.
func (p *Provider) Configured() bool { return true }

func (p *Provider) tier() string {
	if p.APIKey != "" {
		return tierKeyed
	}
	return tierKeyless
}
