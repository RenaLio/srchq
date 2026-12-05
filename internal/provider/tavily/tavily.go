package tavily

import (
	"net/http"
	"time"
)

const DefaultBaseURL = "https://api.tavily.com"

// API 协议常量，非配置物料。
const (
	accessModeHeader  = "X-Tavily-Access-Mode"
	accessModeKeyless = "keyless"
	authScheme        = "Bearer"
)

// Provider 同时实现 search.Provider（POST /search）与
// fetch.Provider（POST /extract）：两个领域共享同一份认证与连接配置。
type Provider struct {
	APIKey  string
	BaseURL string
	Client  *http.Client

	// search 侧
	SearchDepth string

	// fetch 侧
	ExtractDepth string
	PDFSupport   bool
}

func New(apiKey string) *Provider {
	return &Provider{
		APIKey:       apiKey,
		BaseURL:      DefaultBaseURL,
		Client:       &http.Client{Timeout: 15 * time.Second},
		SearchDepth:  "basic",
		ExtractDepth: "basic",
	}
}

func (p *Provider) Name() string { return "tavily" }

// Search 和 Extract 都 keyless 可用（fair-use 限流），两个领域恒可用；
// key 只是把请求升级到 keyed 账户额度。
func (p *Provider) Configured() bool { return true }

// access 判定本次请求走 keyed 还是 keyless。
func (p *Provider) access() string {
	if p.APIKey != "" {
		return "keyed"
	}
	return accessModeKeyless
}

// authorize 为请求设置认证头：keyed 走 Bearer，keyless 走访问模式头。
func (p *Provider) authorize(httpReq *http.Request) {
	if p.access() == "keyed" {
		httpReq.Header.Set("Authorization", authScheme+" "+p.APIKey)
	} else {
		httpReq.Header.Set(accessModeHeader, accessModeKeyless)
	}
}
