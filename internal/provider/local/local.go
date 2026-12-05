package local

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	nurl "net/url"
	"regexp"
	"runtime"
	"strings"

	"github.com/JohannesKaufmann/html-to-markdown"
	"github.com/go-shiori/go-readability"

	"github.com/RenaLio/srchq/internal/fetch"
	"github.com/RenaLio/srchq/internal/pool"
)

const (
	// Presets likely to move into the global config later.
	defaultConcurrency  = 4
	defaultMaxBodyBytes = 2 << 20

	acceptHeader = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"
)

type Provider struct {
	Client *http.Client
	// PDFSupport is the configurable PDF capability flag (config key
	// supports_pdf). The code default is false: the content-type whitelist
	// rejects application/pdf before any download.
	PDFSupport  bool
	UserAgent   string
	Concurrency int
}

func New() *Provider {
	return &Provider{
		Client:    &http.Client{},
		UserAgent: chromeUA(),
	}
}

// chromeUA returns a browser-shaped user agent for the running platform.
// Most sites accept it without complaint, unlike tool-shaped UAs that some
// CDNs block outright. Note: TLS fingerprints still reveal a non-browser
// client, so this does not defeat sophisticated bot detection.
func chromeUA() string {
	platform := "Windows NT 10.0; Win64; x64"
	switch runtime.GOOS {
	case "darwin":
		platform = "Macintosh; Intel Mac OS X 10_15_7"
	case "linux":
		platform = "X11; Linux x86_64"
	}
	return fmt.Sprintf("Mozilla/5.0 (%s) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36", platform)
}

// UserAgentFor resolves a UA preset name (chrome, curl, srchq) to a user
// agent string; any other value is returned as a custom UA literal.
func UserAgentFor(name string) string {
	switch name {
	case "chrome":
		return chromeUA()
	case "curl":
		return "curl/8.9.1"
	case "srchq":
		return "github.com/RenaLio/srchq/0.0.1"
	}
	return name
}

func (p *Provider) Name() string     { return "local" }
func (p *Provider) Configured() bool { return true }

// PDFSupport is the configurable PDF capability flag (config key
// supports_pdf). The code default is false: the content-type whitelist
// rejects application/pdf before any download.
func (p *Provider) SupportsPDF() bool { return p.PDFSupport }

// Local fetch runs on the caller's machine and burns no remote quota, so
// it never counts toward the engine's max-try cap.
func (p *Provider) Metered() bool { return false }

func (p *Provider) Fetch(ctx context.Context, urls []string, maxChars int) ([]fetch.Page, error) {
	pages := make([]fetch.Page, len(urls))
	workers := p.Concurrency
	if workers <= 0 {
		workers = defaultConcurrency
	}
	pool.New(workers).Run(len(urls), func(i int) {
		pages[i] = p.fetchOne(ctx, urls[i], maxChars)
	})
	return pages, nil
}

func (p *Provider) fetchOne(ctx context.Context, url string, maxChars int) fetch.Page {
	// Private and internal URLs are intentionally reachable here: this
	// provider exists to read pages the local machine can access. Revisit
	// if fetch is ever exposed through the gateway (SSRF surface).
	page := fetch.Page{URL: url}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		page.Error = fetch.ErrorText(err)
		return page
	}
	req.Header.Set("User-Agent", p.UserAgent)
	req.Header.Set("Accept", acceptHeader)

	resp, err := p.Client.Do(req)
	if err != nil {
		page.Error = fetch.ErrorText(err)
		return page
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		page.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return page
	}

	mediaType, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if mediaType == "application/pdf" {
		page.Error = "pdf requires a provider"
		return page
	}
	if mediaType != "" &&
		!strings.HasPrefix(mediaType, "text/") &&
		mediaType != "application/xhtml+xml" &&
		mediaType != "application/xml" {
		page.Error = "unsupported content type: " + mediaType
		return page
	}
	if cs := params["charset"]; cs != "" && !strings.EqualFold(cs, "utf-8") && !strings.EqualFold(cs, "us-ascii") {
		page.Error = "unsupported charset: " + cs
		return page
	}

	bodyCapped := false
	body, err := io.ReadAll(io.LimitReader(resp.Body, defaultMaxBodyBytes+1))
	if err != nil {
		page.Error = fetch.ErrorText(err)
		return page
	}
	if len(body) > defaultMaxBodyBytes {
		body = body[:defaultMaxBodyBytes]
		bodyCapped = true
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		page.Error = "empty body"
		return page
	}

	var title, content, format string
	if mediaType == "text/plain" {
		content = string(body)
		format = "text"
	} else {
		title, content, format = extractHTML(body, url)
	}
	content = strings.TrimSpace(content)
	if content == "" {
		page.Error = "no extractable text"
		return page
	}

	content, truncated := fetch.Truncate(content, maxChars)
	truncated = truncated || bodyCapped
	page.Title = title
	page.Content = content
	page.OK = true
	page.Format = format
	page.Truncated = truncated
	return page
}

var (
	dropPatterns = func() []*regexp.Regexp {
		tags := []string{"head", "script", "style", "noscript", "svg", "iframe", "header", "footer", "nav", "aside", "form", "template"}
		out := make([]*regexp.Regexp, 0, len(tags))
		for _, tag := range tags {
			out = append(out, regexp.MustCompile(`(?is)<`+tag+`\b[^>]*>.*?</`+tag+`>`))
		}
		return out
	}()

	commentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
	titleRe   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	metaRe    = regexp.MustCompile(`(?is)<meta\s[^>]*>`)
	contentRe = regexp.MustCompile(`(?i)content\s*=\s*("([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	brRe      = regexp.MustCompile(`(?i)<br\s*/?>`)
	blockRe   = regexp.MustCompile(`(?i)</(p|div|section|article|li|h[1-6]|tr|blockquote|pre|ul|ol|table)>`)
	tagRe     = regexp.MustCompile(`(?s)<[^>]+>`)
	spaceRe   = regexp.MustCompile(`[ \t\f\v]+`)
)

var mdConverter = md.NewConverter("", true, nil)

// extractHTML picks the main readable content and converts it to markdown;
// pages where readability cannot find a main article fall back to the
// legacy plain-text stripping.
func extractHTML(body []byte, pageURL string) (string, string, string) {
	if title, content := extractReadable(body, pageURL); content != "" {
		return title, content, "markdown"
	}
	title, content := legacyExtract(body)
	return title, content, "text"
}

func extractReadable(body []byte, pageURL string) (string, string) {
	var u *nurl.URL
	if parsed, err := nurl.Parse(pageURL); err == nil {
		u = parsed
	}
	art, err := readability.FromReader(bytes.NewReader(body), u)
	if err != nil {
		return "", ""
	}
	markdown, err := mdConverter.ConvertString(art.Content)
	if err != nil {
		return "", ""
	}
	markdown = strings.TrimSpace(markdown)
	if markdown == "" {
		return "", ""
	}
	title := strings.TrimSpace(art.Title)
	if title == "" {
		title = legacyTitle(string(body))
	}
	return title, markdown
}

func legacyExtract(body []byte) (string, string) {
	return legacyTitle(string(body)), legacyContent(string(body))
}

func legacyTitle(src string) string {
	if m := titleRe.FindStringSubmatch(src); len(m) > 1 {
		return cleanInline(m[1])
	}
	return ogTitle(src)
}
func legacyContent(src string) string {
	s := commentRe.ReplaceAllString(src, " ")
	for _, re := range dropPatterns {
		s = re.ReplaceAllString(s, " ")
	}
	s = brRe.ReplaceAllString(s, "\n")
	s = blockRe.ReplaceAllString(s, "\n\n")
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)

	return normalizeText(s)
}

func cleanInline(s string) string {
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return spaceRe.ReplaceAllString(strings.TrimSpace(s), " ")
}

// ogTitle extracts og:title regardless of attribute order inside the meta tag.
func ogTitle(src string) string {
	for _, tag := range metaRe.FindAllString(src, -1) {
		if !strings.Contains(tag, "og:title") {
			continue
		}
		m := contentRe.FindStringSubmatch(tag)
		if m == nil {
			continue
		}
		v := m[2]
		if v == "" {
			v = m[3]
		}
		if v == "" {
			v = m[4]
		}
		return strings.TrimSpace(html.UnescapeString(v))
	}
	return ""
}

func normalizeText(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = spaceRe.ReplaceAllString(line, " ")
		line = strings.TrimSpace(line)
		if line == "" {
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
			continue
		}
		out = append(out, line)
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}
