package keenable

import (
	"net/http"
	"strings"
	"time"
)

const DefaultBaseURL = "https://api.keenable.ai"

// Keyless requests must name the calling app (upstream requirement);
// missing header returns 400 missing_app_title.
const appTitle = "srchq"

// Provider 同时实现 search.Provider（POST /v1/search[/public]）与
// fetch.Provider（POST /v1/fetch[/public]）。keyless 为一等公民设计：
// 专门的 public 端点 + 应用标识头；key 走 X-API-Key 升级配额。
type Provider struct {
	APIKey  string
	BaseURL string
	Client  *http.Client
}

func New(apiKey string) *Provider {
	return &Provider{
		APIKey:  apiKey,
		BaseURL: DefaultBaseURL,
		Client:  &http.Client{Timeout: 15 * time.Second},
	}
}

func (p *Provider) Name() string { return "keenable" }

// Search and fetch have dedicated public endpoints, so the provider is
// always usable; the key only upgrades quota (100k requests/month free).
func (p *Provider) Configured() bool { return true }

func (p *Provider) tier() string {
	if p.APIKey != "" {
		return "keyed"
	}
	return "keyless"
}

// endpoint 返回带认证形态的路径：keyed 用 /v1/<op>，keyless 用 /v1/<op>/public。
func (p *Provider) endpoint(op string) string {
	ep := strings.TrimRight(p.BaseURL, "/") + "/v1/" + op
	if p.APIKey == "" {
		ep += "/public"
	}
	return ep
}

// authorize 为请求设置认证头：keyed 走 X-API-Key，keyless 走应用标识头。
func (p *Provider) authorize(httpReq *http.Request) {
	if p.APIKey != "" {
		httpReq.Header.Set("X-API-Key", p.APIKey)
	} else {
		httpReq.Header.Set("X-Keenable-Title", appTitle)
	}
}
