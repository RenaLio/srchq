package keenable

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

	"srchq/internal/search"
)

const DefaultBaseURL = "https://api.keenable.ai"

// Keyless requests must name the calling app (upstream requirement);
// missing header returns 400 missing_app_title.
const appTitle = "srchq"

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

func (p *Provider) Name() string { return "keenable" }

// Search has a dedicated public endpoint, so the provider is always
// usable; the key only upgrades quota (100k requests/month free).
func (p *Provider) Configured() bool { return true }

// The index has no language dimension. Sites and dates are native filters;
// note that a date window drops pages with no known publish date upstream.
func (p *Provider) FilterSupport() map[string]bool {
	return map[string]bool{
		"lang":         false,
		"after":        true,
		"before":       true,
		"site":         true,
		"exclude-site": true,
	}
}

func (p *Provider) tier() string {
	if strings.TrimSpace(p.APIKey) != "" {
		return "keyed"
	}
	return "keyless"
}

type searchRequest struct {
	Query           string   `json:"query"`
	MaxResults      int      `json:"max_results,omitempty"`
	Site            string   `json:"site,omitempty"`
	ExcludeDomains  []string `json:"exclude_domains,omitempty"`
	PublishedAfter  string   `json:"published_after,omitempty"`
	PublishedBefore string   `json:"published_before,omitempty"`
}

type searchResponse struct {
	Results []struct {
		Title       string `json:"title"`
		URL         string `json:"url"`
		Snippet     string `json:"snippet"`
		PublishedAt string `json:"published_at"`
	} `json:"results"`
}

func (p *Provider) Search(ctx context.Context, req search.Request) (search.SearchOutput, error) {
	sr := searchRequest{Query: req.Query, MaxResults: req.Limit}
	// One site uses the native parameter; several sites become site:
	// operators joined with OR in the query, per the upstream docs.
	if len(req.Sites) == 1 {
		sr.Site = req.Sites[0]
	} else if len(req.Sites) > 1 {
		ops := make([]string, len(req.Sites))
		for i, s := range req.Sites {
			ops[i] = "site:" + s
		}
		sr.Query = req.Query + " " + strings.Join(ops, " OR ")
	}
	sr.ExcludeDomains = req.ExcludeSites
	// Keenable accepts RFC 3339 full-date form; the _before bound then
	// covers the whole day upstream, so no client-side time padding.
	sr.PublishedAfter = req.After
	sr.PublishedBefore = req.Before

	body, err := json.Marshal(sr)
	if err != nil {
		return search.SearchOutput{}, err
	}

	endpoint := strings.TrimRight(p.BaseURL, "/") + "/v1/search"
	if strings.TrimSpace(p.APIKey) == "" {
		endpoint += "/public"
	}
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
		return search.SearchOutput{}, fmt.Errorf("keenable: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return search.SearchOutput{}, fmt.Errorf("keenable: read response: %w", err)
	}

	var probe struct {
		Results []jsontext.Value `json:"results"`
	}
	_ = json.Unmarshal(raw, &probe)

	var parsed searchResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return search.SearchOutput{}, fmt.Errorf("keenable: decode response: %w", err)
	}

	out := make([]search.Result, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		out = append(out, search.Result{
			Title:   r.Title,
			URL:     r.URL,
			Snippet: search.Truncate(strings.TrimSpace(r.Snippet), search.SnippetMaxChars),
			Date:    search.NormalizeDate(r.PublishedAt),
		})
	}
	rawOut := probe.Results
	if !req.Raw {
		rawOut = nil
	}
	return search.SearchOutput{Results: out, Raw: rawOut, Tier: p.tier()}, nil
}

// authorize authenticates the request: API key on the keyed endpoint,
// app-title header on the public (keyless) endpoint.
func (p *Provider) authorize(httpReq *http.Request) {
	if strings.TrimSpace(p.APIKey) != "" {
		httpReq.Header.Set("X-API-Key", p.APIKey)
	} else {
		httpReq.Header.Set("X-Keenable-Title", appTitle)
	}
}
