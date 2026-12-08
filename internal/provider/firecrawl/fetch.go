package firecrawl

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/RenaLio/srchq/internal/fetch"
	"github.com/RenaLio/srchq/internal/pool"
)

const fetchWorkers = 3

func (p *Provider) Metered() bool     { return true }
func (p *Provider) SupportsPDF() bool { return p.PDFSupport }

type scrapeResponse struct {
	Success bool   `json:"success"`
	Error   string `json:"error"`
	Data    *struct {
		Markdown string `json:"markdown"`
		Metadata struct {
			Title      string `json:"title"`
			SourceURL  string `json:"sourceURL"`
			URL        string `json:"url"`
			StatusCode int    `json:"statusCode"`
			NumPages   int    `json:"numPages"`
			TotalPages int    `json:"totalPages"`
			Error      string `json:"error"`
		} `json:"metadata"`
	} `json:"data"`
}

func (p *Provider) Fetch(ctx context.Context, urls []string, maxChars int) ([]fetch.Page, error) {
	pages := make([]fetch.Page, len(urls))
	pool.New(fetchWorkers).Run(len(urls), func(i int) { pages[i] = p.fetchOne(ctx, urls[i], maxChars) })
	return pages, nil
}

func (p *Provider) fetchOne(ctx context.Context, rawURL string, maxChars int) fetch.Page {
	page := fetch.Page{URL: rawURL, Tier: p.tier(), Format: "markdown"}
	payload, err := json.Marshal(map[string]any{
		"url":             rawURL,
		"formats":         []string{"markdown"},
		"onlyMainContent": true,
	})
	if err != nil {
		page.Error = fetch.ErrorText(err)
		return page
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.BaseURL, "/")+"/v2/scrape", bytes.NewReader(payload))
	if err != nil {
		page.Error = fetch.ErrorText(err)
		return page
	}
	req.Header.Set("Content-Type", "application/json")
	if p.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		page.Error = fetch.ErrorText(err)
		return page
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		page.Error = fmt.Sprintf("firecrawl: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
		return page
	}
	var parsed scrapeResponse
	if err := json.UnmarshalRead(io.LimitReader(resp.Body, 32<<20), &parsed); err != nil {
		page.Error = fmt.Sprintf("firecrawl: decode response: %v", err)
		return page
	}
	if !parsed.Success || parsed.Data == nil {
		page.Error = "firecrawl: " + parsed.Error
		return page
	}
	content := parsed.Data.Markdown
	if strings.TrimSpace(content) == "" {
		page.Error = "firecrawl: empty content"
		return page
	}
	page.Title = parsed.Data.Metadata.Title
	page.Content, page.Truncated = fetch.Truncate(content, maxChars)
	page.Truncated = page.Truncated || parsed.Data.Metadata.TotalPages > parsed.Data.Metadata.NumPages
	page.OK = true
	if parsed.Data.Metadata.StatusCode >= 400 {
		page.Error = fmt.Sprintf("firecrawl: source HTTP %d", parsed.Data.Metadata.StatusCode)
		page.OK = false
	}
	if parsed.Data.Metadata.Error != "" {
		page.Error = "firecrawl: " + parsed.Data.Metadata.Error
		page.OK = false
	}
	return page
}
