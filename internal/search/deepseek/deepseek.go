package deepseek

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
	"unicode/utf8"

	"srchq/internal/search"
)

const DefaultBaseURL = "https://api.deepseek.com"

// maxQueryRunes is the upstream hard limit on the query field: 1-128
// Unicode characters, operators included.
const maxQueryRunes = 128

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

func (p *Provider) Name() string { return "deepseek" }

// DeepSeek's tools API is keyed-only: no anonymous channel exists.
func (p *Provider) Configured() bool { return strings.TrimSpace(p.APIKey) != "" }

// All five filters are supported through query operators (site:, -site:,
// lang:, after:, before:) rather than structured parameters.
func (p *Provider) FilterSupport() map[string]bool {
	return map[string]bool{
		"lang":         true,
		"after":        true,
		"before":       true,
		"site":         true,
		"exclude-site": true,
	}
}

func (p *Provider) tier() string { return "keyed" }

type searchRequest struct {
	Query       string `json:"query"`
	Count       int    `json:"count,omitempty"`
	NeedContent bool   `json:"need_content"`
}

type searchResponse struct {
	Results []struct {
		RerankScore *float64 `json:"rerank_score"`
		Title       string   `json:"title"`
		URL         string   `json:"url"`
		Snippet     string   `json:"snippet"`
		Summary     string   `json:"summary"`
		Content     string   `json:"content"`
		SiteIcon    *string  `json:"site_icon"`
		Date        *string  `json:"date"`
	} `json:"results"`
}

func (p *Provider) Search(ctx context.Context, req search.Request) (search.SearchOutput, error) {
	sr := searchRequest{
		Query:       composeQuery(req),
		Count:       req.Limit,
		NeedContent: true,
	}

	body, err := json.Marshal(sr)
	if err != nil {
		return search.SearchOutput{}, err
	}

	endpoint := strings.TrimRight(p.BaseURL, "/") + "/v1/tools/search"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return search.SearchOutput{}, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+p.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.Client.Do(httpReq)
	if err != nil {
		return search.SearchOutput{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return search.SearchOutput{}, fmt.Errorf("deepseek: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return search.SearchOutput{}, fmt.Errorf("deepseek: read response: %w", err)
	}

	var probe struct {
		Results []jsontext.Value `json:"results"`
	}
	_ = json.Unmarshal(raw, &probe)

	var parsed searchResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return search.SearchOutput{}, fmt.Errorf("deepseek: decode response: %w", err)
	}

	out := make([]search.Result, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		out = append(out, search.Result{
			Score:   r.RerankScore,
			Title:   r.Title,
			URL:     r.URL,
			Snippet: search.Truncate(strings.TrimSpace(r.Snippet), search.SnippetMaxChars),
			Summary: strings.TrimSpace(r.Summary),
			Content: r.Content,
			Favicon: deref(r.SiteIcon),
			Date:    search.NormalizeDate(deref(r.Date)),
		})
	}
	rawOut := probe.Results
	if !req.Raw {
		rawOut = nil
	}
	return search.SearchOutput{Results: out, Raw: rawOut, Tier: p.tier()}, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}

// composeQuery folds the CLI filters into DeepSeek's query operators and
// enforces the upstream 128-rune hard limit. Operators are hard filters the
// user asked for, so they win over query text: the query is truncated to
// make room, and operators are dropped from the end only when even a
// minimal query cannot fit alongside them.
func composeQuery(req search.Request) string {
	ops := make([]string, 0, len(req.Sites)+len(req.ExcludeSites)+3)
	for _, s := range req.Sites {
		ops = append(ops, "site:"+s)
	}
	for _, s := range req.ExcludeSites {
		ops = append(ops, "-site:"+s)
	}
	if req.Lang != "" {
		ops = append(ops, "lang:"+req.Lang)
	}
	if req.After != "" {
		ops = append(ops, "after:"+req.After)
	}
	if req.Before != "" {
		ops = append(ops, "before:"+req.Before)
	}

	opsLen := 0
	for _, op := range ops {
		opsLen += utf8.RuneCountInString(op) + 1 // joining space
	}
	// Drop operators from the end while even a minimal query (1 rune) plus
	// the remaining operators cannot fit.
	for len(ops) > 0 && opsLen+1 > maxQueryRunes {
		opsLen -= utf8.RuneCountInString(ops[len(ops)-1]) + 1
		ops = ops[:len(ops)-1]
	}

	budget := maxQueryRunes - opsLen
	if len(ops) > 0 {
		budget-- // joining space between query and the first operator
	}
	return search.Truncate(req.Query, budget) + strings.Join(prefixSpace(ops), "")
}

func prefixSpace(ops []string) []string {
	if len(ops) == 0 {
		return nil
	}
	out := make([]string, len(ops))
	for i, op := range ops {
		out[i] = " " + op
	}
	return out
}
