package fetch

import (
	"context"
	"errors"
)

// Page is the provider-side view of one fetched URL. Adapters fill it;
// engine-owned fields (source, attempts) live in PageResult.
type Page struct {
	URL       string `json:"url"`
	Title     string `json:"title,omitempty"`
	Content   string `json:"content,omitempty"`
	OK        bool   `json:"ok"`
	Format    string `json:"format,omitempty"`
	Error     string `json:"error,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Tier      string `json:"tier,omitempty"`
}

// PageResult is the user-facing output: the fetched page plus engine
// bookkeeping. Embedding keeps the JSON shape flat.
type PageResult struct {
	Page
	Source   string    `json:"source,omitempty"`
	Attempts []Attempt `json:"attempts,omitempty"`
}

type Attempt struct {
	Provider  string `json:"provider"`
	Attempted bool   `json:"attempted"`
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
	LatencyMS int64  `json:"latency_ms"`
}

type Response struct {
	URLs  []string     `json:"urls"`
	Pages []PageResult `json:"pages"`
}

type Provider interface {
	Name() string
	Configured() bool
	// SupportsPDF declares whether this provider extracts text from PDF
	// URLs reliably. The engine routes PDF links accordingly.
	SupportsPDF() bool
	// Metered declares whether this provider consumes remote quota. The
	// engine's max-try cap counts only metered providers; local-style
	// providers (free, no quota) stay reachable regardless of the cap.
	Metered() bool
	Fetch(context.Context, []string, int) ([]Page, error)
}

var ErrNotConfigured = errors.New("provider not configured")

func Truncate(s string, max int) (string, bool) {
	if max <= 0 {
		return s, false
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s, false
	}
	return string(runes[:max]), true
}

func ErrorText(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "overall timeout"
	}
	return err.Error()
}
