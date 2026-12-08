package anysearch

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

	"github.com/RenaLio/srchq/internal/search"
)

const DefaultBaseURL = "https://api.anysearch.com"

const maxResults = 10

type Provider struct {
	APIKey  string
	BaseURL string
	Client  *http.Client
}

func New(apiKey string) *Provider {
	return &Provider{APIKey: strings.TrimSpace(apiKey), BaseURL: DefaultBaseURL, Client: &http.Client{Timeout: 35 * time.Second}}
}

func (p *Provider) Name() string     { return "anysearch" }
func (p *Provider) Configured() bool { return true }

func (p *Provider) FilterSupport() map[string]bool {
	return map[string]bool{"lang": true, "after": false, "before": false, "site": false, "exclude-site": false}
}

type searchRequest struct {
	Query      string `json:"query"`
	MaxResults int    `json:"max_results"`
	Language   string `json:"language,omitempty"`
	Format     string `json:"format"`
}

type searchResponse struct {
	Code      *int   `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
	Data      *struct {
		Results []jsontext.Value `json:"results"`
	} `json:"data"`
}

type searchResult struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Snippet     string `json:"snippet"`
	Content     string `json:"content"`
	PublishedAt string `json:"published_at"`
}

func (p *Provider) Search(ctx context.Context, req search.Request) (search.SearchOutput, error) {
	limit := req.Limit
	if limit < 1 || limit > maxResults {
		limit = maxResults
	}
	body, err := json.Marshal(searchRequest{Query: req.Query, MaxResults: limit, Language: req.Lang, Format: "markdown"})
	if err != nil {
		return search.SearchOutput{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.BaseURL, "/")+"/v1/search", bytes.NewReader(body))
	if err != nil {
		return search.SearchOutput{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	resp, err := p.Client.Do(httpReq)
	if err != nil {
		return search.SearchOutput{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return search.SearchOutput{}, fmt.Errorf("anysearch: HTTP %d; request_id=%s: %s", resp.StatusCode, resp.Header.Get("X-Request-ID"), strings.TrimSpace(string(detail)))
	}
	var parsed searchResponse
	if err := json.UnmarshalRead(io.LimitReader(resp.Body, 8<<20), &parsed); err != nil {
		return search.SearchOutput{}, fmt.Errorf("anysearch: decode response: %w", err)
	}
	if parsed.Code == nil || *parsed.Code != 0 || parsed.Data == nil {
		return search.SearchOutput{}, fmt.Errorf("anysearch: unsuccessful response; request_id=%s: %s", parsed.RequestID, parsed.Message)
	}
	out := search.SearchOutput{Results: make([]search.Result, 0, len(parsed.Data.Results)), Tier: "keyless"}
	if p.APIKey != "" {
		out.Tier = "keyed"
	}
	for _, raw := range parsed.Data.Results {
		var r searchResult
		if err := json.Unmarshal(raw, &r); err != nil {
			return search.SearchOutput{}, fmt.Errorf("anysearch: decode result: %w", err)
		}
		out.Results = append(out.Results, search.Result{
			Title: r.Title, URL: r.URL, Snippet: search.Truncate(strings.TrimSpace(r.Snippet), search.SnippetMaxChars),
			Summary: strings.TrimSpace(r.Snippet), Content: r.Content, Date: absoluteDate(r.PublishedAt),
		})
	}
	if req.Raw {
		out.Raw = parsed.Data.Results
	}
	return out, nil
}

func absoluteDate(value string) string {
	value = strings.TrimSpace(value)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02", "2006-01-02 15:04:05"} {
		if date, err := time.Parse(layout, value); err == nil {
			return date.Format(time.RFC3339)
		}
	}
	return ""
}
