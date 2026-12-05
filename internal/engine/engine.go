package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"srchq/internal/provider"
	"srchq/internal/types"
)

var (
	ErrNotConfigured = errors.New("provider not configured")
	ErrAllFailed     = errors.New("all providers failed")
)

const perProviderTimeout = 15 * time.Second

type Engine struct {
	providers []provider.Provider
}

func New(providers []provider.Provider) *Engine {
	return &Engine{providers: providers}
}

func (e *Engine) Search(ctx context.Context, req types.Request, mode, only string, order []string) (types.Response, error) {
	resp := types.Response{Query: req.Query, Mode: mode}

	providers := e.providers
	if only != "" {
		p := e.find(only)
		if p == nil {
			return resp, fmt.Errorf("unknown provider %q", only)
		}
		providers = []provider.Provider{p}
	} else if len(order) > 0 {
		providers = nil
		for _, name := range order {
			p := e.find(name)
			if p == nil {
				return resp, fmt.Errorf("unknown provider %q", name)
			}
			providers = append(providers, p)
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

	attempted := 0
	for i, p := range providers {
		if !p.Configured() {
			resp.Providers = append(resp.Providers, types.ProviderRun{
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
				resp.Providers = append(resp.Providers, types.ProviderRun{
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

func (e *Engine) find(name string) provider.Provider {
	for _, p := range e.providers {
		if p.Name() == name {
			return p
		}
	}
	return nil
}

func (e *Engine) attempt(ctx context.Context, p provider.Provider, req types.Request) types.ProviderRun {
	run := types.ProviderRun{Name: p.Name()}
	if !p.Configured() {
		run.Error = "not configured"
		return run
	}

	run.Attempted = true
	attemptCtx, cancel := context.WithTimeout(ctx, perProviderTimeout)
	defer cancel()

	start := time.Now()
	results, err := p.Search(attemptCtx, req)
	run.LatencyMS = time.Since(start).Milliseconds()

	if err != nil {
		run.Error = err.Error()
		return run
	}
	run.OK = true
	run.Results = results
	return run
}
