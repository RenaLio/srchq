package anysearch

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/RenaLio/srchq/internal/fetch"
	"github.com/RenaLio/srchq/internal/pool"
)

const (
	defaultFetchWorkers  = 3
	fetchRequestInterval = 200 * time.Millisecond
	upstreamMaxChars     = 50000
)

func (p *Provider) Metered() bool     { return true }
func (p *Provider) SupportsPDF() bool { return false }

type extractResponse struct {
	Code      *int   `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
	Data      *struct {
		URL     string `json:"url"`
		Title   string `json:"title"`
		Content string `json:"content"`
	} `json:"data"`
}

func (p *Provider) Fetch(ctx context.Context, urls []string, maxChars int) ([]fetch.Page, error) {
	pages := make([]fetch.Page, len(urls))
	ticker := time.NewTicker(fetchRequestInterval)
	defer ticker.Stop()
	pool.New(defaultFetchWorkers).Run(len(urls), func(i int) {
		select {
		case <-ctx.Done():
			pages[i] = fetch.Page{URL: urls[i], Error: fetch.ErrorText(ctx.Err())}
			return
		case <-ticker.C:
		}
		pages[i] = p.extract(ctx, urls[i], maxChars)
	})
	return pages, nil
}

func (p *Provider) extract(ctx context.Context, url string, maxChars int) fetch.Page {
	page := fetch.Page{URL: url, Tier: "keyless", Format: "text"}
	if p.APIKey != "" {
		page.Tier = "keyed"
	}
	body, err := json.Marshal(struct {
		URL string `json:"url"`
	}{URL: url})
	if err != nil {
		page.Error = fetch.ErrorText(err)
		return page
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.BaseURL, "/")+"/v1/extract", bytes.NewReader(body))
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
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		page.Error = fmt.Sprintf("anysearch: HTTP %d; request_id=%s: %s", resp.StatusCode, resp.Header.Get("X-Request-ID"), strings.TrimSpace(string(detail)))
		return page
	}
	var parsed extractResponse
	if err := json.UnmarshalRead(io.LimitReader(resp.Body, 1<<20), &parsed); err != nil {
		page.Error = fmt.Sprintf("anysearch: decode extract response: %v", err)
		return page
	}
	if parsed.Code == nil || *parsed.Code != 0 || parsed.Data == nil {
		page.Error = fmt.Sprintf("anysearch: unsuccessful extract response; request_id=%s: %s", parsed.RequestID, parsed.Message)
		return page
	}
	if strings.TrimSpace(parsed.Data.Content) == "" {
		page.Error = "anysearch: empty content"
		return page
	}
	content := parsed.Data.Content
	page.Truncated = utf8.RuneCountInString(content) >= upstreamMaxChars || strings.HasSuffix(strings.TrimSpace(content), "...(content truncated)")
	var truncated bool
	page.Content, truncated = fetch.Truncate(content, maxChars)
	page.Truncated = page.Truncated || truncated
	page.Title = parsed.Data.Title
	page.OK = true
	return page
}
