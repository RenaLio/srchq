package exa

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"

	"srchq/internal/fetch"
	"srchq/internal/mcp"
)

const (
	DefaultBaseURL = "https://api.exa.ai"
	// The hosted MCP server enables only the default tools unless an explicit
	// ?tools= list is given, so the default URL opts in to the advanced
	// search tool; the list also keeps web_fetch_exa for this adapter.
	// The search adapter shares this config value.
	DefaultMCPURL = "https://mcp.exa.ai/mcp?tools=web_search_exa,web_fetch_exa,web_search_advanced_exa"

	mcpToolFetch = "web_fetch_exa"
	tierKeyed    = "keyed"
	tierKeyless  = "keyless"
)

type Provider struct {
	APIKey  string
	BaseURL string // REST /contents, used with a key
	MCPURL  string // hosted MCP server, used keyless
	// PDFSupport is the configurable PDF capability flag (config key
	// supports_pdf). Both the keyed REST path and the keyless MCP tool
	// extract PDFs reliably, so the code default is true.
	PDFSupport bool
	Client     *http.Client
}

func New(apiKey string) *Provider {
	return &Provider{
		APIKey:     apiKey,
		BaseURL:    DefaultBaseURL,
		MCPURL:     DefaultMCPURL,
		PDFSupport: true,
		Client:     &http.Client{},
	}
}

func (p *Provider) Name() string { return "exa" }

func (p *Provider) SupportsPDF() bool { return p.PDFSupport }

// Fetch consumes remote quota (keyed credits or keyless shared pool).
func (p *Provider) Metered() bool { return true }

// REST requires an API key, but the hosted MCP server works keyless with
// rate limits, so the provider is always usable.
func (p *Provider) Configured() bool { return true }

func (p *Provider) Fetch(ctx context.Context, urls []string, maxChars int) ([]fetch.Page, error) {
	if p.APIKey != "" {
		return p.fetchREST(ctx, urls, maxChars)
	}
	return p.fetchMCP(ctx, urls, maxChars)
}

type contentsRequest struct {
	URLs []string `json:"urls"`
	Text any      `json:"text"`
}

type contentsResponse struct {
	Results []struct {
		URL   string `json:"url"`
		Title string `json:"title"`
		Text  string `json:"text"`
	} `json:"results"`
}

func (p *Provider) fetchREST(ctx context.Context, urls []string, maxChars int) ([]fetch.Page, error) {
	req := contentsRequest{URLs: urls, Text: true}
	if maxChars > 0 {
		req.Text = map[string]int{"maxCharacters": maxChars}
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	endpoint := strings.TrimRight(p.BaseURL, "/") + "/contents"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("x-api-key", p.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.Client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("exa: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("exa: read response: %w", err)
	}
	var parsed contentsResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("exa: decode response: %w", err)
	}

	out := make([]fetch.Page, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		content := strings.TrimSpace(r.Text)
		if content == "" {
			out = append(out, fetch.Page{URL: r.URL, OK: false, Error: "empty content", Tier: tierKeyed})
			continue
		}
		content, truncated := fetch.Truncate(content, maxChars)
		out = append(out, fetch.Page{
			URL:       r.URL,
			Title:     r.Title,
			Content:   content,
			OK:        true,
			Format:    "text",
			Truncated: truncated,
			Tier:      tierKeyed,
		})
	}
	return out, nil
}

func (p *Provider) fetchMCP(ctx context.Context, urls []string, maxChars int) ([]fetch.Page, error) {
	maxCharacters := maxChars
	if maxCharacters <= 0 {
		maxCharacters = 100000
	}

	text, err := mcp.CallTool(ctx, p.Client, strings.TrimRight(p.MCPURL, "/"), mcpToolFetch, map[string]any{
		"urls":          urls,
		"maxCharacters": maxCharacters,
	})
	if err != nil {
		return nil, err
	}

	return parseFetchBlocks(text, urls, tierKeyless, maxChars), nil
}

// parseFetchBlocks parses the text output of the web_fetch_exa tool. Each
// page starts with a "# <title>" line followed by a "URL: <url>" line;
// the remaining lines up to the next block are the page content. URLs that
// failed upstream appear as unmapped "Error fetching" lines and are not
// attributed to any requested URL.
func parseFetchBlocks(text string, urls []string, tier string, maxChars int) []fetch.Page {
	lines := strings.Split(text, "\n")
	var pages []fetch.Page
	var cur *fetch.Page

	flush := func() {
		if cur == nil {
			return
		}
		cur.Content = strings.TrimSpace(cur.Content)
		if cur.Content == "" {
			cur.OK = false
			cur.Error = "empty content"
		} else {
			cur.OK = true
			cur.Content, cur.Truncated = fetch.Truncate(cur.Content, maxChars)
		}
		pages = append(pages, *cur)
		cur = nil
	}

	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "# ") && i+1 < len(lines) {
			next := strings.TrimSpace(lines[i+1])
			if strings.HasPrefix(next, "URL: ") {
				flush()
				cur = &fetch.Page{
					URL:    strings.TrimSpace(strings.TrimPrefix(next, "URL:")),
					Title:  strings.TrimSpace(strings.TrimPrefix(line, "# ")),
					Tier:   tier,
					Format: "markdown",
				}
				i++
				continue
			}
		}
		if cur == nil {
			continue
		}
		if line == "" {
			if cur.Content != "" && !strings.HasSuffix(cur.Content, "\n") {
				cur.Content += "\n"
			}
			continue
		}
		if strings.HasPrefix(line, "Published: ") || strings.HasPrefix(line, "Author: ") {
			continue
		}
		if strings.HasPrefix(line, "Error fetching ") {
			continue
		}
		cur.Content += line + "\n"
	}
	flush()

	if len(pages) == 0 && strings.TrimSpace(text) != "" {
		msg := strings.TrimSpace(text)
		msg, _ = fetch.Truncate(msg, 200)
		out := make([]fetch.Page, 0, len(urls))
		for _, u := range urls {
			out = append(out, fetch.Page{URL: u, OK: false, Error: msg, Tier: tier})
		}
		return out
	}
	return pages
}
