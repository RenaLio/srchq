package exa

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"srchq/internal/mcp"
	"srchq/internal/search"
)

const (
	DefaultBaseURL = "https://api.exa.ai"
	// The hosted MCP server enables only the default tools unless an explicit
	// ?tools= list is given, so the default URL opts in to the advanced
	// search tool; the list also keeps web_fetch_exa for the fetch adapter,
	// which shares this config value.
	DefaultMCPURL = "https://mcp.exa.ai/mcp?tools=web_search_exa,web_fetch_exa,web_search_advanced_exa"

	mcpToolSearch = "web_search_advanced_exa"
	tierKeyed     = "keyed"
	tierKeyless   = "keyless"
)

type Provider struct {
	APIKey  string
	BaseURL string // REST /search, used with a key
	MCPURL  string // hosted MCP server, used keyless
	Client  *http.Client
}

func New(apiKey string) *Provider {
	return &Provider{
		APIKey:  apiKey,
		BaseURL: DefaultBaseURL,
		MCPURL:  DefaultMCPURL,
		Client:  &http.Client{Timeout: 15 * time.Second},
	}
}

func (p *Provider) Name() string { return "exa" }

// REST requires an API key, but the hosted MCP server works keyless with
// rate limits, so the provider is always usable.
func (p *Provider) Configured() bool { return true }

// The spec requires ISO 8601 date-time for published-date filters; the CLI
// works with date-only strings, so widen the end of the window to cover the
// whole last day.
func dayStart(s string) string {
	if len(s) == 10 {
		return s + "T00:00:00Z"
	}
	return s
}

func dayEnd(s string) string {
	if len(s) == 10 {
		return s + "T23:59:59Z"
	}
	return s
}

// REST supports date and domain filters natively; the keyless MCP channel
// uses the web_search_advanced_exa tool, which supports the same filters
// (but no language).
func (p *Provider) FilterSupport() map[string]bool {
	return map[string]bool{
		"lang":         false,
		"after":        true,
		"before":       true,
		"site":         true,
		"exclude-site": true,
	}
}

type searchRequest struct {
	Query              string   `json:"query"`
	NumResults         int      `json:"numResults"`
	Contents           contents `json:"contents"`
	IncludeDomains     []string `json:"includeDomains,omitempty"`
	ExcludeDomains     []string `json:"excludeDomains,omitempty"`
	StartPublishedDate string   `json:"startPublishedDate,omitempty"`
	EndPublishedDate   string   `json:"endPublishedDate,omitempty"`
}

type contents struct {
	Highlights bool           `json:"highlights"`
	Summary    *summaryParams `json:"summary"`
}

// summaryParams mirrors the spec's contents.summary object; an empty value
// requests the default LLM summary. The field is an object, not a boolean.
type summaryParams struct {
	Query string `json:"query,omitempty"`
}

type searchResponse struct {
	Results []struct {
		Title         string   `json:"title"`
		URL           string   `json:"url"`
		PublishedDate string   `json:"publishedDate"`
		Highlights    []string `json:"highlights"`
		Summary       string   `json:"summary"`
		Text          string   `json:"text"`
		Score         *float64 `json:"score"`
	} `json:"results"`
}

func (p *Provider) Search(ctx context.Context, req search.Request) (search.SearchOutput, error) {
	if strings.TrimSpace(p.APIKey) != "" {
		return p.searchREST(ctx, req)
	}
	return p.searchMCP(ctx, req)
}

func (p *Provider) searchREST(ctx context.Context, req search.Request) (search.SearchOutput, error) {
	sr := searchRequest{
		Query:      req.Query,
		NumResults: req.Limit,
		Contents:   contents{Highlights: true, Summary: &summaryParams{}},
	}
	if len(req.Sites) > 0 {
		sr.IncludeDomains = req.Sites
	}
	if len(req.ExcludeSites) > 0 {
		sr.ExcludeDomains = req.ExcludeSites
	}
	if req.After != "" {
		sr.StartPublishedDate = dayStart(req.After)
	}
	if req.Before != "" {
		sr.EndPublishedDate = dayEnd(req.Before)
	}

	body, err := json.Marshal(sr)
	if err != nil {
		return search.SearchOutput{}, err
	}

	endpoint := strings.TrimRight(p.BaseURL, "/") + "/search"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return search.SearchOutput{}, err
	}
	httpReq.Header.Set("x-api-key", p.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.Client.Do(httpReq)
	if err != nil {
		return search.SearchOutput{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return search.SearchOutput{}, fmt.Errorf("exa: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return search.SearchOutput{}, fmt.Errorf("exa: read response: %w", err)
	}

	var probe struct {
		Results []jsontext.Value `json:"results"`
	}
	_ = json.Unmarshal(raw, &probe)

	var parsed searchResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return search.SearchOutput{}, fmt.Errorf("exa: decode response: %w", err)
	}

	out := make([]search.Result, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		snippet := strings.Join(r.Highlights, " ")
		if strings.TrimSpace(snippet) == "" {
			snippet = r.Summary
		}
		out = append(out, search.Result{
			Title:   r.Title,
			URL:     r.URL,
			Snippet: search.Truncate(strings.TrimSpace(snippet), search.SnippetMaxChars),
			Summary: strings.TrimSpace(r.Summary),
			Date:    search.NormalizeDate(r.PublishedDate),
			Score:   r.Score,
		})
	}
	rawOut := probe.Results
	if !req.Raw {
		rawOut = nil
	}
	return search.SearchOutput{Results: out, Raw: rawOut, Tier: tierKeyed}, nil
}

// searchMCP runs the keyless channel: the hosted MCP server's
// web_search_advanced_exa tool, which mirrors the REST filters and replies
// with a structured JSON payload.
func (p *Provider) searchMCP(ctx context.Context, req search.Request) (search.SearchOutput, error) {
	args := map[string]any{
		"query":            req.Query,
		"numResults":       req.Limit,
		"enableHighlights": true,
	}
	if len(req.Sites) > 0 {
		args["includeDomains"] = req.Sites
	}
	if len(req.ExcludeSites) > 0 {
		args["excludeDomains"] = req.ExcludeSites
	}
	if req.After != "" {
		args["startPublishedDate"] = req.After
	}
	if req.Before != "" {
		args["endPublishedDate"] = req.Before
	}

	text, err := mcp.CallTool(ctx, p.Client, strings.TrimRight(p.MCPURL, "/"), mcpToolSearch, args)
	if err != nil {
		return search.SearchOutput{}, err
	}

	var probe struct {
		Results []jsontext.Value `json:"results"`
	}
	_ = json.Unmarshal([]byte(text), &probe)

	var parsed mcpSearchResponse
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return search.SearchOutput{}, fmt.Errorf("exa mcp: decode response: %w", err)
	}

	out := make([]search.Result, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		snippet := strings.Join(r.Highlights, " ")
		if strings.TrimSpace(snippet) == "" {
			snippet = r.Summary
		}
		out = append(out, search.Result{
			Title:   r.Title,
			URL:     r.URL,
			Snippet: search.Truncate(strings.TrimSpace(snippet), search.SnippetMaxChars),
			Summary: strings.TrimSpace(r.Summary),
			Date:    search.NormalizeDate(r.PublishedDate),
			Score:   r.Score,
		})
	}
	if len(out) == 0 {
		msg := search.Truncate(strings.TrimSpace(text), 200)
		return search.SearchOutput{}, fmt.Errorf("exa mcp: no results parsed: %s", msg)
	}
	rawOut := probe.Results
	if !req.Raw {
		rawOut = nil
	}
	return search.SearchOutput{Results: out, Raw: rawOut, Tier: tierKeyless}, nil
}

type mcpSearchResponse struct {
	Results []struct {
		Title         string   `json:"title"`
		URL           string   `json:"url"`
		PublishedDate string   `json:"publishedDate"`
		Highlights    []string `json:"highlights"`
		Summary       string   `json:"summary"`
		Score         *float64 `json:"score"`
	} `json:"results"`
}
