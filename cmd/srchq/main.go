package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/RenaLio/srchq/internal/search"
)

// version 由 release workflow 通过 -ldflags "-X main.version=..." 注入
// （tag 形如 v0.1.0，本身带 v 前缀）；本地构建默认 v0.0.1。
var version = "v0.0.1"

type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string {
	if e.err == nil {
		return ""
	}
	return e.err.Error()
}

func (e *exitError) Unwrap() error { return e.err }

func main() {
	os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr))
}

func execute(args []string, stdout, stderr io.Writer) int {
	root := newRootCmd()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)

	if err := root.Execute(); err != nil {
		var ee *exitError
		if errors.As(err, &ee) {
			if ee.err != nil {
				fmt.Fprintf(stderr, "error: %v\n", ee.err)
			}
			return ee.code
		}
		fmt.Fprintf(stderr, "error: %v\n", err)
		switch {
		case errors.Is(err, search.ErrNotConfigured):
			return 5
		case errors.Is(err, search.ErrAllFailed):
			return 3
		default:
			return 2
		}
	}
	return 0
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "srchq",
		Short: "Agent web toolbox — search, fetch, and more. Any key, or none.",
		Long: `srchq is a web toolbox for AI agents: one binary, one config, one
fallback chain for everything that touches the web.

  search  web search via Tavily, Exa, Keenable, DeepSeek, Brave, AnySearch, SearXNG, Firecrawl and Parallel
          in a fallback chain
  fetch   clean page content via Tavily, Exa, Keenable, DeepSeek, AnySearch, Firecrawl and Parallel,
          plus a local readability fetcher as the last resort
  status  show effective config and provider modes (no network)
  usage   provider credit usage as a progress bar (tavily; needs a key)
  mcp     run srchq as an MCP server over stdio
          (tools: srchq_web_search, srchq_web_fetch)

More capabilities (library docs, code lookup, and friends) plug into the
same chain as they land. Every result reports which provider answered and
at what tier, so you can always tell where the data came from. Works with
zero configuration — keyless access is built in.`,
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate("srchq {{.Version}}\n")
	root.PersistentFlags().String("config", "", "path to config file (default: platform config dir)")
	root.AddCommand(newSearchCmd())
	root.AddCommand(newFetchCmd())
	root.AddCommand(newConfigCmd())
	root.AddCommand(newStatusCmd())
	root.AddCommand(newUsageCmd())
	root.AddCommand(newMCPCmd())
	return root
}
