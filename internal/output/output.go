package output

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/RenaLio/srchq/internal/search"
)

func writeFile(path string, write func(io.Writer) error) error {
	dir := filepath.Dir(path)
	created := false
	if dir != "" && dir != "." {
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			created = true
		} else if err != nil {
			return err
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := write(f); err != nil {
		return err
	}
	if created {
		if werr := ignoreDirContents(dir); werr != nil {
			return werr
		}
	}
	return nil
}

// ignoreDirContents drops a .gitignore into a freshly created output
// directory (like tvly does), keeping fetched scratch data out of git.
// Existing directories and .gitignore files are never touched.
func ignoreDirContents(dir string) error {
	gitignore := filepath.Join(dir, ".gitignore")
	if _, err := os.Stat(gitignore); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.WriteFile(gitignore, []byte("*\n"), 0o644)
}

// JSONFile writes the JSON payload to path, creating parent directories.
func JSONFile(path string, resp search.Response) error {
	return writeFile(path, func(w io.Writer) error { return JSON(w, resp) })
}

// TextFile writes the text rendering to path.
func TextFile(path string, resp search.Response, explain bool) error {
	return writeFile(path, func(w io.Writer) error {
		Text(w, resp, explain)
		return nil
	})
}

func JSON(w io.Writer, resp search.Response) error {
	if err := json.MarshalWrite(w, resp, jsontext.WithIndent("  ")); err != nil {
		return err
	}
	_, err := fmt.Fprintln(w)
	return err
}

func Text(w io.Writer, resp search.Response, explain bool) {
	if resp.Mode == "aggregate" {
		textAggregate(w, resp, explain)
		return
	}

	var chosen *search.ProviderRun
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

func textAggregate(w io.Writer, resp search.Response, explain bool) {
	fmt.Fprintf(w, "aggregate · %d providers\n\n", len(resp.Providers))
	answered := false
	for _, run := range resp.Providers {
		if !run.OK {
			continue
		}
		answered = true
		fmt.Fprintf(w, "── %s · %dms · %d results", run.Name, run.LatencyMS, len(run.Results))
		if len(run.Unsupported) > 0 {
			fmt.Fprintf(w, " · unsupported: %s", strings.Join(run.Unsupported, ", "))
		}
		fmt.Fprintln(w)
		for i, r := range run.Results {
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
	if !answered {
		fmt.Fprintln(w, "no provider answered")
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
