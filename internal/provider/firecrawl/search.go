package firecrawl

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/RenaLio/srchq/internal/search"
)

const DefaultBaseURL = "https://api.firecrawl.dev"

const maxResults = 100

type Provider struct {
	APIKey     string
	BaseURL    string
	Client     *http.Client
	PDFSupport bool
}

func New(apiKey string) *Provider {
	return &Provider{APIKey: strings.TrimSpace(apiKey), BaseURL: DefaultBaseURL, PDFSupport: true, Client: &http.Client{Timeout: 65 * time.Second}}
}

func (p *Provider) Name() string     { return "firecrawl" }
func (p *Provider) Configured() bool { return true }

func (p *Provider) FilterSupport() map[string]bool {
	return map[string]bool{"lang": false, "after": true, "before": true, "site": true, "exclude-site": true}
}

type searchResponse struct {
	Success bool   `json:"success"`
	Error   string `json:"error"`
	Data    *struct {
		Web []jsontext.Value `json:"web"`
	} `json:"data"`
}

type searchResult struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
	Markdown    string `json:"markdown"`
	Metadata    struct {
		PublishedTime string `json:"publishedTime"`
		PublishedDate string `json:"publishedDate"`
		Title         string `json:"title"`
	} `json:"metadata"`
}

func (p *Provider) Search(ctx context.Context, req search.Request) (search.SearchOutput, error) {
	if strings.TrimSpace(req.Query) == "" || utf8.RuneCountInString(req.Query) > 500 {
		return search.SearchOutput{}, fmt.Errorf("firecrawl: query must contain 1-500 Unicode characters")
	}
	limit := req.Limit
	if limit < 1 {
		limit = 1
	}
	if limit > maxResults {
		limit = maxResults
	}
	payload := map[string]any{
		"query":      req.Query,
		"limit":      limit,
		"sources":    []string{"web"},
		"highlights": false,
	}
	if len(req.Sites) > 0 {
		payload["includeDomains"] = req.Sites
	}
	if len(req.ExcludeSites) > 0 && len(req.Sites) == 0 {
		payload["excludeDomains"] = req.ExcludeSites
	}
	if freshness := freshness(req.After, req.Before); freshness != "" {
		payload["tbs"] = freshness
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return search.SearchOutput{}, err
	}
	out, err := p.do(ctx, "/v2/search", body)
	if err != nil {
		return search.SearchOutput{}, err
	}
	if !out.Success || out.Data == nil {
		return search.SearchOutput{}, fmt.Errorf("firecrawl: unsuccessful response: %s", out.Error)
	}
	result := search.SearchOutput{Results: make([]search.Result, 0, len(out.Data.Web)), Tier: p.tier()}
	for _, raw := range out.Data.Web {
		var item searchResult
		if err := json.Unmarshal(raw, &item); err != nil {
			return search.SearchOutput{}, fmt.Errorf("firecrawl: decode result: %w", err)
		}
		if !matchesSites(item.URL, req.Sites, req.ExcludeSites) {
			continue
		}
		content := item.Markdown
		snippet := strings.TrimSpace(item.Description)
		if snippet == "" {
			snippet = strings.TrimSpace(content)
		}
		date := item.Metadata.PublishedTime
		if date == "" {
			date = item.Metadata.PublishedDate
		}
		result.Results = append(result.Results, search.Result{Title: firstNonEmpty(item.Title, item.Metadata.Title), URL: item.URL, Snippet: search.Truncate(snippet, search.SnippetMaxChars), Summary: snippet, Content: content, Date: normalizeDate(date)})
		if req.Raw {
			result.Raw = append(result.Raw, raw)
		}
	}
	return result, nil
}

func (p *Provider) do(ctx context.Context, path string, body []byte) (searchResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return searchResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		return searchResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return searchResponse{}, fmt.Errorf("firecrawl: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}
	var parsed searchResponse
	if err := json.UnmarshalRead(io.LimitReader(resp.Body, 16<<20), &parsed); err != nil {
		return searchResponse{}, fmt.Errorf("firecrawl: decode response: %w", err)
	}
	return parsed, nil
}

func (p *Provider) tier() string {
	if p.APIKey != "" {
		return "keyed"
	}
	return "keyless"
}

func freshness(after, before string) string {
	if after == "" && before == "" {
		return ""
	}
	value := "cdr:1"
	if date, err := time.Parse("2006-01-02", after); err == nil {
		value += ",cd_min:" + date.Format("01/02/2006")
	}
	if date, err := time.Parse("2006-01-02", before); err == nil {
		value += ",cd_max:" + date.Format("01/02/2006")
	}
	return value
}

func normalizeDate(value string) string {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, strings.TrimSpace(value)); err == nil {
			return t.Format(time.RFC3339)
		}
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func matchesSites(raw string, include, exclude []string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	matches := func(site string) bool {
		site = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(site)), ".")
		return site != "" && (host == site || strings.HasSuffix(host, "."+site))
	}
	for _, site := range exclude {
		if matches(site) {
			return false
		}
	}
	if len(include) == 0 {
		return true
	}
	for _, site := range include {
		if matches(site) {
			return true
		}
	}
	return false
}
