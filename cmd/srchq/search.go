package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/RenaLio/srchq/internal/config"
	"github.com/RenaLio/srchq/internal/output"
	"github.com/RenaLio/srchq/internal/provider/anysearch"
	"github.com/RenaLio/srchq/internal/provider/brave"
	"github.com/RenaLio/srchq/internal/provider/deepseek"
	"github.com/RenaLio/srchq/internal/provider/exa"
	"github.com/RenaLio/srchq/internal/provider/firecrawl"
	"github.com/RenaLio/srchq/internal/provider/keenable"
	"github.com/RenaLio/srchq/internal/provider/parallel"
	"github.com/RenaLio/srchq/internal/provider/searxng"
	"github.com/RenaLio/srchq/internal/provider/tavily"
	"github.com/RenaLio/srchq/internal/search"
)

// validSearchProvider lists the providers the search CLI can address.
var validSearchProviders = map[string]bool{"tavily": true, "exa": true, "keenable": true, "brave": true, "deepseek": true, "anysearch": true, "searxng": true, "firecrawl": true, "parallel": true}

func validSearchProvider(name string) bool { return validSearchProviders[name] }

func newSearchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   `search "query"`,
		Short: "Web search via a provider fallback chain",
		Example: `  srchq search "hono routing" --count 5
  srchq search "hono routing" --aggregate 2 --json
  srchq search "hono routing" --lang zh --after 2026-01-01 --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			return runSearch(cmd, args[0], cfg)
		},
	}
	cmd.SetUsageFunc(searchUsage)
	addSearchFlags(cmd)
	return cmd
}

// flagGroup renders one help section of the search usage.
type flagGroup struct {
	title string
	names []string
}

var searchFlagGroups = []flagGroup{
	{
		title: "Search options:",
		names: []string{"count", "provider", "aggregate", "lang", "after", "before", "site", "exclude-site"},
	},
	{
		title: "Output options:",
		names: []string{"json", "output", "explain", "raw"},
	},
}

func searchUsage(cmd *cobra.Command) error {
	var b strings.Builder
	b.WriteString("Usage:\n  srchq search \"query\" [flags]\n\n")
	if cmd.Example != "" {
		b.WriteString("Examples:\n" + cmd.Example + "\n")
	}

	flags := cmd.Flags()
	grouped := map[string]bool{}
	for _, g := range searchFlagGroups {
		fs := pflag.NewFlagSet(cmd.Name(), pflag.ContinueOnError)
		for _, name := range g.names {
			if f := flags.Lookup(name); f != nil {
				fs.AddFlag(f)
				grouped[name] = true
			}
		}
		if fs.HasAvailableFlags() {
			b.WriteString("\n" + g.title + "\n")
			b.WriteString(fs.FlagUsages())
		}
	}

	other := pflag.NewFlagSet(cmd.Name(), pflag.ContinueOnError)
	cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
		if !grouped[f.Name] && !f.Hidden {
			other.AddFlag(f)
		}
	})
	if other.HasAvailableFlags() {
		b.WriteString("\nFlags:\n")
		b.WriteString(other.FlagUsages())
	}

	if inherited := cmd.InheritedFlags(); inherited.HasAvailableFlags() {
		b.WriteString("\nGlobal Flags:\n")
		b.WriteString(inherited.FlagUsages())
	}

	_, err := fmt.Fprint(cmd.OutOrStderr(), b.String())
	return err
}

func addSearchFlags(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.IntP("count", "n", 0, "results per provider (default: 10 or config)")
	flags.StringP("provider", "p", "", "use only one provider: tavily | exa | keenable | brave | deepseek | anysearch | searxng | firecrawl | parallel")
	flags.String("lang", "", `filter results by language (e.g. "zh")`)
	flags.String("after", "", "only results published after YYYY-MM-DD")
	flags.String("before", "", "only results published before YYYY-MM-DD")
	flags.String("site", "", "comma-separated domains to include")
	flags.String("exclude-site", "", "comma-separated domains to exclude")
	flags.String("aggregate", "", `multi-provider parallel search: all | N (first N per order) | name[,name...]`)
	flags.Bool("raw", false, "include provider-native raw results")
	flags.StringP("output", "o", "", `save full output to file (.json → JSON, other → text)`)
	flags.Bool("json", false, "stable JSON output")
	flags.Bool("explain", false, "show per-provider attempts")
}

func runSearch(cmd *cobra.Command, query string, cfg *config.Config) error {
	query = strings.TrimSpace(query)
	if query == "" {
		return fmt.Errorf("query must not be empty")
	}

	count, _ := cmd.Flags().GetInt("count")
	providerName, _ := cmd.Flags().GetString("provider")
	lang := getFlag(cmd, "lang")
	after := getFlag(cmd, "after")
	before := getFlag(cmd, "before")
	rawFlag, _ := cmd.Flags().GetBool("raw")
	aggSpec, _ := cmd.Flags().GetString("aggregate")
	asJSON, _ := cmd.Flags().GetBool("json")
	explain, _ := cmd.Flags().GetBool("explain")
	outPath, _ := cmd.Flags().GetString("output")

	if count == 0 {
		count = cfg.Defaults.SearchLimit
	}
	if count < 1 || count > 20 {
		return fmt.Errorf("--count must be between 1 and 20")
	}
	if providerName != "" && !validSearchProvider(providerName) {
		return fmt.Errorf("unknown provider %q (want tavily, exa, keenable, brave, deepseek, anysearch, searxng, firecrawl or parallel)", providerName)
	}
	if providerName != "" && aggSpec != "" {
		return fmt.Errorf("-p and --aggregate are mutually exclusive")
	}
	if err := validateDate(after, "--after"); err != nil {
		return err
	}
	if err := validateDate(before, "--before"); err != nil {
		return err
	}

	sites, err := splitList(getFlag(cmd, "site"))
	if err != nil {
		return err
	}
	excludes, err := splitList(getFlag(cmd, "exclude-site"))
	if err != nil {
		return err
	}

	mode := "order"
	aggOrder := cfg.Defaults.SearchOrder
	if providerName != "" {
		mode = "single"
	}
	if aggSpec != "" {
		mode = "aggregate"
		if aggSpec == "all" {
			aggOrder = nil
		} else if n, perr := strconv.Atoi(aggSpec); perr == nil {
			if n < 1 {
				return fmt.Errorf("--aggregate count must be >= 1")
			}
			ord := cfg.Defaults.SearchOrder
			if n > len(ord) {
				n = len(ord)
			}
			aggOrder = ord[:n]
		} else {
			names := make([]string, 0, len(strings.Split(aggSpec, ",")))
			for _, name := range strings.Split(aggSpec, ",") {
				name = strings.TrimSpace(name)
				if name == "" {
					continue
				}
				if !validSearchProvider(name) {
					return fmt.Errorf("unknown provider %q in --aggregate", name)
				}
				names = append(names, name)
			}
			if len(names) == 0 {
				return fmt.Errorf("--aggregate: no providers specified")
			}
			aggOrder = names
		}
	}

	req := search.Request{
		Query:        query,
		Limit:        count,
		Lang:         lang,
		After:        after,
		Before:       before,
		Sites:        sites,
		ExcludeSites: excludes,
		Raw:          rawFlag,
	}

	var filters *search.Filters
	if lang != "" || after != "" || before != "" || len(sites) > 0 || len(excludes) > 0 {
		requested := map[string]string{}
		resolved := map[string]string{}
		if lang != "" {
			requested["lang"] = lang
		}
		if after != "" {
			requested["after"] = after
			resolved["after"] = after
		}
		if before != "" {
			requested["before"] = before
			resolved["before"] = before
		}
		if len(sites) > 0 {
			requested["site"] = strings.Join(sites, ",")
			resolved["site"] = strings.Join(sites, ",")
		}
		if len(excludes) > 0 {
			requested["exclude-site"] = strings.Join(excludes, ",")
			resolved["exclude-site"] = strings.Join(excludes, ",")
		}
		filters = &search.Filters{Requested: requested, Resolved: resolved}
	}

	eng := search.New([]search.Provider{newTavily(cfg), newExa(cfg), newKeenable(cfg), newDeepSeek(cfg), newBrave(cfg), newAnySearch(cfg), newSearXNG(cfg), newFirecrawl(cfg), newParallel(cfg)})

	searchTimeout, perr := time.ParseDuration(cfg.Engine.SearchTimeout)
	if perr != nil {
		searchTimeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), searchTimeout)
	defer cancel()

	searchResp, serr := eng.Search(ctx, req, mode, providerName, aggOrder)
	searchResp.Filters = filters

	if outPath != "" {
		payloadJSON := asJSON || strings.EqualFold(filepath.Ext(outPath), ".json")
		if werr := writeSearchFile(outPath, searchResp, payloadJSON, explain); werr != nil {
			return werr
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Output saved to %s\n", outPath)
		return serr
	}

	if asJSON {
		_ = output.JSON(cmd.OutOrStdout(), searchResp)
	} else {
		output.Text(cmd.OutOrStdout(), searchResp, explain)
	}
	return serr
}

func getFlag(cmd *cobra.Command, name string) string {
	v, _ := cmd.Flags().GetString(name)
	return v
}

func validateDate(value, flag string) error {
	if value == "" {
		return nil
	}
	if _, err := time.Parse("2006-01-02", value); err != nil {
		return fmt.Errorf("%s must be YYYY-MM-DD", flag)
	}
	return nil
}

func splitList(s string) ([]string, error) {
	var out []string
	for _, v := range strings.Split(s, ",") {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		out = append(out, v)
	}
	return out, nil
}

func writeSearchFile(path string, resp search.Response, asJSON, explain bool) error {
	if asJSON {
		return output.JSONFile(path, resp)
	}
	output.TextFile(path, resp, explain)
	return nil
}

func outFlag(cmd *cobra.Command) string {
	v, _ := cmd.Flags().GetString("output")
	return v
}

func newTavily(cfg *config.Config) *tavily.Provider {
	p := tavily.New(keyOr(os.Getenv("TAVILY_API_KEY"), cfg.Providers.Tavily.Key))
	p.BaseURL = firstNonEmpty(cfg.Providers.Tavily.BaseURL, p.BaseURL)
	p.SearchDepth = cfg.Providers.Tavily.SearchDepth
	p.ExtractDepth = cfg.Providers.Tavily.ExtractDepth
	if cfg.Providers.Tavily.SupportsPDF != nil {
		p.PDFSupport = *cfg.Providers.Tavily.SupportsPDF
	}
	return p
}

func newExa(cfg *config.Config) *exa.Provider {
	p := exa.New(keyOr(os.Getenv("EXA_API_KEY"), cfg.Providers.Exa.Key))
	p.BaseURL = firstNonEmpty(cfg.Providers.Exa.BaseURL, p.BaseURL)
	p.MCPURL = firstNonEmpty(cfg.Providers.Exa.MCPURL, p.MCPURL)
	if cfg.Providers.Exa.SupportsPDF != nil {
		p.PDFSupport = *cfg.Providers.Exa.SupportsPDF
	}
	return p
}

func newKeenable(cfg *config.Config) *keenable.Provider {
	p := keenable.New(keyOr(os.Getenv("KEENABLE_API_KEY"), cfg.Providers.Keenable.Key))
	p.BaseURL = firstNonEmpty(cfg.Providers.Keenable.BaseURL, p.BaseURL)
	return p
}

func newParallel(cfg *config.Config) *parallel.Provider {
	p := parallel.New(keyOr(os.Getenv("PARALLEL_API_KEY"), cfg.Providers.Parallel.Key))
	p.BaseURL = firstNonEmpty(cfg.Providers.Parallel.BaseURL, p.BaseURL)
	if cfg.Providers.Parallel.SupportsPDF != nil {
		p.PDFSupport = *cfg.Providers.Parallel.SupportsPDF
	}
	return p
}

func newFirecrawl(cfg *config.Config) *firecrawl.Provider {
	p := firecrawl.New(keyOr(os.Getenv("FIRECRAWL_API_KEY"), cfg.Providers.Firecrawl.Key))
	p.BaseURL = firstNonEmpty(cfg.Providers.Firecrawl.BaseURL, p.BaseURL)
	if cfg.Providers.Firecrawl.SupportsPDF != nil {
		p.PDFSupport = *cfg.Providers.Firecrawl.SupportsPDF
	}
	return p
}

func newSearXNG(cfg *config.Config) *searxng.Provider {
	return searxng.New(cfg.Providers.SearXNG.BaseURL)
}

func newAnySearch(cfg *config.Config) *anysearch.Provider {
	p := anysearch.New(keyOr(os.Getenv("ANYSEARCH_API_KEY"), cfg.Providers.AnySearch.Key))
	p.BaseURL = firstNonEmpty(cfg.Providers.AnySearch.BaseURL, p.BaseURL)
	return p
}

func newBrave(cfg *config.Config) *brave.Provider {
	p := brave.New(keyOr(os.Getenv("BRAVE_API_KEY"), cfg.Providers.Brave.Key))
	p.BaseURL = firstNonEmpty(cfg.Providers.Brave.BaseURL, p.BaseURL)
	return p
}

func newDeepSeek(cfg *config.Config) *deepseek.Provider {
	p := deepseek.New(keyOr(os.Getenv("DEEPSEEK_API_KEY"), cfg.Providers.DeepSeek.Key))
	if u := cfg.Providers.DeepSeek.BaseURL; u != "" {
		p.BaseURL = u
	}
	return p
}
