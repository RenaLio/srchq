package brave

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/RenaLio/srchq/internal/search"
)

const DefaultBaseURL = "https://api.search.brave.com"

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

func (p *Provider) Name() string { return "brave" }

func (p *Provider) Configured() bool { return strings.TrimSpace(p.APIKey) != "" }

func (p *Provider) FilterSupport() map[string]bool {
	return map[string]bool{
		"lang":         true,
		"after":        true,
		"before":       true,
		"site":         true,
		"exclude-site": true,
	}
}

type searchResponse struct {
	Web struct {
		Results []struct {
			Title         string   `json:"title"`
			URL           string   `json:"url"`
			Description   string   `json:"description"`
			PageAge       string   `json:"page_age"`
			ExtraSnippets []string `json:"extra_snippets"`
			MetaURL       struct {
				Favicon string `json:"favicon"`
			} `json:"meta_url"`
		} `json:"results"`
	} `json:"web"`
}

func (p *Provider) Search(ctx context.Context, req search.Request) (search.SearchOutput, error) {
	if !p.Configured() {
		return search.SearchOutput{}, search.ErrNotConfigured
	}
	query := req.Query
	if len(req.Sites) > 0 {
		query += " " + siteOperators(req.Sites)
	}
	if len(req.ExcludeSites) > 0 {
		query += " " + excludeSiteOperators(req.ExcludeSites)
	}
	if strings.TrimSpace(query) == "" || utf8.RuneCountInString(query) > 600 || len(strings.Fields(query)) > 75 {
		return search.SearchOutput{}, fmt.Errorf("brave: query must contain 1-600 characters and at most 75 words, including filters")
	}
	u, err := url.Parse(strings.TrimRight(p.BaseURL, "/") + "/res/v1/web/search")
	if err != nil {
		return search.SearchOutput{}, err
	}
	q := u.Query()
	q.Set("q", query)
	q.Set("count", strconv.Itoa(req.Limit))
	q.Set("result_filter", "web")
	q.Set("extra_snippets", "true")
	q.Set("text_decorations", "false")
	q.Set("operators_fallback", "false")
	if req.Lang != "" {
		q.Set("search_lang", searchLanguage(req.Lang))
	}
	if req.After != "" || req.Before != "" {
		q.Set("freshness", freshness(req.After, req.Before))
	}
	u.RawQuery = q.Encode()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return search.SearchOutput{}, err
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("X-Subscription-Token", p.APIKey)

	resp, err := p.Client.Do(httpReq)
	if err != nil {
		return search.SearchOutput{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return search.SearchOutput{}, fmt.Errorf("brave: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return search.SearchOutput{}, fmt.Errorf("brave: read response: %w", err)
	}
	var parsed searchResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return search.SearchOutput{}, fmt.Errorf("brave: decode response: %w", err)
	}
	var probe struct {
		Web struct {
			Results []jsontext.Value `json:"results"`
		} `json:"web"`
	}
	_ = json.Unmarshal(raw, &probe)

	out := make([]search.Result, 0, len(parsed.Web.Results))
	for _, r := range parsed.Web.Results {
		snippet := strings.TrimSpace(r.Description)
		summary := snippet
		if len(r.ExtraSnippets) > 0 {
			summary = strings.TrimSpace(summary + "\n" + strings.Join(r.ExtraSnippets, "\n"))
		}
		out = append(out, search.Result{
			Title:   r.Title,
			URL:     r.URL,
			Favicon: strings.TrimSpace(r.MetaURL.Favicon),
			Snippet: search.Truncate(snippet, search.SnippetMaxChars),
			Summary: summary,
			Date:    search.NormalizeDate(r.PageAge),
		})
	}
	var rawOut []jsontext.Value
	if req.Raw {
		rawOut = probe.Web.Results
	}
	return search.SearchOutput{Results: out, Raw: rawOut, Tier: "keyed"}, nil
}

func freshness(after, before string) string {
	switch {
	case after != "" && before != "":
		return after + "to" + before
	case after != "":
		return after + "to" + time.Now().UTC().Format("2006-01-02")
	default:
		return "1970-01-01to" + before
	}
}

func siteOperators(sites []string) string {
	parts := make([]string, len(sites))
	for i, site := range sites {
		parts[i] = "site:" + site
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

func searchLanguage(lang string) string {
	switch strings.ToLower(lang) {
	case "zh", "zh-cn", "zh-sg":
		return "zh-hans"
	case "zh-tw", "zh-hk":
		return "zh-hant"
	case "pt":
		return "pt-pt"
	case "no":
		return "nb"
	default:
		return strings.ToLower(lang)
	}
}

func excludeSiteOperators(sites []string) string {
	parts := make([]string, len(sites))
	for i, site := range sites {
		parts[i] = "-site:" + site
	}
	return strings.Join(parts, " ")
}
