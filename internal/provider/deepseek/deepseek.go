package deepseek

import (
	"net/http"
	"strings"
	"time"
)

const DefaultBaseURL = "https://api.deepseek.com"

// maxQueryRunes is the upstream hard limit on the query field: 1-128
// Unicode characters, operators included.
const maxQueryRunes = 128

// Provider 同时实现 search.Provider（POST /v1/tools/search）与
// fetch.Provider（POST /v1/tools/fetch）。上游仅 keyed：无 keyless/匿名
// 通道，无 key 时 Configured()=false 被引擎跳过。
type Provider struct {
	APIKey  string
	BaseURL string
	Client  *http.Client
	// MinGap 覆盖同域最小间隔；0 = 默认 minDomainGap。测试可置 0 关闭限速。
	MinGap time.Duration
}

func New(apiKey string) *Provider {
	return &Provider{
		APIKey:  apiKey,
		BaseURL: DefaultBaseURL,
		Client:  &http.Client{Timeout: 15 * time.Second},
	}
}

func (p *Provider) Name() string { return "deepseek" }

// DeepSeek's tools API is keyed-only: no anonymous channel exists.
func (p *Provider) Configured() bool { return strings.TrimSpace(p.APIKey) != "" }

func (p *Provider) tier() string { return "keyed" }

func (p *Provider) minGap() time.Duration {
	if p.MinGap != 0 {
		return p.MinGap
	}
	return minDomainGap
}
