package parallel

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"github.com/RenaLio/srchq/internal/search"
)

func (p *Provider) FilterSupport() map[string]bool {
	return map[string]bool{"lang": false, "after": true, "before": false, "site": true, "exclude-site": true}
}

type sourcePolicy struct {
	IncludeDomains []string `json:"include_domains,omitempty"`
	ExcludeDomains []string `json:"exclude_domains,omitempty"`
	AfterDate      string   `json:"after_date,omitempty"`
}

type searchRequest struct {
	SearchQueries    []string `json:"search_queries"`
	Mode             string   `json:"mode"`
	AdvancedSettings struct {
		MaxResults   int           `json:"max_results"`
		SourcePolicy *sourcePolicy `json:"source_policy,omitempty"`
	} `json:"advanced_settings"`
}

func (p *Provider) Search(ctx context.Context, req search.Request) (search.SearchOutput, error) {
	if !p.Configured() {
		return search.SearchOutput{}, search.ErrNotConfigured
	}
	payload := searchRequest{SearchQueries: []string{req.Query}, Mode: "fast"}
	payload.AdvancedSettings.MaxResults = req.Limit
	if len(req.Sites) > 0 || len(req.ExcludeSites) > 0 || req.After != "" {
		payload.AdvancedSettings.SourcePolicy = &sourcePolicy{IncludeDomains: req.Sites, ExcludeDomains: req.ExcludeSites, AfterDate: req.After}
	}
	var parsed struct {
		Results []jsontext.Value `json:"results"`
	}
	if err := p.post(ctx, "/v1/search", payload, &parsed); err != nil {
		return search.SearchOutput{}, err
	}
	if parsed.Results == nil {
		return search.SearchOutput{}, fmt.Errorf("parallel: missing search results")
	}
	out := search.SearchOutput{Results: make([]search.Result, 0, len(parsed.Results)), Tier: "keyed"}
	for _, raw := range parsed.Results {
		var item struct {
			Title       string   `json:"title"`
			URL         string   `json:"url"`
			PublishDate string   `json:"publish_date"`
			Excerpts    []string `json:"excerpts"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return search.SearchOutput{}, fmt.Errorf("parallel: decode result: %w", err)
		}
		summary := strings.Join(item.Excerpts, "\n\n")
		out.Results = append(out.Results, search.Result{Title: item.Title, URL: item.URL, Snippet: search.Truncate(strings.TrimSpace(summary), search.SnippetMaxChars), Summary: summary, Date: normalizeDate(item.PublishDate)})
		if req.Raw {
			out.Raw = append(out.Raw, raw)
		}
	}
	return out, nil
}

func normalizeDate(value string) string {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02"} {
		if date, err := time.Parse(layout, strings.TrimSpace(value)); err == nil {
			return date.Format(time.RFC3339)
		}
	}
	return ""
}
