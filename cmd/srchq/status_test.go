package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestStatusJSONProvidersAndNoSecret(t *testing.T) {
	t.Setenv("TAVILY_API_KEY", "tvly-super-secret")
	t.Setenv("EXA_API_KEY", "")
	t.Setenv("SRCHQ_TAVILY_URL", "")
	t.Setenv("SRCHQ_EXA_URL", "")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"status", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}

	if strings.Contains(stdout.String(), "tvly-super-secret") {
		t.Fatal("status must never print the API key")
	}

	var out struct {
		ConfigPath string `json:"config_path"`
		ConfigUsed string `json:"config_used"`
		Providers  []struct {
			Surface string `json:"surface"`
			Name    string `json:"name"`
			Mode    string `json:"mode"`
			Tier    string `json:"tier"`
			KeyFrom string `json:"key_from"`
		} `json:"providers"`
		Defaults struct {
			SearchLimit int      `json:"search_limit"`
			SearchOrder []string `json:"search_order"`
		} `json:"defaults"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("decode status output: %v\n%s", err, stdout.String())
	}

	if out.ConfigUsed != "defaults" && out.ConfigUsed != "loaded" {
		t.Errorf("config_used = %q", out.ConfigUsed)
	}
	bySurface := func(surface, name string) *struct {
		Surface string
		Name    string
		Mode    string
		Tier    string
		KeyFrom string
	} {
		for i := range out.Providers {
			p := &out.Providers[i]
			if p.Surface == surface && p.Name == name {
				return &struct {
					Surface string
					Name    string
					Mode    string
					Tier    string
					KeyFrom string
				}{p.Surface, p.Name, p.Mode, p.Tier, p.KeyFrom}
			}
		}
		return nil
	}

	tv := bySurface("search", "tavily")
	if tv == nil {
		t.Fatal("missing tavily search row")
	}
	if tv.Mode != "keyed" || tv.Tier != "keyed_basic" || tv.KeyFrom != "env" {
		t.Errorf("tavily search row = %+v", tv)
	}
	ex := bySurface("search", "exa")
	if ex == nil {
		t.Fatal("missing exa search row")
	}
	if ex.Mode != "keyless" || ex.Tier != "keyless" || ex.KeyFrom != "" {
		t.Errorf("exa search row = %+v", ex)
	}
	local := bySurface("fetch", "local")
	if local == nil || local.Mode != "local" {
		t.Errorf("missing local fetch row")
	}
	if out.Defaults.SearchLimit != 10 {
		t.Errorf("search_limit = %d, want 10", out.Defaults.SearchLimit)
	}
}

func TestStatusTextNoSecretAndKeysFromConfig(t *testing.T) {
	t.Setenv("TAVILY_API_KEY", "")
	t.Setenv("EXA_API_KEY", "")
	t.Setenv("SRCHQ_TAVILY_URL", "")

	var stdout, stderr bytes.Buffer
	code := execute([]string{"status"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}

	for _, want := range []string{"keyless_basic", "keyless", "local"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("text output missing %q:\n%s", want, stdout.String())
		}
	}
	if strings.Contains(stdout.String(), "(key from") {
		t.Errorf("no key should be configured here:\n%s", stdout.String())
	}
}
