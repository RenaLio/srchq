package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUsageKeylessNoNetwork(t *testing.T) {
	t.Setenv("TAVILY_API_KEY", "")
	t.Setenv("EXA_API_KEY", "")
	writeConfig(t, `
[providers.tavily]
base_url = "http://127.0.0.1:1"
`)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"usage"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "tavily  keyless") {
		t.Errorf("stdout = %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), "exa     unsupported") {
		t.Errorf("stdout = %q", stdout.String())
	}
}

func TestUsageRendersBars(t *testing.T) {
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

	t.Setenv("TAVILY_API_KEY", "tvly-test")
	t.Setenv("EXA_API_KEY", "")
	writeConfig(t, `
[providers.tavily]
base_url = "`+srv.URL+`"
`)

	var stdout, stderr bytes.Buffer
	code := execute([]string{"usage"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"Bootstrap",
		"plan", "500/15000", "3%",
		"paygo", "25/100", "25%",
		"key", "150/1000", "15%",
		"exa     unsupported",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "█") || !strings.Contains(out, "░") {
		t.Errorf("output missing progress bar:\n%s", out)
	}
}

func TestUsageUpstreamErrorExit4(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"detail":{"error":"Unauthorized"}}`)
	}))
	defer srv.Close()

	t.Setenv("TAVILY_API_KEY", "bad")
	writeConfig(t, `
[providers.tavily]
base_url = "`+srv.URL+`"
`)
	t.Setenv("EXA_API_KEY", "")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"usage"}, &stdout, &stderr)
	if code != 4 {
		t.Fatalf("exit = %d, want 4; stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "401") {
		t.Errorf("stderr = %q", stderr.String())
	}
}
