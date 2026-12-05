package tavily

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"srchq/internal/provider"
	"srchq/internal/types"
)

const DefaultBaseURL = "https://api.tavily.com"

type Provider struct {
	APIKey      string
	BaseURL     string
	SearchDepth string
	Client      *http.Client
}

func New(apiKey string) *Provider {
	return &Provider{
		APIKey:  apiKey,
		BaseURL: DefaultBaseURL,
		Client:  &http.Client{Timeout: 15 * time.Second},
	}
}

func (p *Provider) Name() string     { return "tavily" }
func (p *Provider) Configured() bool { return strings.TrimSpace(p.APIKey) != "" }

type searchRequest struct {
	Query                string `json:"query"`
	MaxResults           int    `json:"max_results"`
	IncludePublishedDate bool   `json:"include_published_date"`
	SearchDepth          string `json:"search_depth,omitempty"`
}

type searchResponse struct {
	Results []struct {
		Title         string   `json:"title"`
		URL           string   `json:"url"`
		Content       string   `json:"content"`
		Score         *float64 `json:"score"`
		PublishedDate string   `json:"published_date"`
	} `json:"results"`
}

func (p *Provider) Search(ctx context.Context, req types.Request) ([]types.Result, error) {
	if !p.Configured() {
		return nil, errors.New("TAVILY_API_KEY is not set")
	}

	body, err := json.Marshal(searchRequest{
		Query:                req.Query,
		MaxResults:           req.Limit,
		IncludePublishedDate: true,
	})
	if err != nil {
		return nil, err
	}

	endpoint := strings.TrimRight(p.BaseURL, "/") + "/search"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.Client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("tavily: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("tavily: read response: %w", err)
	}
	var parsed searchResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("tavily: decode response: %w", err)
	}

	out := make([]types.Result, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		out = append(out, types.Result{
			Title:   r.Title,
			URL:     r.URL,
			Snippet: provider.Truncate(strings.TrimSpace(r.Content), 4000),
			Date:    provider.NormalizeDate(r.PublishedDate),
			Score:   r.Score,
		})
	}
	return out, nil
}
