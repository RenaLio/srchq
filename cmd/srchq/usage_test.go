package main

import (
	"bytes"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUsageKeylessNoNetwork(t *testing.T) {
	t.Setenv("TAVILY_API_KEY", "")
	t.Setenv("EXA_API_KEY", "")
	t.Setenv("KEENABLE_API_KEY", "")
	t.Setenv("DEEPSEEK_API_KEY", "")
	writeConfig(t, `
[providers.tavily]
base_url = "http://127.0.0.1:1"

[providers.keenable]
base_url = "http://127.0.0.1:1"
`)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"usage"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	out := stdout.String()
	// 无 key：keyless 说明行，而非余额数字。
	if !strings.Contains(out, "tavily") || !strings.Contains(out, "keyless") {
		t.Errorf("tavily keyless line missing:\n%s", out)
	}
	if !strings.Contains(out, "keenable") || !strings.Contains(out, "needs a key") {
		t.Errorf("keenable keyless line missing:\n%s", out)
	}
	if !strings.Contains(out, "exa") || !strings.Contains(out, "cannot query balance") {
		t.Errorf("exa unsupported line missing:\n%s", out)
	}
	if !strings.Contains(out, "deepseek") || !strings.Contains(out, "needs a key") {
		t.Errorf("deepseek keyless line missing:\n%s", out)
	}
}

func TestUsageRendersTavilyBars(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/usage" {
			t.Errorf("path = %q, want /usage", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer tvly-test" {
			t.Errorf("auth = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"key":{"usage":150,"limit":1000},"account":{"current_plan":"Bootstrap","plan_usage":500,"plan_limit":15000,"paygo_usage":25,"paygo_limit":100}}`)
	}))
	defer srv.Close()
	writeConfig(t, `
[providers.tavily]
base_url = "`+srv.URL+`"
`)
	t.Setenv("TAVILY_API_KEY", "tvly-test")
	t.Setenv("EXA_API_KEY", "")
	t.Setenv("KEENABLE_API_KEY", "")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"usage"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"Bootstrap", "15%", "150/1000 requests", "500/15000", "25/100"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestUsageKeenableBalance(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/billing" {
			t.Errorf("path = %q, want /v1/billing", r.URL.Path)
		}
		if r.Header.Get("X-API-Key") != "keen-test" {
			t.Errorf("key header = %q", r.Header.Get("X-API-Key"))
		}
		io.WriteString(w, `{"object":"billing","prices":[],"account":{"balance":{"available":{"amount":396.48,"amount_decimal":"396.48","currency":"usd"}},"billing_url":"https://app.keenable.ai/console/billing","as_of":"2026-11-30T10:00:00.000Z"}}`)
	}))
	defer srv.Close()
	writeConfig(t, `
[providers.keenable]
base_url = "`+srv.URL+`"
`)
	t.Setenv("KEENABLE_API_KEY", "keen-test")
	t.Setenv("TAVILY_API_KEY", "")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"usage"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "396.48 USD") {
		t.Errorf("keenable balance missing:\n%s", out)
	}
}

func TestUsageJSONShape(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"key":{"usage":150,"limit":1000},"account":{"current_plan":"Bootstrap","plan_usage":0,"plan_limit":0,"paygo_usage":0,"paygo_limit":0}}`)
	}))
	defer srv.Close()
	writeConfig(t, `
[providers.tavily]
base_url = "`+srv.URL+`"
`+keylessOffline)
	t.Setenv("TAVILY_API_KEY", "tvly-test")
	t.Setenv("EXA_API_KEY", "")
	t.Setenv("KEENABLE_API_KEY", "")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"usage", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	var report struct {
		Providers []struct {
			Provider string `json:"provider"`
			Snapshot *struct {
				Provider string   `json:"provider"`
				PlanName string   `json:"plan_name"`
				Used     *float64 `json:"used"`
				Total    *float64 `json:"total"`
				Unit     string   `json:"unit"`
			} `json:"snapshot,omitempty"`
			Error string `json:"error,omitempty"`
			Note  string `json:"note,omitempty"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode: %v\n%s", err, stdout.String())
	}
	if len(report.Providers) != 9 {
		t.Fatalf("providers = %d, want 9", len(report.Providers))
	}
	first := report.Providers[0]
	if first.Provider != "tavily" || first.Snapshot == nil || first.Snapshot.Unit != "requests" {
		t.Fatalf("first = %+v", first)
	}
	if first.Snapshot.Used == nil || *first.Snapshot.Used != 150 {
		t.Errorf("used = %v, want 150", first.Snapshot.Used)
	}
	if report.Providers[1].Provider != "keenable" || report.Providers[1].Snapshot == nil || report.Providers[1].Snapshot.PlanName != "keyless" {
		t.Errorf("keenable = %+v, want keyless note snapshot", report.Providers[1])
	}
	// deepseek 实现了 usage, 排在 exa(unsupported) 之前。
	if report.Providers[2].Provider != "deepseek" || report.Providers[2].Snapshot == nil || report.Providers[2].Snapshot.PlanName != "keyless" {
		t.Errorf("deepseek = %+v, want keyless note snapshot", report.Providers[2])
	}
	if report.Providers[3].Provider != "firecrawl" || report.Providers[3].Snapshot == nil || report.Providers[3].Snapshot.PlanName != "keyless" {
		t.Errorf("firecrawl = %+v, want keyless snapshot", report.Providers[3])
	}
	if report.Providers[4].Provider != "exa" || report.Providers[4].Note == "" {
		t.Errorf("exa = %+v, want unsupported note", report.Providers[4])
	}
	if report.Providers[5].Provider != "brave" || report.Providers[5].Note == "" {
		t.Errorf("brave = %+v, want unsupported note", report.Providers[5])
	}
	if report.Providers[6].Provider != "anysearch" || report.Providers[6].Note == "" {
		t.Errorf("anysearch = %+v, want unsupported note", report.Providers[6])
	}
	if report.Providers[7].Provider != "parallel" || report.Providers[7].Note == "" {
		t.Errorf("parallel = %+v, want unsupported note", report.Providers[7])
	}
	if report.Providers[8].Provider != "searxng" || report.Providers[8].Note == "" {
		t.Errorf("searxng = %+v, want unsupported note", report.Providers[8])
	}
}

func TestUsageAllQueriesFailedExit4(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"detail":"bad key"}`)
	}))
	defer srv.Close()
	writeConfig(t, `
[providers.tavily]
base_url = "`+srv.URL+`"

[providers.keenable]
base_url = "http://127.0.0.1:1"

[providers.deepseek]
base_url = "http://127.0.0.1:1"
[providers.firecrawl]
base_url = "http://127.0.0.1:1"
`)
	t.Setenv("FIRECRAWL_API_KEY", "bad")
	t.Setenv("TAVILY_API_KEY", "bad")
	t.Setenv("KEENABLE_API_KEY", "bad")
	t.Setenv("DEEPSEEK_API_KEY", "bad")
	t.Setenv("EXA_API_KEY", "")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"usage"}, &stdout, &stderr)
	if code != 4 {
		t.Fatalf("exit = %d, want 4; stderr = %s", code, stderr.String())
	}
}
