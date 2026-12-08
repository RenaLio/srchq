package search

import (
	"context"
	"errors"
	"testing"
)

type fakeProvider struct {
	name       string
	configured bool
	fail       bool
	results    []Result
	support    map[string]bool
	calls      int
}

func (f *fakeProvider) Name() string     { return f.name }
func (f *fakeProvider) Configured() bool { return f.configured }
func (f *fakeProvider) FilterSupport() map[string]bool {
	return f.support
}
func (f *fakeProvider) Search(ctx context.Context, req Request) (SearchOutput, error) {
	f.calls++
	if f.fail {
		return SearchOutput{}, errors.New("boom")
	}
	return SearchOutput{Results: f.results}, nil
}

func providers(ps ...Provider) []Provider {
	return ps
}

func TestOrderFallsBackToSecondProvider(t *testing.T) {
	first := &fakeProvider{name: "tavily", configured: true, fail: true}
	second := &fakeProvider{name: "exa", configured: true, results: []Result{{Title: "ok", URL: "https://example.com"}}}
	eng := New(providers(first, second))

	resp, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "order", "", nil)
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

func TestOrderReportsUnconfiguredProviderBeforeFallback(t *testing.T) {
	first := &fakeProvider{name: "tavily", configured: false}
	second := &fakeProvider{name: "exa", configured: true, results: []Result{{Title: "ok"}}}
	eng := New(providers(first, second))

	resp, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "order", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Providers) != 2 {
		t.Fatalf("providers = %+v, want unconfigured tavily and successful exa", resp.Providers)
	}
	if got := resp.Providers[0]; got.Name != "tavily" || got.Attempted || got.Error != "not configured" {
		t.Errorf("tavily = %+v, want not configured", got)
	}
	if got := resp.Providers[1]; got.Name != "exa" || !got.OK {
		t.Errorf("exa = %+v, want success", got)
	}
}

func TestOrderOmitsRemainingProvidersNotAttempted(t *testing.T) {
	first := &fakeProvider{name: "tavily", configured: true, results: []Result{{Title: "ok"}}}
	second := &fakeProvider{name: "exa", configured: true}
	eng := New(providers(first, second))

	resp, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "order", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Providers) != 1 || resp.Providers[0].Name != "tavily" {
		t.Fatalf("providers = %+v, want only attempted tavily", resp.Providers)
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

	_, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "order", "", nil)
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
}

func TestAllFailed(t *testing.T) {
	eng := New(providers(
		&fakeProvider{name: "tavily", configured: true, fail: true},
		&fakeProvider{name: "exa", configured: true, fail: true},
	))

	_, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "order", "", nil)
	if !errors.Is(err, ErrAllFailed) {
		t.Fatalf("err = %v, want ErrAllFailed", err)
	}
}

func TestSingleReportsUnconfiguredProvider(t *testing.T) {
	eng := New(providers(&fakeProvider{name: "exa", configured: false}))

	resp, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "single", "exa", nil)
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
	if len(resp.Providers) != 1 || resp.Providers[0].Name != "exa" || resp.Providers[0].Attempted || resp.Providers[0].Error != "not configured" {
		t.Fatalf("providers = %+v, want unconfigured exa", resp.Providers)
	}
}

func TestSingleMode(t *testing.T) {
	eng := New(providers(
		&fakeProvider{name: "tavily", configured: true, results: []Result{{Title: "ok"}}},
		&fakeProvider{name: "exa", configured: true, results: []Result{{Title: "ok2"}}},
	))

	resp, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "single", "exa", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Providers) != 1 || resp.Providers[0].Name != "exa" {
		t.Fatalf("runs = %+v, want only exa", resp.Providers)
	}
}

func TestAggregateReportsNamedUnconfiguredProvider(t *testing.T) {
	first := &fakeProvider{name: "tavily", configured: false}
	second := &fakeProvider{name: "exa", configured: true, results: []Result{{Title: "ok"}}}
	eng := New(providers(first, second))

	resp, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "aggregate", "", []string{"tavily", "exa"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Providers) != 2 {
		t.Fatalf("providers = %+v, want named tavily and exa", resp.Providers)
	}
	if got := resp.Providers[0]; got.Name != "tavily" || got.Attempted || got.Error != "not configured" {
		t.Errorf("tavily = %+v, want not configured", got)
	}
	if got := resp.Providers[1]; got.Name != "exa" || !got.OK {
		t.Errorf("exa = %+v, want success", got)
	}
}

func TestAggregateAllOmitsUnconfiguredProvider(t *testing.T) {
	first := &fakeProvider{name: "tavily", configured: false}
	second := &fakeProvider{name: "exa", configured: true, results: []Result{{Title: "ok"}}}
	eng := New(providers(first, second))

	resp, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "aggregate", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Providers) != 1 || resp.Providers[0].Name != "exa" {
		t.Fatalf("providers = %+v, want only configured exa", resp.Providers)
	}
}

func TestAggregateAttemptsEveryProvider(t *testing.T) {
	first := &fakeProvider{name: "tavily", configured: true, results: []Result{{Title: "a"}}}
	second := &fakeProvider{name: "exa", configured: true, results: []Result{{Title: "b"}}}
	eng := New(providers(first, second))

	resp, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "aggregate", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Providers) != 2 {
		t.Fatalf("runs = %d, want 2", len(resp.Providers))
	}
	if first.calls != 1 || second.calls != 1 {
		t.Errorf("aggregate must attempt every configured provider: calls=%d/%d", first.calls, second.calls)
	}
	for _, run := range resp.Providers {
		if !run.OK {
			t.Errorf("run %s should succeed: %+v", run.Name, run)
		}
	}
}

func TestAggregatePartialFailureIsOK(t *testing.T) {
	first := &fakeProvider{name: "tavily", configured: true, fail: true}
	second := &fakeProvider{name: "exa", configured: true, results: []Result{{Title: "b"}}}
	eng := New(providers(first, second))

	resp, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "aggregate", "", nil)
	if err != nil {
		t.Fatalf("aggregate must not fail when one provider answers: %v", err)
	}
	if resp.Providers[0].OK || resp.Providers[1].OK != true {
		t.Errorf("runs = %+v", resp.Providers)
	}
}

func TestAggregateAllFailed(t *testing.T) {
	eng := New(providers(
		&fakeProvider{name: "tavily", configured: true, fail: true},
		&fakeProvider{name: "exa", configured: true, fail: true},
	))

	_, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "aggregate", "", nil)
	if !errors.Is(err, ErrAllFailed) {
		t.Fatalf("err = %v, want ErrAllFailed", err)
	}
}

func TestOrderAppendsUnrankedProviders(t *testing.T) {
	a := &fakeProvider{name: "a", configured: true, fail: true}
	b := &fakeProvider{name: "b", configured: true, results: []Result{{Title: "ok"}}}
	c := &fakeProvider{name: "c", configured: true, results: []Result{{Title: "ok2"}}}
	eng := New(providers(a, b, c))

	resp, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "order", "", []string{"a"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Providers) != 2 {
		t.Fatalf("runs = %d, want 2 attempted providers", len(resp.Providers))
	}
	if resp.Providers[0].OK || !resp.Providers[0].Attempted {
		t.Errorf("ranked provider should be attempted first: %+v", resp.Providers[0])
	}
	if !resp.Providers[1].OK || resp.Providers[1].Name != "b" {
		t.Errorf("unranked provider must answer as fallback: %+v", resp.Providers[1])
	}
	if b.calls != 1 || c.calls != 0 {
		t.Errorf("fallback calls = %d/%d, want 1/0", b.calls, c.calls)
	}
}

func TestAggregateOrderIsExactSet(t *testing.T) {
	a := &fakeProvider{name: "a", configured: true, results: []Result{{Title: "a"}}}
	b := &fakeProvider{name: "b", configured: true, results: []Result{{Title: "b"}}}
	eng := New(providers(a, b))

	// Explicit aggregate set: exactly the named providers, unranked ones
	// must not be appended.
	resp, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "aggregate", "", []string{"a"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Providers) != 1 || resp.Providers[0].Name != "a" {
		t.Fatalf("runs = %+v, want only a", resp.Providers)
	}
	if b.calls != 0 {
		t.Errorf("unranked provider was attempted in aggregate mode: %d calls", b.calls)
	}
}

func TestUnsupportedFiltersMarked(t *testing.T) {
	exa := &fakeProvider{
		name:       "exa",
		configured: true,
		support:    map[string]bool{"lang": false, "after": true, "before": true, "site": true, "exclude-site": true},
		results:    []Result{{Title: "ok"}},
	}
	eng := New(providers(exa))

	req := Request{Query: "q", Limit: 5, Lang: "zh", After: "2026-01-01", ExcludeSites: []string{"example.com"}}
	resp, err := eng.Search(context.Background(), req, "single", "exa", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	unsupported := resp.Providers[0].Unsupported
	if len(unsupported) != 1 || unsupported[0] != "lang" {
		t.Errorf("unsupported = %v, want [lang]", unsupported)
	}
}

func TestNoFiltersRequestedNoUnsupported(t *testing.T) {
	p := &fakeProvider{name: "tavily", configured: true, support: map[string]bool{}}
	eng := New(providers(p))

	resp, err := eng.Search(context.Background(), Request{Query: "q", Limit: 5}, "single", "tavily", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Providers[0].Unsupported) != 0 {
		t.Errorf("unsupported = %v, want empty", resp.Providers[0].Unsupported)
	}
}

func TestRequestedFilterNamesOrder(t *testing.T) {
	req := Request{Lang: "zh", Before: "2026-01-01", Sites: []string{"a.com"}, ExcludeSites: []string{"b.com"}}
	got := RequestedFilterNames(req)
	want := []string{"lang", "before", "site", "exclude-site"}
	if len(got) != len(want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("names = %v, want %v", got, want)
		}
	}
}
