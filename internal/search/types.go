package search

type Request struct {
	Query string
	Limit int
}

type Result struct {
	Title   string   `json:"title"`
	URL     string   `json:"url"`
	Snippet string   `json:"snippet,omitempty"`
	Date    string   `json:"date,omitempty"`
	Score   *float64 `json:"score,omitempty"`
}

type ProviderRun struct {
	Name      string   `json:"name"`
	Attempted bool     `json:"attempted"`
	OK        bool     `json:"ok"`
	LatencyMS int64    `json:"latency_ms"`
	Results   []Result `json:"results,omitempty"`
	Error     string   `json:"error,omitempty"`
}

type Response struct {
	Query     string        `json:"query"`
	Mode      string        `json:"mode"`
	Providers []ProviderRun `json:"providers"`
}
