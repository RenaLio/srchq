package searxng

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/RenaLio/srchq/internal/search"
)

type Provider struct {
	BaseURL string
	Client  *http.Client
}

func New(baseURL string) *Provider {
	return &Provider{BaseURL: strings.TrimSpace(baseURL), Client: &http.Client{Timeout: 15 * time.Second}}
}

func (p *Provider) Name() string     { return "searxng" }
func (p *Provider) Configured() bool { return strings.TrimSpace(p.BaseURL) != "" }
func (p *Provider) FilterSupport() map[string]bool {
	return map[string]bool{"lang": true, "site": true, "exclude-site": true, "after": false, "before": false}
}

type searchResponse struct {
	Results             []jsontext.Value `json:"results"`
	Error               string           `json:"error"`
	UnresponsiveEngines [][]string       `json:"unresponsive_engines"`
}

type searchResult struct {
	Title         string   `json:"title"`
	URL           string   `json:"url"`
	Content       string   `json:"content"`
	Score         *float64 `json:"score"`
	PublishedDate string   `json:"publishedDate"`
}

func (p *Provider) Search(ctx context.Context, req search.Request) (search.SearchOutput, error) {
	if !p.Configured() {
		return search.SearchOutput{}, search.ErrNotConfigured
	}
	endpoint, err := url.Parse(strings.TrimRight(p.BaseURL, "/") + "/search")
	if err != nil {
		return search.SearchOutput{}, err
	}
	if (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return search.SearchOutput{}, fmt.Errorf("searxng: base_url must be an HTTP(S) instance URL without credentials, query or fragment")
	}
	params := endpoint.Query()
	params.Set("q", req.Query)
	params.Set("format", "json")
	params.Set("categories", "general")
	params.Set("pageno", "1")
	if req.Lang != "" {
		params.Set("language", req.Lang)
	}
	endpoint.RawQuery = params.Encode()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return search.SearchOutput{}, err
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "srchq")
	resp, err := p.Client.Do(httpReq)
	if err != nil {
		return search.SearchOutput{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		return search.SearchOutput{}, fmt.Errorf("searxng: HTTP 403: JSON output may be disabled; enable search.formats: [html, json] on the instance or check its access policy")
	}
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return search.SearchOutput{}, fmt.Errorf("searxng: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}
	var parsed searchResponse
	if err := json.UnmarshalRead(io.LimitReader(resp.Body, 4<<20), &parsed); err != nil {
		return search.SearchOutput{}, fmt.Errorf("searxng: decode JSON response (check JSON output and instance access): %w", err)
	}
	if parsed.Error != "" {
		return search.SearchOutput{}, fmt.Errorf("searxng: %s", parsed.Error)
	}
	if parsed.Results == nil {
		return search.SearchOutput{}, fmt.Errorf("searxng: missing results in JSON response")
	}
	if len(parsed.Results) == 0 && len(parsed.UnresponsiveEngines) > 0 {
		return search.SearchOutput{}, fmt.Errorf("searxng: no results; upstream engines failed: %v", parsed.UnresponsiveEngines)
	}
	out := search.SearchOutput{Tier: "keyless", Results: make([]search.Result, 0)}
	for _, raw := range parsed.Results {
		var r searchResult
		if err := json.Unmarshal(raw, &r); err != nil {
			return search.SearchOutput{}, fmt.Errorf("searxng: decode result: %w", err)
		}
		if !matchesSites(r.URL, req.Sites, req.ExcludeSites) {
			continue
		}
		out.Results = append(out.Results, search.Result{Title: r.Title, URL: r.URL, Score: r.Score, Snippet: search.Truncate(strings.TrimSpace(r.Content), search.SnippetMaxChars), Summary: r.Content, Date: normalizeDate(r.PublishedDate)})
		if req.Raw {
			out.Raw = append(out.Raw, raw)
		}
		if req.Limit > 0 && len(out.Results) >= req.Limit {
			break
		}
	}
	return out, nil
}

func matchesSites(raw string, include, exclude []string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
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

func normalizeDate(value string) string {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"} {
		if date, err := time.Parse(layout, strings.TrimSpace(value)); err == nil {
			return date.Format(time.RFC3339)
		}
	}
	return ""
}
