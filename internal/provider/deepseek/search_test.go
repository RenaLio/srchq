package deepseek

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RenaLio/srchq/internal/search"
)

func TestSearchKeyedSendsRequestAndMapsResults(t *testing.T) {
	var gotAuth, gotPath string
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		io.WriteString(w, `{"results":[
			{"rerank_score":2.1,"title":"DeepSeek doc","url":"https://docs.example/guide","snippet":"a guide","summary":"a long summary","content":"full body","site_icon":"https://docs.example/icon.png","date":"2026-11-30T00:00:00+00:00"},
			{"rerank_score":1.0,"title":"No meta","url":"https://b.example","snippet":"s","summary":"","content":"c","site_icon":null,"date":null}
		]}`)
	}))
	defer srv.Close()

	p := New("sk_test")
	p.BaseURL = srv.URL

	out, err := p.Search(context.Background(), search.Request{Query: "golang error handling", Limit: 5, Raw: true})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	if gotPath != "/v1/tools/search" {
		t.Errorf("path = %q, want /v1/tools/search", gotPath)
	}
	if gotAuth != "Bearer sk_test" {
		t.Errorf("auth = %q", gotAuth)
	}
	if gotBody["need_content"] != true {
		t.Errorf("need_content = %v, want true", gotBody["need_content"])
	}
	if gotBody["count"] != float64(5) {
		t.Errorf("count = %v, want 5", gotBody["count"])
	}
	if out.Tier != "keyed" {
		t.Errorf("tier = %q, want keyed", out.Tier)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want 2", len(out.Results))
	}
	got := out.Results[0]
	if got.Score == nil || *got.Score != 2.1 {
		t.Errorf("score = %v, want 2.1 unnormalized", got.Score)
	}
	if got.Favicon != "https://docs.example/icon.png" {
		t.Errorf("favicon = %q", got.Favicon)
	}
	if got.Date != "2026-11-30T00:00:00Z" {
		t.Errorf("date = %q", got.Date)
	}
	if got.Summary != "a long summary" || got.Content != "full body" {
		t.Errorf("summary/content = %q/%q", got.Summary, got.Content)
	}
	if out.Results[1].Favicon != "" || out.Results[1].Date != "" {
		t.Errorf("nullable fields must map to empty: %+v", out.Results[1])
	}
	if len(out.Raw) != 2 {
		t.Fatalf("raw = %d entries, want 2", len(out.Raw))
	}
}

func TestSearchComposesQueryOperators(t *testing.T) {
	var gotBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		io.WriteString(w, `{"results":[]}`)
	}))
	defer srv.Close()

	p := New("k")
	p.BaseURL = srv.URL

	if _, err := p.Search(context.Background(), search.Request{
		Query:        "golang generics",
		Limit:        1,
		Lang:         "zh,en",
		After:        "2025-01-01",
		Before:       "2026-06-30",
		Sites:        []string{"go.dev"},
		ExcludeSites: []string{"medium.com"},
	}); err != nil {
		t.Fatal(err)
	}
	q, _ := gotBody["query"].(string)
	for _, want := range []string{"site:go.dev", "-site:medium.com", "lang:zh,en", "after:2025-01-01", "before:2026-06-30"} {
		if !strings.Contains(q, want) {
			t.Errorf("query = %q, missing %q", q, want)
		}
	}
}

func TestSearchQueryBudgetTruncatesQueryKeepsOps(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("word ", 40)) // ~199 runes
	req := search.Request{Query: long, Limit: 1, Lang: "zh", After: "2025-01-01"}

	got := composeQuery(req)
	if n := len([]rune(got)); n > maxQueryRunes {
		t.Errorf("composed query = %d runes, want <= %d", n, maxQueryRunes)
	}
	// Operators are hard filters: they survive, the query text is what gets cut.
	for _, want := range []string{"lang:zh", "after:2025-01-01"} {
		if !strings.Contains(got, want) {
			t.Errorf("composed = %q, operators must survive over query text", got)
		}
	}

	// Query alone over the limit is truncated to 128.
	req.Lang = ""
	got = composeQuery(req)
	if n := len([]rune(got)); n > maxQueryRunes {
		t.Errorf("plain long query = %d runes, want <= %d", n, maxQueryRunes)
	}
}

func TestSearchNotConfiguredWithoutKey(t *testing.T) {
	p := New("")
	if p.Configured() {
		t.Fatal("deepseek is keyed-only; empty key must be unconfigured")
	}
}

func TestSearchFilterSupportAllTrue(t *testing.T) {
	p := New("k")
	for _, name := range []string{"lang", "after", "before", "site", "exclude-site"} {
		if !p.FilterSupport()[name] {
			t.Errorf("filter %q should be supported via query operators", name)
		}
	}
}

func TestSearchReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		io.WriteString(w, `{"error":{"message":"Insufficient Balance","code":"insufficient_credits"}}`)
	}))
	defer srv.Close()

	p := New("k")
	p.BaseURL = srv.URL

	_, err := p.Search(context.Background(), search.Request{Query: "q", Limit: 1})
	if err == nil || !strings.Contains(err.Error(), "402") {
		t.Fatalf("err = %v, want HTTP 402", err)
	}
}
