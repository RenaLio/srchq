package exa

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"srchq/internal/fetch"
)

const (
	DefaultBaseURL = "https://api.exa.ai"
	DefaultMCPURL  = "https://mcp.exa.ai/mcp"

	mcpToolFetch = "web_fetch_exa"
	tierKeyed    = "keyed"
	tierKeyless  = "keyless"

	maxMCPBodyBytes = 1 << 20
)

type Provider struct {
	APIKey  string
	BaseURL string // REST /contents, used with a key
	MCPURL  string // hosted MCP server, used keyless
	Client  *http.Client
}

func New(apiKey string) *Provider {
	return &Provider{
		APIKey:  apiKey,
		BaseURL: DefaultBaseURL,
		MCPURL:  DefaultMCPURL,
		Client:  &http.Client{},
	}
}

func (p *Provider) Name() string { return "exa" }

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

type mcpToolResponse struct {
	Result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	} `json:"result"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (p *Provider) fetchMCP(ctx context.Context, urls []string, maxChars int) ([]fetch.Page, error) {
	maxCharacters := maxChars
	if maxCharacters <= 0 {
		maxCharacters = 100000
	}

	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": mcpToolFetch,
			"arguments": map[string]any{
				"urls":          urls,
				"maxCharacters": maxCharacters,
			},
		},
	})
	if err != nil {
		return nil, err
	}

	endpoint := strings.TrimRight(p.MCPURL, "/")
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json, text/event-stream")

	resp, err := p.Client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("exa mcp: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxMCPBodyBytes))
	if err != nil {
		return nil, err
	}

	payload, err := ssePayload(raw)
	if err != nil {
		return nil, fmt.Errorf("exa mcp: %w", err)
	}

	var parsed mcpToolResponse
	if err := json.Unmarshal([]byte(payload), &parsed); err != nil {
		return nil, fmt.Errorf("exa mcp: decode response: %w", err)
	}
	if parsed.Error != nil {
		return nil, fmt.Errorf("exa mcp: %s", parsed.Error.Message)
	}

	var text strings.Builder
	for _, c := range parsed.Result.Content {
		if c.Text != "" {
			text.WriteString(c.Text)
			text.WriteString("\n")
		}
	}

	return parseFetchBlocks(text.String(), urls, tierKeyless, maxChars), nil
}

// ssePayload returns the JSON payload for an MCP response. The body may be
// plain JSON or an SSE stream of "data:" frames; the last non-empty frame
// carries the full result.
func ssePayload(raw []byte) (string, error) {
	s := strings.TrimSpace(string(raw))
	if strings.HasPrefix(s, "{") {
		return s, nil
	}
	var payload string
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "data:") {
			if v := strings.TrimSpace(strings.TrimPrefix(line, "data:")); v != "" {
				payload = v
			}
		}
	}
	if payload == "" {
		return "", errors.New("no data payload")
	}
	return payload, nil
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
					URL:   strings.TrimSpace(strings.TrimPrefix(next, "URL:")),
					Title: strings.TrimSpace(strings.TrimPrefix(line, "# ")),
					Tier:  tier,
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
