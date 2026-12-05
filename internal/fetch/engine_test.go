package fetch

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeProvider struct {
	name        string
	configured  bool
	metered     bool
	pages       []Page
	err         error
	calls       int
	gotURLs     []string
	supportsPDF bool
}

func (f *fakeProvider) Name() string     { return f.name }
func (f *fakeProvider) Configured() bool { return f.configured }
func (f *fakeProvider) Metered() bool    { return f.metered }
func (f *fakeProvider) SupportsPDF() bool {
	return f.supportsPDF
}
func (f *fakeProvider) Fetch(ctx context.Context, urls []string, maxChars int) ([]Page, error) {
	f.calls++
	f.gotURLs = append(f.gotURLs, urls...)
	if f.err != nil {
		return nil, f.err
	}
	var out []Page
	for _, u := range urls {
		for _, pg := range f.pages {
			if pg.URL == u {
				out = append(out, pg)
			}
		}
	}
	return out, nil
}

func providers(ps ...Provider) []Provider {
	return ps
}

func TestFetchFallsBackPerURL(t *testing.T) {
	tavily := &fakeProvider{
		name: "tavily", configured: true,
		pages: []Page{
			{URL: "u1", OK: true, Content: "a"},
			{URL: "u2", OK: false, Error: "403"},
		},
	}
	exa := &fakeProvider{name: "exa", configured: true, pages: []Page{{URL: "u2", OK: true, Content: "b"}}}
	local := &fakeProvider{name: "local", configured: true, pages: []Page{{URL: "u2", OK: true, Content: "c"}}}

	resp, err := New(providers(tavily, exa, local)).Fetch(context.Background(), []string{"u1", "u2"}, 0, nil, "", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Pages) != 2 {
		t.Fatalf("pages = %d, want 2", len(resp.Pages))
	}
	if resp.Pages[0].Source != "tavily" || resp.Pages[0].Page.Content != "a" {
		t.Errorf("page 0 = %+v", resp.Pages[0])
	}
	if resp.Pages[1].Source != "exa" || resp.Pages[1].Page.Content != "b" {
		t.Errorf("page 1 = %+v", resp.Pages[1])
	}
	if local.calls != 0 {
		t.Errorf("local calls = %d, want 0", local.calls)
	}
}

func TestFetchWholeCallErrorFallsThrough(t *testing.T) {
	tavily := &fakeProvider{name: "tavily", configured: true, err: errors.New("HTTP 500")}
	exa := &fakeProvider{name: "exa", configured: true, pages: []Page{{URL: "u1", OK: true, Content: "b"}}}
	local := &fakeProvider{name: "local", configured: true}

	resp, err := New(providers(tavily, exa, local)).Fetch(context.Background(), []string{"u1"}, 0, nil, "", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.Pages[0].Page.OK || resp.Pages[0].Source != "exa" {
		t.Fatalf("page = %+v, want exa", resp.Pages[0])
	}
	if len(resp.Pages[0].Attempts) != 2 {
		t.Fatalf("attempts = %d, want 2", len(resp.Pages[0].Attempts))
	}
	if resp.Pages[0].Attempts[0].Error != "HTTP 500" {
		t.Errorf("first attempt = %+v", resp.Pages[0].Attempts[0])
	}
}

func TestFetchAllFail(t *testing.T) {
	tavily := &fakeProvider{name: "tavily", configured: true, pages: []Page{{URL: "u1", OK: false, Error: "403"}}}
	exa := &fakeProvider{name: "exa", configured: true, pages: []Page{{URL: "u1", OK: false, Error: "404"}}}
	local := &fakeProvider{name: "local", configured: true, pages: []Page{{URL: "u1", OK: false, Error: "timeout"}}}

	resp, err := New(providers(tavily, exa, local)).Fetch(context.Background(), []string{"u1"}, 0, nil, "", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Pages[0].Page.OK {
		t.Fatalf("page should have failed: %+v", resp.Pages[0])
	}
	if resp.Pages[0].Page.Error != "timeout" {
		t.Errorf("error = %q, want last attempted error", resp.Pages[0].Page.Error)
	}
}

func TestFetchNotReturnedIsRetried(t *testing.T) {
	tavily := &fakeProvider{name: "tavily", configured: true, pages: []Page{}}
	local := &fakeProvider{name: "local", configured: true, pages: []Page{{URL: "u1", OK: true, Content: "x"}}}

	resp, err := New(providers(tavily, local)).Fetch(context.Background(), []string{"u1"}, 0, nil, "", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Pages[0].Source != "local" {
		t.Fatalf("page = %+v, want local", resp.Pages[0])
	}
}

func TestFetchCapsAtMaxTryProviderNum(t *testing.T) {
	prov := func(name string) *fakeProvider {
		return &fakeProvider{
			name: name, configured: true, metered: true,
			pages: []Page{{URL: "u1", OK: false, Error: "failed on " + name}},
		}
	}
	f1, f2, f3, f4, f5 := prov("a"), prov("b"), prov("c"), prov("d"), prov("e")

	resp, err := New(providers(f1, f2, f3, f4, f5)).Fetch(context.Background(), []string{"u1"}, 0, nil, "", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if f1.calls != 1 || f2.calls != 1 || f3.calls != 1 {
		t.Errorf("first three metered providers should be attempted once each")
	}
	if f4.calls != 0 || f5.calls != 0 {
		t.Errorf("beyond-cap provider calls = %d/%d, want 0/0 (cap = %d)", f4.calls, f5.calls, defaultMaxTryProviders)
	}
	if resp.Pages[0].Page.OK || resp.Pages[0].Page.Error != "failed on c" {
		t.Fatalf("page = %+v, want error from the third provider", resp.Pages[0])
	}
	if len(resp.Pages[0].Attempts) != 3 {
		t.Errorf("attempts = %d, want 3", len(resp.Pages[0].Attempts))
	}
}

// The whole point of the metered/non-metered split: a local-style provider
// stays reachable no matter how many metered providers burned the cap.
func TestFetchNonMeteredBeyondCapStillRuns(t *testing.T) {
	prov := func(name string) *fakeProvider {
		return &fakeProvider{name: name, configured: true, metered: true,
			pages: []Page{{URL: "u1", OK: false, Error: "failed on " + name}}}
	}
	m1, m2, m3 := prov("a"), prov("b"), prov("c")
	local := &fakeProvider{name: "local", configured: true,
		pages: []Page{{URL: "u1", OK: true, Content: "local saves the day"}}}

	resp, err := New(providers(m1, m2, m3, local)).Fetch(context.Background(), []string{"u1"}, 0, nil, "", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if m1.calls != 1 || m2.calls != 1 || m3.calls != 1 {
		t.Errorf("first three metered providers should be attempted")
	}
	if local.calls != 1 {
		t.Errorf("non-metered provider must run beyond the cap: calls = %d", local.calls)
	}
	if !resp.Pages[0].Page.OK || resp.Pages[0].Page.Content != "local saves the day" || resp.Pages[0].Source != "local" {
		t.Fatalf("page = %+v, want ok from local beyond the cap", resp.Pages[0])
	}
}

func TestFetchCapSkipsUnconfiguredWithoutConsumingQuota(t *testing.T) {
	a := &fakeProvider{name: "a", configured: false, metered: true}
	b := &fakeProvider{name: "b", configured: false, metered: true}
	c := &fakeProvider{name: "c", configured: false, metered: true}
	d := &fakeProvider{name: "d", configured: true, metered: true, pages: []Page{{URL: "u1", OK: true, Content: "x"}}}

	resp, err := New(providers(a, b, c, d)).Fetch(context.Background(), []string{"u1"}, 0, nil, "", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.calls != 1 {
		t.Errorf("fourth provider calls = %d, want 1 (unconfigured skips do not consume cap quota)", d.calls)
	}
	if !resp.Pages[0].Page.OK || resp.Pages[0].Source != "d" {
		t.Fatalf("page = %+v, want served by d", resp.Pages[0])
	}
	if len(resp.Pages[0].Attempts) != 4 {
		t.Fatalf("attempts = %d, want 4 (3 skips + d's success)", len(resp.Pages[0].Attempts))
	}
	for _, att := range resp.Pages[0].Attempts[:3] {
		if att.Attempted {
			t.Errorf("unconfigured attempt must not be marked attempted: %+v", att)
		}
	}
	last := resp.Pages[0].Attempts[3]
	if !last.Attempted || !last.OK {
		t.Errorf("last attempt = %+v, want attempted+ok (d)", last)
	}
}

func TestFetchFewerProvidersThanCap(t *testing.T) {
	local := &fakeProvider{name: "local", configured: true, pages: []Page{{URL: "u1", OK: false, Error: "timeout"}}}

	resp, err := New(providers(local)).Fetch(context.Background(), []string{"u1"}, 0, nil, "", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Pages[0].Page.OK || resp.Pages[0].Page.Error != "timeout" {
		t.Fatalf("single provider: page = %+v", resp.Pages[0])
	}

	tavily := &fakeProvider{name: "tavily", configured: false}
	resp, err = New(providers(tavily, local)).Fetch(context.Background(), []string{"u1"}, 0, nil, "", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Pages[0].Attempts) != 2 {
		t.Fatalf("attempts = %d, want 2", len(resp.Pages[0].Attempts))
	}
	if resp.Pages[0].Attempts[0].Error != "not configured" || resp.Pages[0].Attempts[1].Error != "timeout" {
		t.Errorf("attempts = %+v", resp.Pages[0].Attempts)
	}
}

func TestFetchSingleNotConfigured(t *testing.T) {
	tavily := &fakeProvider{name: "tavily", configured: false}

	resp, err := New(providers(tavily)).Fetch(context.Background(), []string{"u1"}, 0, nil, "tavily", false)
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
	if len(resp.Pages) != 1 || resp.Pages[0].Page.OK || resp.Pages[0].Page.Error != "not configured" {
		t.Fatalf("pages = %+v", resp.Pages)
	}
}

func TestFetchUnknownProvider(t *testing.T) {
	_, err := New(providers(&fakeProvider{name: "tavily", configured: true})).Fetch(
		context.Background(), []string{"u1"}, 0, nil, "nope", false,
	)
	if err == nil || !strings.Contains(err.Error(), "unknown provider") {
		t.Fatalf("err = %v", err)
	}
}

func TestPDFRoutesToCapableProvider(t *testing.T) {
	pdfURL := "https://x/doc.pdf"
	tav := &fakeProvider{name: "tavily", configured: true, supportsPDF: false,
		pages: []Page{{URL: pdfURL, OK: true, Content: "binary garbage"}}}
	exa := &fakeProvider{name: "exa", configured: true, supportsPDF: true,
		pages: []Page{{URL: pdfURL, OK: true, Content: "pdf text"}}}

	resp, err := New(providers(tav, exa)).Fetch(context.Background(), []string{pdfURL}, 0, nil, "", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tav.calls != 0 {
		t.Errorf("non-capable provider was called %d times for a PDF URL, want 0", tav.calls)
	}
	if exa.calls != 1 {
		t.Errorf("capable provider calls = %d, want 1", exa.calls)
	}
	if !resp.Pages[0].Page.OK || resp.Pages[0].Page.Content != "pdf text" || resp.Pages[0].Source != "exa" {
		t.Fatalf("page = %+v, want ok pdf text from exa", resp.Pages[0])
	}
}

func TestPDFNoCapableProviderFailsFast(t *testing.T) {
	a := &fakeProvider{name: "a", configured: true, supportsPDF: false,
		pages: []Page{{URL: "https://x/doc.pdf", OK: true, Content: "garbage"}}}
	b := &fakeProvider{name: "b", configured: true, supportsPDF: false,
		pages: []Page{{URL: "https://x/doc.pdf", OK: true, Content: "garbage"}}}

	resp, err := New(providers(a, b)).Fetch(context.Background(), []string{"https://x/doc.pdf"}, 0, nil, "", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.calls != 0 || b.calls != 0 {
		t.Errorf("providers were called for an unhandleable PDF: %d/%d, want 0/0", a.calls, b.calls)
	}
	if resp.Pages[0].Page.OK || resp.Pages[0].Page.Error != pdfUnsupported {
		t.Fatalf("page = %+v, want %q", resp.Pages[0].Page, pdfUnsupported)
	}
}

func TestPDFMagicGarbageFallsBack(t *testing.T) {
	pdfURL := "https://x/no-suffix-pdf"
	first := &fakeProvider{name: "a", configured: true, supportsPDF: true,
		pages: []Page{{URL: pdfURL, OK: true, Content: "%PDF-1.4 binary junk"}}}
	second := &fakeProvider{name: "b", configured: true, supportsPDF: true,
		pages: []Page{{URL: pdfURL, OK: true, Content: "good text"}}}

	resp, err := New(providers(first, second)).Fetch(context.Background(), []string{pdfURL}, 0, nil, "", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if first.calls != 1 || second.calls != 1 {
		t.Fatalf("calls = %d/%d, want 1/1", first.calls, second.calls)
	}
	if !resp.Pages[0].Page.OK || resp.Pages[0].Page.Content != "good text" {
		t.Fatalf("page = %+v, want fallback to good text", resp.Pages[0])
	}
}

func TestMixedPDFAndHTMLSplit(t *testing.T) {
	pdfURL := "https://x/doc.pdf"
	a := &fakeProvider{name: "a", configured: true, supportsPDF: false,
		pages: []Page{{URL: "u1", OK: true, Content: "html ok"}}}
	b := &fakeProvider{name: "b", configured: true, supportsPDF: true,
		pages: []Page{{URL: pdfURL, OK: true, Content: "pdf text"}}}

	resp, err := New(providers(a, b)).Fetch(context.Background(), []string{"u1", pdfURL}, 0, nil, "", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.Pages[0].Page.OK || resp.Pages[0].Source != "a" {
		t.Errorf("html page = %+v, want from a", resp.Pages[0])
	}
	if !resp.Pages[1].Page.OK || resp.Pages[1].Source != "b" {
		t.Errorf("pdf page = %+v, want from b", resp.Pages[1])
	}
	if len(a.gotURLs) != 1 || a.gotURLs[0] != "u1" {
		t.Errorf("a got URLs %v, want only u1", a.gotURLs)
	}
}

func TestFetchOnlyRejectsPDFWithoutCapability(t *testing.T) {
	a := &fakeProvider{name: "a", configured: true, supportsPDF: false}

	resp, err := New(providers(a)).Fetch(context.Background(), []string{"https://x/doc.pdf"}, 0, nil, "a", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.calls != 0 {
		t.Errorf("provider calls = %d, want 0", a.calls)
	}
	if resp.Pages[0].Page.OK || resp.Pages[0].Page.Error != pdfUnsupported {
		t.Fatalf("page = %+v, want %q", resp.Pages[0].Page, pdfUnsupported)
	}
}

func TestFetchOrderAppendsUnrankedProviders(t *testing.T) {
	fa := &fakeProvider{name: "a", configured: true, err: errors.New("boom")}
	fb := &fakeProvider{name: "b", configured: true, pages: []Page{{URL: "u1", OK: true, Content: "ok"}}}
	fc := &fakeProvider{name: "c", configured: true, pages: []Page{{URL: "u1", OK: true, Content: "ok"}}}

	resp, err := New(providers(fa, fb, fc)).Fetch(context.Background(), []string{"u1"}, 0, []string{"a"}, "", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// "a" is ranked first and fails; "b" is unranked but must stay reachable.
	if !resp.Pages[0].Page.OK {
		t.Fatalf("page = %+v, want ok from fallback provider b", resp.Pages[0].Page)
	}
	if fb.calls != 1 {
		t.Errorf("unranked provider b calls = %d, want 1", fb.calls)
	}
	if fc.calls != 0 {
		t.Errorf("provider c calls = %d, want 0 (answered by b)", fc.calls)
	}
}
