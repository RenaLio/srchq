package tavily

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"

	"srchq/internal/fetch"
	"srchq/internal/pool"
)

const (
	// DefaultBaseURL is the Tavily API base URL.
	DefaultBaseURL = "https://api.tavily.com"

	// Presets likely to move into the global config later.
	defaultFormat       = "markdown" // "text" or "markdown"
	defaultExtractDepth = "basic"
	defaultMaxBatch     = 20
	defaultChunkWorkers = 2
)

// API-fixed protocol constants; not config material.
const (
	accessModeHeader  = "X-Tavily-Access-Mode"
	accessModeKeyless = "keyless"
	authScheme        = "Bearer"
)

type Provider struct {
	APIKey       string
	BaseURL      string
	ExtractDepth string
	// PDFSupport is the configurable PDF capability flag (config key
	// supports_pdf). The code default is false: Tavily's extract endpoint
	// answers PDF URLs with binary garbage marked as success (observed).
	PDFSupport bool
	Client     *http.Client
}

func New(apiKey string) *Provider {
	return &Provider{
		APIKey:       apiKey,
		BaseURL:      DefaultBaseURL,
		ExtractDepth: defaultExtractDepth,
		Client:       &http.Client{},
	}
}

func (p *Provider) Name() string { return "tavily" }

func (p *Provider) SupportsPDF() bool { return p.PDFSupport }

// Fetch consumes remote quota (keyed credits or keyless shared pool).
func (p *Provider) Metered() bool { return true }

// depth returns the effective extract depth, falling back to the preset
// when the field is left empty.
func (p *Provider) depth() string {
	if strings.TrimSpace(p.ExtractDepth) == "" {
		return defaultExtractDepth
	}
	return p.ExtractDepth
}

func (p *Provider) tier() string {
	access := accessModeKeyless
	if p.APIKey != "" {
		access = "keyed"
	}
	return access + "_" + p.depth()
}

// Extract works keyless within a fair-use rate limit, so the provider is
// always usable; the key only upgrades the request to a keyed account.
func (p *Provider) Configured() bool { return true }

type extractRequest struct {
	URLs         []string `json:"urls"`
	Format       string   `json:"format"`
	ExtractDepth string   `json:"extract_depth"`
}

type extractResponse struct {
	Results []struct {
		URL        string `json:"url"`
		RawContent string `json:"raw_content"`
	} `json:"results"`
	FailedResults []struct {
		URL   string `json:"url"`
		Error string `json:"error"`
	} `json:"failed_results"`
}

func (p *Provider) Fetch(ctx context.Context, urls []string, maxChars int) ([]fetch.Page, error) {
	if len(urls) <= defaultMaxBatch {
		return p.extract(ctx, urls, maxChars)
	}

	chunks := make([][]string, 0, (len(urls)+defaultMaxBatch-1)/defaultMaxBatch)
	for i := 0; i < len(urls); i += defaultMaxBatch {
		end := i + defaultMaxBatch
		if end > len(urls) {
			end = len(urls)
		}
		chunks = append(chunks, urls[i:end])
	}

	results := make([][]fetch.Page, len(chunks))
	errs := make([]error, len(chunks))
	pool.New(defaultChunkWorkers).Run(len(chunks), func(i int) {
		pages, err := p.extract(ctx, chunks[i], maxChars)
		results[i] = pages
		errs[i] = err
	})

	var out []fetch.Page
	var firstErr error
	for i := range chunks {
		if errs[i] != nil {
			if firstErr == nil {
				firstErr = errs[i]
			}
			continue
		}
		out = append(out, results[i]...)
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

func (p *Provider) extract(ctx context.Context, urls []string, maxChars int) ([]fetch.Page, error) {
	body, err := json.Marshal(extractRequest{
		URLs:         urls,
		Format:       defaultFormat,
		ExtractDepth: p.depth(),
	})
	if err != nil {
		return nil, err
	}

	endpoint := strings.TrimRight(p.BaseURL, "/") + "/extract"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if p.APIKey != "" {
		httpReq.Header.Set("Authorization", authScheme+" "+p.APIKey)
	} else {
		httpReq.Header.Set(accessModeHeader, accessModeKeyless)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.Client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("tavily: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("tavily: read response: %w", err)
	}
	var parsed extractResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("tavily: decode response: %w", err)
	}

	out := make([]fetch.Page, 0, len(parsed.Results)+len(parsed.FailedResults))
	tier := p.tier()
	for _, r := range parsed.Results {
		content := strings.TrimSpace(r.RawContent)
		if content == "" {
			out = append(out, fetch.Page{URL: r.URL, OK: false, Error: "empty content", Tier: tier})
			continue
		}
		content, truncated := fetch.Truncate(content, maxChars)
		out = append(out, fetch.Page{
			URL:       r.URL,
			Content:   content,
			OK:        true,
			Format:    defaultFormat,
			Truncated: truncated,
			Tier:      tier,
		})
	}
	for _, r := range parsed.FailedResults {
		msg := strings.TrimSpace(r.Error)
		if msg == "" {
			msg = "extract failed"
		}
		out = append(out, fetch.Page{URL: r.URL, OK: false, Error: msg, Tier: tier})
	}
	return out, nil
}
