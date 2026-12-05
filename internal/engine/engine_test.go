package engine

import (
	"context"
	"errors"
	"testing"

	"srchq/internal/provider"
	"srchq/internal/types"
)

type fakeProvider struct {
	name       string
	configured bool
	fail       bool
	results    []types.Result
	calls      int
}

func (f *fakeProvider) Name() string     { return f.name }
func (f *fakeProvider) Configured() bool { return f.configured }
func (f *fakeProvider) Search(ctx context.Context, req types.Request) ([]types.Result, error) {
	f.calls++
	if f.fail {
		return nil, errors.New("boom")
	}
	return f.results, nil
}

func providers(ps ...provider.Provider) []provider.Provider {
	return ps
}

func TestOrderFallsBackToSecondProvider(t *testing.T) {
	first := &fakeProvider{name: "tavily", configured: true, fail: true}
	second := &fakeProvider{name: "exa", configured: true, results: []types.Result{{Title: "ok", URL: "https://example.com"}}}
	eng := New(providers(first, second))

	resp, err := eng.Search(context.Background(), types.Request{Query: "q", Limit: 5}, "order", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Providers) != 2 {
		t.Fatalf("runs = %d, want 2", len(resp.Providers))
	}
	if resp.Providers[0].OK || !resp.Providers[0].Attempted {
		t.Errorf("first run should be attempted and failed: %+v", resp.Providers[0])
	}
	if !resp.Providers[1].OK || len(resp.Providers[1].Results) != 1 {
		t.Errorf("second run should succeed: %+v", resp.Providers[1])
	}
}

func TestOrderSkipsUnconfiguredProvider(t *testing.T) {
	first := &fakeProvider{name: "tavily", configured: false}
	second := &fakeProvider{name: "exa", configured: true, results: []types.Result{{Title: "ok"}}}
	eng := New(providers(first, second))

	resp, err := eng.Search(context.Background(), types.Request{Query: "q", Limit: 5}, "order", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Providers[0].Attempted {
		t.Errorf("unconfigured provider must not be attempted")
	}
	if !resp.Providers[1].OK {
		t.Errorf("second provider should succeed")
	}
}

func TestOrderMarksRemainingProvidersNotAttempted(t *testing.T) {
	first := &fakeProvider{name: "tavily", configured: true, results: []types.Result{{Title: "ok"}}}
	second := &fakeProvider{name: "exa", configured: true}
	eng := New(providers(first, second))

	resp, err := eng.Search(context.Background(), types.Request{Query: "q", Limit: 5}, "order", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Providers) != 2 {
		t.Fatalf("runs = %d, want 2", len(resp.Providers))
	}
	if resp.Providers[1].Attempted || resp.Providers[1].Error != "not attempted" {
		t.Errorf("second run = %+v, want not attempted", resp.Providers[1])
	}
	if second.calls != 0 {
		t.Errorf("second provider was called %d times, want 0", second.calls)
	}
}

func TestAllUnconfigured(t *testing.T) {
	eng := New(providers(
		&fakeProvider{name: "tavily"},
		&fakeProvider{name: "exa"},
	))

	_, err := eng.Search(context.Background(), types.Request{Query: "q", Limit: 5}, "order", "", nil)
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
}

func TestAllFailed(t *testing.T) {
	eng := New(providers(
		&fakeProvider{name: "tavily", configured: true, fail: true},
		&fakeProvider{name: "exa", configured: true, fail: true},
	))

	_, err := eng.Search(context.Background(), types.Request{Query: "q", Limit: 5}, "order", "", nil)
	if !errors.Is(err, ErrAllFailed) {
		t.Fatalf("err = %v, want ErrAllFailed", err)
	}
}

func TestSingleMode(t *testing.T) {
	eng := New(providers(
		&fakeProvider{name: "tavily", configured: true, results: []types.Result{{Title: "ok"}}},
		&fakeProvider{name: "exa", configured: true, results: []types.Result{{Title: "ok2"}}},
	))

	resp, err := eng.Search(context.Background(), types.Request{Query: "q", Limit: 5}, "single", "exa", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Providers) != 1 || resp.Providers[0].Name != "exa" {
		t.Fatalf("runs = %+v, want only exa", resp.Providers)
	}
}
