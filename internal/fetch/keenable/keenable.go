package keenable

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"

	"srchq/internal/fetch"
)

const DefaultBaseURL = "https://api.keenable.ai"

// Keyless requests must name the calling app (upstream requirement);
// missing header returns 400 missing_app_title.
const appTitle = "srchq"

type Provider struct {
	APIKey  string
	BaseURL string
	// PDFSupport is the configurable PDF capability flag (config key
	// supports_pdf). The code default is true: upstream docs say "PDFs
	// and other text documents come back as markdown too".
	PDFSupport bool
	Client     *http.Client
}

func New(apiKey string) *Provider {
	return &Provider{
		APIKey:     apiKey,
		BaseURL:    DefaultBaseURL,
		PDFSupport: true,
		Client:     &http.Client{},
	}
}

func (p *Provider) Name() string { return "keenable" }

// Fetch has a dedicated public endpoint (up to 10 URLs per call, matching
// the CLI-wide cap), so the provider is always usable.
func (p *Provider) Configured() bool { return true }

func (p *Provider) SupportsPDF() bool { return p.PDFSupport }

// Fetch consumes remote quota (keyed credits or keyless shared pool).
func (p *Provider) Metered() bool { return true }

type fetchRequest struct {
	URLs    []string      `json:"urls"`
	Content *fetchContent `json:"content,omitempty"`
}

type fetchContent struct {
	MaxChars int `json:"max_chars,omitempty"`
}

type fetchResponse struct {
	Results []struct {
		URL       string `json:"url"`
		Title     string `json:"title"`
		Content   string `json:"content"`
		Truncated bool   `json:"truncated"`
		Error     *struct {
			Status  int    `json:"status"`
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	} `json:"results"`
}

func (p *Provider) Fetch(ctx context.Context, urls []string, maxChars int) ([]fetch.Page, error) {
	req := fetchRequest{URLs: urls}
	// With no cap requested, leave the upstream default (50,000 chars per
	// page) in place and keep its truncated flag.
	if maxChars > 0 {
		req.Content = &fetchContent{MaxChars: maxChars}
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	endpoint := strings.TrimRight(p.BaseURL, "/") + "/v1/fetch"
	if strings.TrimSpace(p.APIKey) == "" {
		endpoint += "/public"
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	p.authorize(httpReq)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.Client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("keenable: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("keenable: read response: %w", err)
	}
	var parsed fetchResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("keenable: decode response: %w", err)
	}
	if len(parsed.Results) != len(urls) {
		return nil, fmt.Errorf("keenable: got %d results for %d urls", len(parsed.Results), len(urls))
	}

	tier := p.tier()
	out := make([]fetch.Page, 0, len(urls))
	for i, r := range parsed.Results {
		// results[i] maps to urls[i] by order; the response URL may carry
		// the post-redirect address, so the sent URL is what we report.
		page := fetch.Page{URL: urls[i], Tier: tier}
		if r.Error != nil {
			msg := strings.TrimSpace(r.Error.Code)
			if msg == "" {
				msg = strings.TrimSpace(r.Error.Message)
			}
			if msg == "" {
				msg = "fetch failed"
			}
			page.Error = msg
			out = append(out, page)
			continue
		}
		content := strings.TrimSpace(r.Content)
		if content == "" {
			page.Error = "empty content"
			out = append(out, page)
			continue
		}
		content, truncated := fetch.Truncate(content, maxChars)
		page.Title = r.Title
		page.Content = content
		page.OK = true
		page.Format = "markdown"
		page.Truncated = truncated || r.Truncated
		out = append(out, page)
	}
	return out, nil
}

func (p *Provider) tier() string {
	if strings.TrimSpace(p.APIKey) != "" {
		return "keyed"
	}
	return "keyless"
}

// authorize authenticates the request: API key on the keyed endpoint,
// app-title header on the public (keyless) endpoint.
func (p *Provider) authorize(httpReq *http.Request) {
	if strings.TrimSpace(p.APIKey) != "" {
		httpReq.Header.Set("X-API-Key", p.APIKey)
	} else {
		httpReq.Header.Set("X-Keenable-Title", appTitle)
	}
}
