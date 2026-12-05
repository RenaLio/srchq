package exa

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"srchq/internal/search"
)

const DefaultBaseURL = "https://api.exa.ai"

type Provider struct {
	APIKey  string
	BaseURL string
	Client  *http.Client
}

func New(apiKey string) *Provider {
	return &Provider{
		APIKey:  apiKey,
		BaseURL: DefaultBaseURL,
		Client:  &http.Client{Timeout: 15 * time.Second},
	}
}

func (p *Provider) Name() string     { return "exa" }
func (p *Provider) Configured() bool { return strings.TrimSpace(p.APIKey) != "" }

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

// Exa has no language capability; dates and domains are native parameters.
func (p *Provider) FilterSupport() map[string]bool {
	return map[string]bool{
		"lang": false, "after": true, "before": true,
		"site": true, "exclude-site": true,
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
	if !p.Configured() {
		return search.SearchOutput{}, errors.New("EXA_API_KEY is not set")
	}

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
	return search.SearchOutput{Results: out, Raw: rawOut, Tier: "keyed"}, nil
}
