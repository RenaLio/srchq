package search

import (
	"encoding/json/jsontext"
)

type Request struct {
	Query        string
	Limit        int
	Lang         string
	After        string // YYYY-MM-DD
	Before       string // YYYY-MM-DD
	Sites        []string
	ExcludeSites []string
	Raw          bool
}

// Display and payload size presets; likely to move into global config later.
const SnippetMaxChars = 200

type Result struct {
	Score   *float64 `json:"score,omitempty"`
	Title   string   `json:"title"`
	URL     string   `json:"url"`
	Favicon string   `json:"favicon,omitempty"`
	Snippet string   `json:"snippet,omitempty"`
	Summary string   `json:"summary,omitempty"`
	Content string   `json:"content,omitempty"`
	Date    string   `json:"date,omitempty"`
}

type ProviderRun struct {
	Name        string           `json:"name"`
	Attempted   bool             `json:"attempted"`
	OK          bool             `json:"ok"`
	LatencyMS   int64            `json:"latency_ms"`
	Tier        string           `json:"tier,omitempty"`
	Unsupported []string         `json:"unsupported,omitempty"`
	Results     []Result         `json:"results,omitempty"`
	RawResults  []jsontext.Value `json:"rawresults,omitempty"`
	Error       string           `json:"error,omitempty"`
}

type Filters struct {
	Requested map[string]string `json:"requested,omitempty"`
	Resolved  map[string]string `json:"resolved,omitempty"`
}

type Response struct {
	Query     string        `json:"query"`
	Mode      string        `json:"mode"`
	Filters   *Filters      `json:"filters,omitempty"`
	Providers []ProviderRun `json:"providers"`
}

type SearchOutput struct {
	Results []Result
	Raw     []jsontext.Value
	Tier    string
}
