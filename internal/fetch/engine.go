package fetch

import (
	"context"
	"fmt"
	"time"
)

const maxTryProviderNum = 3

type Engine struct {
	providers []Provider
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
	remaining := len(urls)

	// maxTryProviderNum 按实际尝试的可用 provider 计数；
	// 未配置（不可行）的跳过，不占名额。
	attempted := 0
	for _, p := range providers {
		if remaining == 0 {
			break
		}
		if attempted >= maxTryProviderNum {
			break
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
		attempted++

		pending := pendingURLs(items)
		if len(pending) == 0 {
			break
		}

		start := time.Now()
		pages, err := p.Fetch(ctx, pending, maxChars)
		latency := time.Since(start).Milliseconds()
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

	if !p.Configured() {
		for _, t := range items {
			t.attempts = append(t.attempts, Attempt{Provider: p.Name(), Error: "not configured"})
			t.lastErr = "not configured"
		}
		resp.Pages = buildPages(items, trace)
		return resp, ErrNotConfigured
	}

	start := time.Now()
	pages, err := p.Fetch(ctx, urls, maxChars)
	latency := time.Since(start).Milliseconds()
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
