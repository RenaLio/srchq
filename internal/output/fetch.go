package output

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"strings"

	"github.com/RenaLio/srchq/internal/fetch"
)

// FetchJSONFile writes the JSON payload to path.
func FetchJSONFile(path string, resp fetch.Response) error {
	return writeFile(path, func(w io.Writer) error { return FetchJSON(w, resp) })
}

// FetchTextFile writes the text rendering to path.
func FetchTextFile(path string, resp fetch.Response, explain bool) error {
	return writeFile(path, func(w io.Writer) error {
		FetchText(w, resp, explain)
		return nil
	})
}

func FetchJSON(w io.Writer, resp fetch.Response) error {
	if err := json.MarshalWrite(w, resp, jsontext.WithIndent("  ")); err != nil {
		return err
	}
	_, err := fmt.Fprintln(w)
	return err
}

func FetchText(w io.Writer, resp fetch.Response, explain bool) {
	ok := 0
	for _, p := range resp.Pages {
		if p.Page.OK {
			ok++
		}
	}
	fmt.Fprintf(w, "%d urls · %d ok · %d failed\n\n", len(resp.Pages), ok, len(resp.Pages)-ok)

	for i, p := range resp.Pages {
		if !p.Page.OK {
			fmt.Fprintf(w, "%d. %s · failed · %s\n", i+1, p.Page.URL, p.Page.Error)
			printAttempts(w, p, explain)
			fmt.Fprintln(w)
			continue
		}

		source := p.Source
		if source == "" {
			source = "?"
		}
		format := p.Page.Format
		if format == "" {
			format = "?"
		}
		title := ""
		if p.Page.Title != "" {
			title = " · " + p.Page.Title
		}
		tier := ""
		if p.Page.Tier != "" {
			tier = " · " + p.Page.Tier
		}
		truncated := ""
		if p.Page.Truncated {
			truncated = " · truncated"
		}
		fmt.Fprintf(w, "%d. %s%s · %s%s · %s · %d chars%s\n", i+1, p.Page.URL, title, source, tier, format, len([]rune(p.Page.Content)), truncated)
		fmt.Fprintln(w, strings.Repeat("─", 60))
		fmt.Fprintln(w, p.Page.Content)
		printAttempts(w, p, explain)
		fmt.Fprintln(w)
	}
}

func printAttempts(w io.Writer, p fetch.PageResult, explain bool) {
	if !explain || len(p.Attempts) == 0 {
		return
	}
	fmt.Fprintln(w, "   [explain]")
	for _, a := range p.Attempts {
		status := "failed"
		switch {
		case !a.Attempted:
			status = "skipped"
		case a.OK:
			status = "ok"
		}
		msg := ""
		if a.Error != "" {
			msg = "  " + oneLine(a.Error, 100)
		}
		fmt.Fprintf(w, "     %-8s %-7s %dms%s\n", a.Provider, status, a.LatencyMS, msg)
	}
}
