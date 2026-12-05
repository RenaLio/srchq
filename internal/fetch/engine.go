package fetch

import (
	"context"
	"fmt"
	nurl "net/url"
	"strings"
	"time"
)

// defaultMaxTryProviders caps how many metered (remote) providers a single
// Fetch may try; the config key max_try_fetch_providers overrides it.
// Non-metered providers (local) never count toward the cap, so the
// "local as last resort" guarantee holds no matter how long the chain is.
const defaultMaxTryProviders = 3

// pdfUnsupported is the honest-failure error for PDF URLs that no provider
// in the chain can handle.
const pdfUnsupported = "PDF extraction not supported"

// looksLikePDF reports whether the URL points at a PDF by its path suffix.
func looksLikePDF(u string) bool {
	s := u
	if parsed, err := nurl.Parse(u); err == nil && parsed.Path != "" {
		s = parsed.Path
	}
	return len(s) >= 4 && strings.EqualFold(s[len(s)-4:], ".pdf")
}

// rejectPDFMagic converts pages whose content is actually raw PDF bytes
// into failures, so the fallback chain gets a chance instead of handing
// binary garbage to the caller marked as success.
func rejectPDFMagic(pages []Page) {
	for i := range pages {
		pg := &pages[i]
		if pg.OK && strings.HasPrefix(strings.TrimSpace(pg.Content), "%PDF-") {
			pg.OK = false
			pg.Error = pdfUnsupported
			pg.Content = ""
		}
	}
}

type Engine struct {
	providers []Provider
	// MaxTryProviders overrides defaultMaxTryProviders; 0 uses the default.
	MaxTryProviders int
}

func New(providers []Provider) *Engine {
	return &Engine{providers: providers}
}

type tracked struct {
	url      string
	attempts []Attempt
	page     *Page
	source   string
	lastErr  string
}

func (e *Engine) Fetch(ctx context.Context, urls []string, maxChars int, order []string, only string, trace bool) (Response, error) {
	resp := Response{URLs: urls}

	if only != "" {
		return e.fetchOnly(ctx, resp, urls, maxChars, only, trace)
	}

	providers, err := e.resolveProviders(order)
	if err != nil {
		return resp, err
	}

	items := make([]*tracked, len(urls))
	for i, u := range urls {
		items[i] = &tracked{url: u}
	}
	remaining := len(urls) - failUnhandledPDFs(items, chainSupportsPDF(providers))

	// 计量型 provider（消耗远程配额）按实际尝试计数，超过 cap 的静默跳过；
	// 非计量 provider（local）不占名额，永远可试——"最终兜底"是结构保证。
	capCount := e.MaxTryProviders
	if capCount <= 0 {
		capCount = defaultMaxTryProviders
	}
	attempted := 0
	for _, p := range providers {
		if remaining == 0 {
			break
		}
		if p.Metered() && attempted >= capCount {
			continue
		}
		if !p.Configured() {
			for _, t := range items {
				if t.page != nil {
					continue
				}
				t.attempts = append(t.attempts, Attempt{Provider: p.Name(), Error: "not configured"})
				t.lastErr = "not configured"
			}
			continue
		}
		if p.Metered() {
			attempted++
		}

		pending := pendingURLs(items)
		if len(pending) == 0 {
			break
		}
		pending = splitByPDFCapability(p, pending)
		if len(pending) == 0 {
			// PDF URLs only, and this provider cannot handle them —
			// don't burn quota or record trace noise.
			continue
		}

		start := time.Now()
		pages, err := p.Fetch(ctx, pending, maxChars)
		latency := time.Since(start).Milliseconds()
		rejectPDFMagic(pages)
		remaining -= mergeFetchRound(items, p.Name(), pages, err, latency)
	}

	resp.Pages = buildPages(items, trace)
	return resp, nil
}

func (e *Engine) fetchOnly(ctx context.Context, resp Response, urls []string, maxChars int, only string, trace bool) (Response, error) {
	p := e.find(only)
	if p == nil {
		return resp, fmt.Errorf("unknown provider %q", only)
	}

	items := make([]*tracked, len(urls))
	for i, u := range urls {
		items[i] = &tracked{url: u}
	}
	failUnhandledPDFs(items, p.SupportsPDF())

	if !p.Configured() {
		for _, t := range items {
			t.attempts = append(t.attempts, Attempt{Provider: p.Name(), Error: "not configured"})
			t.lastErr = "not configured"
		}
		resp.Pages = buildPages(items, trace)
		return resp, ErrNotConfigured
	}

	start := time.Now()
	var toFetch []string
	for _, t := range items {
		if t.page == nil {
			toFetch = append(toFetch, t.url)
		}
	}
	var pages []Page
	var err error
	latency := int64(0)
	if len(toFetch) > 0 {
		pages, err = p.Fetch(ctx, toFetch, maxChars)
		latency = time.Since(start).Milliseconds()
		rejectPDFMagic(pages)
	}
	mergeFetchRound(items, p.Name(), pages, err, latency)

	resp.Pages = buildPages(items, trace)
	return resp, nil
}

func mergeFetchRound(items []*tracked, name string, pages []Page, err error, latency int64) int {
	returned := make(map[string]Page, len(pages))
	for _, pg := range pages {
		returned[pg.URL] = pg
	}

	resolved := 0
	for _, t := range items {
		if t.page != nil {
			continue
		}
		pg, ok := returned[t.url]
		if !ok {
			attErr := ErrorText(err)
			if attErr == "" {
				attErr = "not returned"
			}
			t.attempts = append(t.attempts, Attempt{
				Provider:  name,
				Attempted: true,
				Error:     attErr,
				LatencyMS: latency,
			})
			t.lastErr = attErr
			continue
		}
		t.attempts = append(t.attempts, Attempt{
			Provider:  name,
			Attempted: true,
			OK:        pg.OK,
			Error:     pg.Error,
			LatencyMS: latency,
		})
		if !pg.OK {
			if pg.Error != "" {
				t.lastErr = pg.Error
			} else {
				t.lastErr = "failed"
			}
			continue
		}
		t.page = &pg
		t.source = name
		resolved++
	}
	return resolved
}

func pendingURLs(items []*tracked) []string {
	var out []string
	for _, t := range items {
		if t.page == nil {
			out = append(out, t.url)
		}
	}
	return out
}

// splitByPDFCapability drops PDF URLs a provider cannot handle from its
// pending list. PDF URLs that end up unhandled by the whole chain are
// failed up front before the loop (see Fetch).
func splitByPDFCapability(p Provider, urls []string) []string {
	if p.SupportsPDF() {
		return urls
	}
	out := make([]string, 0, len(urls))
	for _, u := range urls {
		if !looksLikePDF(u) {
			out = append(out, u)
		}
	}
	return out
}

// failUnhandledPDFs pre-fills failures for PDF URLs the chain cannot
// handle, so no provider quota is spent on them; returns the number of
// URLs marked. capable=false fails every PDF URL (fetchOnly single mode).
func failUnhandledPDFs(items []*tracked, capable bool) int {
	marked := 0
	for _, t := range items {
		if t.page == nil && !capable && looksLikePDF(t.url) {
			t.page = &Page{URL: t.url, OK: false, Error: pdfUnsupported}
			marked++
		}
	}
	return marked
}

// chainSupportsPDF reports whether any provider in the chain extracts PDFs.
func chainSupportsPDF(providers []Provider) bool {
	for _, p := range providers {
		if p.SupportsPDF() {
			return true
		}
	}
	return false
}

func buildPages(items []*tracked, trace bool) []PageResult {
	out := make([]PageResult, 0, len(items))
	for _, t := range items {
		var pr PageResult
		if t.page != nil {
			pr = PageResult{Page: *t.page, Source: t.source}
		} else {
			msg := t.lastErr
			if msg == "" {
				msg = "not fetched"
			}
			pr = PageResult{Page: Page{URL: t.url, OK: false, Error: msg}}
		}
		if trace {
			pr.Attempts = t.attempts
		}
		out = append(out, pr)
	}
	return out
}

func (e *Engine) resolveProviders(order []string) ([]Provider, error) {
	if len(order) == 0 {
		return e.providers, nil
	}
	// order ranks the listed providers first; the rest stay reachable
	// as fallback in registration order instead of being dropped.
	ranked := make(map[string]bool, len(order))
	out := make([]Provider, 0, len(e.providers)+len(order))
	for _, name := range order {
		p := e.find(name)
		if p == nil {
			return nil, fmt.Errorf("unknown provider %q", name)
		}
		ranked[name] = true
		out = append(out, p)
	}
	for _, p := range e.providers {
		if !ranked[p.Name()] {
			out = append(out, p)
		}
	}
	return out, nil
}

func (e *Engine) find(name string) Provider {
	for _, p := range e.providers {
		if p.Name() == name {
			return p
		}
	}
	return nil
}
