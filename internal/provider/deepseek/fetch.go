package deepseek

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/RenaLio/srchq/internal/fetch"
)

// minDomainGap paces requests to the same host: DeepSeek applies an
// undocumented per-domain QPS limit on top of the account-level 25 QPS,
// and back-to-back reads of one site trip 429s easily.
const minDomainGap = 150 * time.Millisecond

// Fetch consumes paid quota (5 CNY per 1000 successful requests).
func (p *Provider) Metered() bool { return true }

// The fetch endpoint returns web-page text; PDFs are handled by DeepSeek's
// separate document-parsing product, not by this endpoint.
func (p *Provider) SupportsPDF() bool { return false }

type fetchRequest struct {
	URL string `json:"url"`
}

type fetchResponse struct {
	Title   string `json:"title"`
	Content string `json:"content"`
}

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// fetchPacer 记录每个 host 的最近请求时间，实现同域最小间隔。
type fetchPacer struct {
	minGap time.Duration
	mu     sync.Mutex
	lastAt map[string]time.Time
}

// Fetch reads pages one URL at a time (the upstream endpoint is
// single-URL), pacing per domain, and translates each per-call failure
// into that Page's error — a 404 from DeepSeek is a business failure for
// that URL, not a provider outage.
func (p *Provider) Fetch(ctx context.Context, urls []string, maxChars int) ([]fetch.Page, error) {
	pacer := &fetchPacer{minGap: p.minGap(), lastAt: make(map[string]time.Time)}
	pages := make([]fetch.Page, len(urls))
	for i, u := range urls {
		pages[i] = p.fetchOne(ctx, pacer, u, maxChars)
		if ctx.Err() != nil {
			// The overall deadline is gone; mark the rest so callers see
			// why they carry no content.
			for j := i + 1; j < len(urls); j++ {
				pages[j] = fetch.Page{URL: urls[j], Error: fetch.ErrorText(ctx.Err())}
			}
			break
		}
	}
	return pages, nil
}

func (p *Provider) fetchOne(ctx context.Context, pacer *fetchPacer, u string, maxChars int) fetch.Page {
	page := fetch.Page{URL: u, Tier: p.tier(), Format: "markdown"}

	pacer.pace(ctx, u)

	body, err := json.Marshal(fetchRequest{URL: u})
	if err != nil {
		page.Error = fetch.ErrorText(err)
		return page
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.BaseURL, "/")+"/v1/tools/fetch", bytes.NewReader(body))
	if err != nil {
		page.Error = fetch.ErrorText(err)
		return page
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.Client.Do(httpReq)
	if err != nil {
		page.Error = fetch.ErrorText(err)
		return page
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != http.StatusOK {
		page.Error = upstreamError(resp.StatusCode, raw)
		return page
	}

	var parsed fetchResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		page.Error = fmt.Sprintf("deepseek: decode response: %v", err)
		return page
	}

	content := strings.TrimSpace(parsed.Content)
	if content == "" {
		page.Error = "empty content"
		return page
	}
	content, truncated := fetch.Truncate(content, maxChars)
	page.Title = parsed.Title
	page.Content = content
	page.OK = true
	page.Truncated = truncated
	return page
}

// pace sleeps until minGap has passed since the previous request to the
// same host.
func (f *fetchPacer) pace(ctx context.Context, u string) {
	if f.minGap <= 0 {
		return
	}
	host := hostOf(u)
	f.mu.Lock()
	last := f.lastAt[host]
	wait := time.Until(last.Add(f.minGap))
	if wait > 0 {
		f.lastAt[host] = last.Add(f.minGap)
	} else {
		f.lastAt[host] = time.Now()
		wait = 0
	}
	f.mu.Unlock()
	if wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
		}
	}
}

func hostOf(u string) string {
	i := strings.Index(u, "://")
	if i >= 0 {
		u = u[i+3:]
	}
	if j := strings.IndexAny(u, "/?#"); j >= 0 {
		u = u[:j]
	}
	return strings.ToLower(u)
}

// upstreamError extracts the stable error code from DeepSeek's OpenAI-style
// error body, falling back to the message and then to the HTTP status.
func upstreamError(status int, raw []byte) string {
	var eb errorBody
	_ = json.Unmarshal(raw, &eb)
	if eb.Error.Code != "" {
		return eb.Error.Code
	}
	if eb.Error.Message != "" {
		return eb.Error.Message
	}
	return fmt.Sprintf("HTTP %d", status)
}
