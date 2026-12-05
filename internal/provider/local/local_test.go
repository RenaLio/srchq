package local

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFetchExtractsArticleAsMarkdown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><title>Test Page</title><script>alert("x")</script></head>
<body><nav>menu</nav><header>top</header>
<main><article>
<h1>Hello</h1>
<p>First paragraph with a link to <a href="https://go.dev">the docs</a> for more context.</p>
<p>` + strings.Repeat("Filler sentence to push the article over the readability threshold. ", 12) + `</p>
<p>Second &amp; last.</p>
</article></main>
<footer>bottom</footer></body></html>`))
	}))
	defer srv.Close()

	pages, err := New().Fetch(context.Background(), []string{srv.URL}, 0)
	if err != nil {
		t.Fatalf("Fetch returned error: %v", err)
	}
	pg := pages[0]
	if !pg.OK {
		t.Fatalf("page failed: %+v", pg)
	}
	if pg.Title != "Test Page" {
		t.Errorf("title = %q", pg.Title)
	}
	if pg.Format != "markdown" {
		t.Errorf("format = %q, want markdown", pg.Format)
	}
	for _, want := range []string{"Hello", "[the docs](https://go.dev)", "Second & last."} {
		if !strings.Contains(pg.Content, want) {
			t.Errorf("content missing %q:\n%s", want, pg.Content)
		}
	}
	for _, unwanted := range []string{"menu", "bottom", "alert"} {
		if strings.Contains(pg.Content, unwanted) {
			t.Errorf("content contains %q:\n%s", unwanted, pg.Content)
		}
	}
	if pg.Truncated {
		t.Errorf("truncated = true, want false without --max-chars")
	}
}

// The legacy plain-text stripper remains as the fallback for pages where
// readability fails; tested at unit level since tiny pages still parse as
// markdown through readability.
func TestLegacyStripFallback(t *testing.T) {
	src := `<html><head><title>Fallback</title><script>alert("x")</script></head>
<body><nav>menu</nav><p>abcdefghij</p><footer>bottom</footer></body></html>`
	title, content := legacyExtract([]byte(src))
	if title != "Fallback" {
		t.Errorf("title = %q, want Fallback", title)
	}
	for _, want := range []string{"abcdefghij"} {
		if !strings.Contains(content, want) {
			t.Errorf("content missing %q:\n%s", want, content)
		}
	}
	for _, unwanted := range []string{"menu", "bottom", "alert", "<p>"} {
		if strings.Contains(content, unwanted) {
			t.Errorf("content contains %q:\n%s", unwanted, content)
		}
	}
}

func TestFetchTruncates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body><p>abcdefghij</p></body></html>`))
	}))
	defer srv.Close()

	pages, _ := New().Fetch(context.Background(), []string{srv.URL}, 5)
	pg := pages[0]
	if !pg.OK || pg.Content != "abcde" || !pg.Truncated {
		t.Fatalf("page = %+v", pg)
	}
}

func TestFetchReportsFailures(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		ctype   string
		wantErr string
	}{
		{"http error", http.StatusForbidden, "text/html", "HTTP 403"},
		{"pdf", http.StatusOK, "application/pdf", "pdf requires a provider"},
		{"charset", http.StatusOK, "text/html; charset=gbk", "unsupported charset: gbk"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.ctype)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte("<html><body><p>body</p></body></html>"))
			}))
			defer srv.Close()

			pages, err := New().Fetch(context.Background(), []string{srv.URL}, 0)
			if err != nil {
				t.Fatalf("Fetch returned error: %v", err)
			}
			if pages[0].OK || !strings.Contains(pages[0].Error, tc.wantErr) {
				t.Fatalf("page = %+v, want error containing %q", pages[0], tc.wantErr)
			}
		})
	}
}

func TestFetchOGTitleAnyAttributeOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><meta content="OG Title" property="og:title"></head><body><p>body text</p></body></html>`))
	}))
	defer srv.Close()

	pages, err := New().Fetch(context.Background(), []string{srv.URL}, 0)
	if err != nil {
		t.Fatalf("Fetch returned error: %v", err)
	}
	if pages[0].Title != "OG Title" {
		t.Fatalf("title = %q, want OG Title (content-before-property order)", pages[0].Title)
	}
}

func TestFetchMarksBodyCapAsTruncated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body><p>" + strings.Repeat("filler text here. ", 120000) + "</p></body></html>"))
	}))
	defer srv.Close()

	pages, err := New().Fetch(context.Background(), []string{srv.URL}, 0)
	if err != nil {
		t.Fatalf("Fetch returned error: %v", err)
	}
	pg := pages[0]
	if !pg.OK {
		t.Fatalf("page failed: %+v", pg)
	}
	if !pg.Truncated {
		t.Errorf("truncated = false, want true (body capped at 2MB)")
	}
}

func TestFetchUserAgentPresets(t *testing.T) {
	var gotUA, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		gotAccept = r.Header.Get("Accept")
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body><p>ok</p></body></html>`))
	}))
	defer srv.Close()

	cases := []struct {
		preset string
		want   string
	}{
		{"", "Chrome/"},
		{"chrome", "Chrome/"},
		{"curl", "curl/8.9.1"},
		{"srchq", "github.com/RenaLio/srchq/0.0.1"},
		{"CustomAgent/9.9", "CustomAgent/9.9"},
	}
	for _, tc := range cases {
		p := New()
		if tc.preset != "" {
			p.UserAgent = UserAgentFor(tc.preset)
		}
		pages, err := p.Fetch(context.Background(), []string{srv.URL}, 0)
		if err != nil || !pages[0].OK {
			t.Fatalf("preset %q: err = %v, pages = %+v", tc.preset, err, pages)
		}
		if !strings.Contains(gotUA, tc.want) {
			t.Errorf("preset %q: UA = %q, want contains %q", tc.preset, gotUA, tc.want)
		}
		if gotAccept == "" {
			t.Errorf("preset %q: accept header missing", tc.preset)
		}
	}
}

func TestFetchRunsConcurrently(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body><p>ok</p></body></html>`))
	}))
	defer srv.Close()

	urls := []string{srv.URL + "/1", srv.URL + "/2", srv.URL + "/3", srv.URL + "/4"}
	start := time.Now()
	pages, err := New().Fetch(context.Background(), urls, 0)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Fetch returned error: %v", err)
	}
	if elapsed > 300*time.Millisecond {
		t.Fatalf("elapsed = %v, want concurrent execution (~100ms)", elapsed)
	}
	for i, pg := range pages {
		if !pg.OK {
			t.Errorf("page %d failed: %+v", i, pg)
		}
	}
}
