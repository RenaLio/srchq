package tavily

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/RenaLio/srchq/internal/search"
)

type searchRequest struct {
	Query                 string   `json:"query"`
	MaxResults            int      `json:"max_results"`
	IncludePublishedDate  bool     `json:"include_published_date"`
	IncludeFavicon        bool     `json:"include_favicon"`
	SearchDepth           string   `json:"search_depth,omitempty"`
	Language              string   `json:"language,omitempty"`
	FilterByLanguage      bool     `json:"filter_by_language,omitempty"`
	StartDate             string   `json:"start_date,omitempty"`
	EndDate               string   `json:"end_date,omitempty"`
	FilterByPublishedDate bool     `json:"filter_by_published_date,omitempty"`
	IncludeDomains        []string `json:"include_domains,omitempty"`
	ExcludeDomains        []string `json:"exclude_domains,omitempty"`
}

type searchResponse struct {
	Results []struct {
		Title         string   `json:"title"`
		URL           string   `json:"url"`
		Favicon       string   `json:"favicon"`
		Content       string   `json:"content"`
		Score         *float64 `json:"score"`
		PublishedDate string   `json:"published_date"`
	} `json:"results"`
}

// 所有过滤器原生支持（language/start_date/include_domains/...）。
func (p *Provider) FilterSupport() map[string]bool {
	return map[string]bool{
		"lang": true, "after": true, "before": true,
		"site": true, "exclude-site": true,
	}
}

func (p *Provider) Search(ctx context.Context, req search.Request) (search.SearchOutput, error) {
	sr := searchRequest{
		Query:                req.Query,
		MaxResults:           req.Limit,
		IncludePublishedDate: true,
		IncludeFavicon:       true,
		SearchDepth:          p.SearchDepth,
	}
	if req.Lang != "" {
		sr.Language = req.Lang
		sr.FilterByLanguage = true
	}
	if req.After != "" {
		sr.StartDate = req.After
	}
	if req.Before != "" {
		sr.EndDate = req.Before
	}
	// Without this flag Tavily keeps results that carry no detectable
	// publish date, which would leak undated pages through an explicit
	// date window; the caller asked for the window, so filter strictly.
	if req.After != "" || req.Before != "" {
		sr.FilterByPublishedDate = true
	}
	if len(req.Sites) > 0 {
		sr.IncludeDomains = req.Sites
	}
	if len(req.ExcludeSites) > 0 {
		sr.ExcludeDomains = req.ExcludeSites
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
	p.authorize(httpReq)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.Client.Do(httpReq)
	if err != nil {
		return search.SearchOutput{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return search.SearchOutput{}, fmt.Errorf("tavily: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return search.SearchOutput{}, fmt.Errorf("tavily: read response: %w", err)
	}

	var probe struct {
		Results []jsontext.Value `json:"results"`
	}
	_ = json.Unmarshal(raw, &probe)

	var parsed searchResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return search.SearchOutput{}, fmt.Errorf("tavily: decode response: %w", err)
	}

	out := make([]search.Result, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		content := strings.TrimSpace(r.Content)
		out = append(out, search.Result{
			Title:   r.Title,
			URL:     r.URL,
			Favicon: strings.TrimSpace(r.Favicon),
			Snippet: search.Truncate(content, search.SnippetMaxChars),
			Content: content,
			Date:    search.NormalizeDate(r.PublishedDate),
			Score:   r.Score,
		})
	}
	rawOut := probe.Results
	if !req.Raw {
		rawOut = nil
	}
	return search.SearchOutput{Results: out, Raw: rawOut, Tier: p.access() + "_" + p.searchDepth()}, nil
}

func (p *Provider) searchDepth() string {
	if s := strings.TrimSpace(p.SearchDepth); s != "" {
		return s
	}
	return "basic"
}
