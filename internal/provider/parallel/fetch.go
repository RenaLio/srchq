package parallel

import (
	"context"
	"fmt"
	"strings"

	"github.com/RenaLio/srchq/internal/fetch"
	"github.com/RenaLio/srchq/internal/search"
)

const maxBatchURLs = 20

func (p *Provider) SupportsPDF() bool { return p.PDFSupport }
func (p *Provider) Metered() bool     { return true }

type extractRequest struct {
	URLs             []string `json:"urls"`
	AdvancedSettings struct {
		FullContent bool `json:"full_content"`
	} `json:"advanced_settings"`
}

type extractResponse struct {
	Results []struct {
		URL         string `json:"url"`
		Title       string `json:"title"`
		FullContent string `json:"full_content"`
	} `json:"results"`
	Errors []struct {
		URL            string `json:"url"`
		ErrorType      string `json:"error_type"`
		HTTPStatusCode *int   `json:"http_status_code"`
		Content        string `json:"content"`
	} `json:"errors"`
}

func (p *Provider) Fetch(ctx context.Context, urls []string, maxChars int) ([]fetch.Page, error) {
	if !p.Configured() {
		return nil, fetch.ErrNotConfigured
	}
	pages := make([]fetch.Page, len(urls))
	for i, u := range urls {
		pages[i] = fetch.Page{URL: u, Format: "markdown", Tier: "keyed", Error: "parallel: not returned"}
	}
	for start := 0; start < len(urls); start += maxBatchURLs {
		end := start + maxBatchURLs
		if end > len(urls) {
			end = len(urls)
		}
		payload := extractRequest{URLs: urls[start:end]}
		payload.AdvancedSettings.FullContent = true
		var parsed extractResponse
		if err := p.post(ctx, "/v1/extract", payload, &parsed); err != nil {
			for i := start; i < end; i++ {
				pages[i].Error = fetch.ErrorText(err)
			}
			continue
		}
		returned := make(map[string]fetch.Page, len(parsed.Results)+len(parsed.Errors))
		for _, item := range parsed.Results {
			pg := fetch.Page{URL: item.URL, Title: item.Title, Format: "markdown", Tier: "keyed"}
			if strings.TrimSpace(item.FullContent) == "" {
				pg.Error = "parallel: empty or missing full_content"
			} else {
				pg.Content, pg.Truncated = fetch.Truncate(item.FullContent, maxChars)
				pg.OK = true
			}
			returned[item.URL] = pg
		}
		for _, item := range parsed.Errors {
			message := "parallel: " + item.ErrorType
			if item.HTTPStatusCode != nil {
				message += fmt.Sprintf(" (HTTP %d)", *item.HTTPStatusCode)
			}
			if item.Content != "" {
				message += ": " + search.Truncate(item.Content, 512)
			}
			returned[item.URL] = fetch.Page{URL: item.URL, Error: message, Format: "markdown", Tier: "keyed"}
		}
		for i := start; i < end; i++ {
			if pg, ok := returned[urls[i]]; ok {
				pages[i] = pg
			}
		}
	}
	return pages, nil
}
