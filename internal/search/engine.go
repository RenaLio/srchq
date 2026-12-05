package search

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	ErrNotConfigured = errors.New("provider not configured")
	ErrAllFailed     = errors.New("all providers failed")
)

const perProviderTimeout = 15 * time.Second

type Engine struct {
	providers []Provider
}

func New(providers []Provider) *Engine {
	return &Engine{providers: providers}
}

func (e *Engine) Search(ctx context.Context, req Request, mode, only string, order []string) (Response, error) {
	resp := Response{Query: req.Query, Mode: mode}

	providers := e.providers
	if only != "" {
		p := e.find(only)
		if p == nil {
			return resp, fmt.Errorf("unknown provider %q", only)
		}
		providers = []Provider{p}
	} else if mode == "aggregate" {
		// Aggregate treats the given order as an exact set: --aggregate N
		// means exactly N providers, a name list means exactly those names.
		if len(order) > 0 {
			providers = nil
			for _, name := range order {
				p := e.find(name)
				if p == nil {
					return resp, fmt.Errorf("unknown provider %q", name)
				}
				providers = append(providers, p)
			}
		}
	} else if len(order) > 0 {
		// Fallback mode ranks the listed providers first; the rest stay
		// reachable as fallback in registration order instead of being
		// dropped.
		ranked := make(map[string]bool, len(order))
		providers = make([]Provider, 0, len(e.providers)+len(order))
		for _, name := range order {
			p := e.find(name)
			if p == nil {
				return resp, fmt.Errorf("unknown provider %q", name)
			}
			ranked[name] = true
			providers = append(providers, p)
		}
		for _, p := range e.providers {
			if !ranked[p.Name()] {
				providers = append(providers, p)
			}
		}
	}

	if mode == "single" {
		run := e.attempt(ctx, providers[0], req)
		resp.Providers = append(resp.Providers, run)
		if run.OK {
			return resp, nil
		}
		if !run.Attempted {
			return resp, ErrNotConfigured
		}
		return resp, ErrAllFailed
	}

	if mode == "aggregate" {
		attempted, okCount := 0, 0
		for _, p := range providers {
			if !p.Configured() {
				resp.Providers = append(resp.Providers, ProviderRun{
					Name:  p.Name(),
					Error: "not configured",
				})
				continue
			}
			attempted++
			run := e.attempt(ctx, p, req)
			resp.Providers = append(resp.Providers, run)
			if run.OK {
				okCount++
			}
		}
		if attempted == 0 {
			return resp, ErrNotConfigured
		}
		if okCount == 0 {
			return resp, ErrAllFailed
		}
		return resp, nil
	}

	attempted := 0
	for i, p := range providers {
		if !p.Configured() {
			resp.Providers = append(resp.Providers, ProviderRun{
				Name:  p.Name(),
				Error: "not configured",
			})
			continue
		}
		attempted++
		run := e.attempt(ctx, p, req)
		resp.Providers = append(resp.Providers, run)
		if run.OK {
			for _, rest := range providers[i+1:] {
				reason := "not attempted"
				if !rest.Configured() {
					reason = "not configured"
				}
				resp.Providers = append(resp.Providers, ProviderRun{
					Name:  rest.Name(),
					Error: reason,
				})
			}
			return resp, nil
		}
	}

	if attempted == 0 {
		return resp, ErrNotConfigured
	}
	return resp, ErrAllFailed
}

func (e *Engine) find(name string) Provider {
	for _, p := range e.providers {
		if p.Name() == name {
			return p
		}
	}
	return nil
}

func (e *Engine) attempt(ctx context.Context, p Provider, req Request) ProviderRun {
	run := ProviderRun{Name: p.Name(), Unsupported: unsupportedFilters(req, p)}
	if !p.Configured() {
		run.Error = "not configured"
		return run
	}

	run.Attempted = true
	attemptCtx, cancel := context.WithTimeout(ctx, perProviderTimeout)
	defer cancel()

	start := time.Now()
	out, err := p.Search(attemptCtx, req)
	run.LatencyMS = time.Since(start).Milliseconds()

	if err != nil {
		run.Error = err.Error()
		return run
	}
	run.OK = true
	run.Tier = out.Tier
	run.Results = out.Results
	run.RawResults = out.Raw
	return run
}

// unsupportedFilters returns the requested filter names that this provider
// does not support, in canonical order.
func unsupportedFilters(req Request, p Provider) []string {
	supported := p.FilterSupport()
	var out []string
	for _, name := range RequestedFilterNames(req) {
		if !supported[name] {
			out = append(out, name)
		}
	}
	return out
}
