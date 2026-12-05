package search

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"
)

type Provider interface {
	Name() string
	Configured() bool
	FilterSupport() map[string]bool
	Search(context.Context, Request) (SearchOutput, error)
}

// RequestedFilterNames lists the filter fields the CLI can request, in
// canonical order. Used to compute per-provider unsupported lists.
func RequestedFilterNames(req Request) []string {
	var names []string
	if req.Lang != "" {
		names = append(names, "lang")
	}
	if req.After != "" {
		names = append(names, "after")
	}
	if req.Before != "" {
		names = append(names, "before")
	}
	if len(req.Sites) > 0 {
		names = append(names, "site")
	}
	if len(req.ExcludeSites) > 0 {
		names = append(names, "exclude-site")
	}
	return names
}

// NormalizeDate converts any provider date representation into RFC3339.
// Date-only input is normalized to midnight UTC.
func NormalizeDate(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		time.RFC1123,
		time.RFC1123Z,
		"2006-01-02T15:04:05",
		"2006-01-02",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format(time.RFC3339)
		}
	}
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return t.Format(time.RFC3339)
		}
	}
	return s
}

func Truncate(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}
