package output

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"strings"

	"srchq/internal/types"
)

func JSON(w io.Writer, resp types.Response) error {
	if err := json.MarshalWrite(w, resp, jsontext.WithIndent("  ")); err != nil {
		return err
	}
	_, err := fmt.Fprintln(w)
	return err
}

func Text(w io.Writer, resp types.Response, explain bool) {
	var chosen *types.ProviderRun
	for i := range resp.Providers {
		if resp.Providers[i].OK {
			chosen = &resp.Providers[i]
			break
		}
	}

	if chosen == nil {
		fmt.Fprintln(w, "no provider answered")
	} else {
		fmt.Fprintf(w, "%s · ok · %dms · %d results\n\n", chosen.Name, chosen.LatencyMS, len(chosen.Results))
		for i, r := range chosen.Results {
			title := strings.TrimSpace(r.Title)
			if title == "" {
				title = r.URL
			}
			if r.Date != "" {
				fmt.Fprintf(w, "%d. %s · %s\n", i+1, title, r.Date)
			} else {
				fmt.Fprintf(w, "%d. %s\n", i+1, title)
			}
			fmt.Fprintf(w, "   %s\n", r.URL)
			if snippet := oneLine(r.Snippet, 240); snippet != "" {
				fmt.Fprintf(w, "   %s\n", snippet)
			}
			fmt.Fprintln(w)
		}
	}

	if explain {
		fmt.Fprintln(w, "[explain]")
		for _, run := range resp.Providers {
			switch {
			case !run.Attempted:
				status := "not attempted"
				if run.Error == "not configured" {
					status = "not configured"
				}
				fmt.Fprintf(w, "  %-8s %s\n", run.Name, status)
			case run.OK:
				fmt.Fprintf(w, "  %-8s ok        %dms  %d results\n", run.Name, run.LatencyMS, len(run.Results))
			default:
				fmt.Fprintf(w, "  %-8s failed    %dms  %s\n", run.Name, run.LatencyMS, oneLine(run.Error, 120))
			}
		}
	}
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) > max {
		return string(runes[:max])
	}
	return s
}
