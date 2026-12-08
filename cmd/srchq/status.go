package main

import (
	"fmt"
	"os"
	"strings"

	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/spf13/cobra"

	"github.com/RenaLio/srchq/internal/config"
)

type statusProvider struct {
	Surface string `json:"surface"` // search | fetch
	Name    string `json:"name"`
	Mode    string `json:"mode"`               // keyed | keyless | local | no key
	Tier    string `json:"tier"`               // effective tier a search/fetch would report
	KeyFrom string `json:"key_from,omitempty"` // env | config | "" (keyless/local)
}

type statusOutput struct {
	ConfigPath string           `json:"config_path"`
	ConfigUsed string           `json:"config_used"` // loaded | defaults
	Providers  []statusProvider `json:"providers"`
	Defaults   statusDefaults   `json:"defaults"`
}

type statusDefaults struct {
	SearchLimit int      `json:"search_limit"`
	SearchOrder []string `json:"search_order"`
	FetchOrder  []string `json:"fetch_order"`
}

func newStatusCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show effective configuration and provider modes (no network)",
		Long: `Show which providers are usable and at what tier, plus the effective
defaults. Purely local: no network requests, keys are never printed —
only where they come from (env or config).`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			flagPath, _ := cmd.Flags().GetString("config")
			path, explicit := config.ResolvePath(flagPath)
			used := "loaded"
			if !explicit {
				if _, statErr := os.Stat(path); statErr != nil {
					used = "defaults"
				}
			}
			return runStatus(cmd, cfg, path, used)
		},
	}
	cmd.Flags().Bool("json", false, "stable JSON output")
	return cmd
}

func runStatus(cmd *cobra.Command, cfg *config.Config, configPath, configUsed string) error {
	out := statusOutput{
		ConfigPath: configPath,
		ConfigUsed: configUsed,
		Providers: []statusProvider{
			tavilyStatus("search", keyOr(os.Getenv("TAVILY_API_KEY"), cfg.Providers.Tavily.Key), cfg.Providers.Tavily.SearchDepth),
			tavilyStatus("fetch", keyOr(os.Getenv("TAVILY_API_KEY"), cfg.Providers.Tavily.Key), cfg.Providers.Tavily.ExtractDepth),
			exaStatus("search", keyOr(os.Getenv("EXA_API_KEY"), cfg.Providers.Exa.Key)),
			exaStatus("fetch", keyOr(os.Getenv("EXA_API_KEY"), cfg.Providers.Exa.Key)),
			keenableStatus("search", keyOr(os.Getenv("KEENABLE_API_KEY"), cfg.Providers.Keenable.Key)),
			keenableStatus("fetch", keyOr(os.Getenv("KEENABLE_API_KEY"), cfg.Providers.Keenable.Key)),
			braveStatus("search", keyOr(os.Getenv("BRAVE_API_KEY"), cfg.Providers.Brave.Key)),
			anysearchStatus("search", keyOr(os.Getenv("ANYSEARCH_API_KEY"), cfg.Providers.AnySearch.Key)),
			anysearchStatus("fetch", keyOr(os.Getenv("ANYSEARCH_API_KEY"), cfg.Providers.AnySearch.Key)),
			deepseekStatus("search", keyOr(os.Getenv("DEEPSEEK_API_KEY"), cfg.Providers.DeepSeek.Key)),
			deepseekStatus("fetch", keyOr(os.Getenv("DEEPSEEK_API_KEY"), cfg.Providers.DeepSeek.Key)),
			searxngStatus(cfg.Providers.SearXNG.BaseURL),
			firecrawlStatus("search", keyOr(os.Getenv("FIRECRAWL_API_KEY"), cfg.Providers.Firecrawl.Key)),
			firecrawlStatus("fetch", keyOr(os.Getenv("FIRECRAWL_API_KEY"), cfg.Providers.Firecrawl.Key)),
			parallelStatus("search", keyOr(os.Getenv("PARALLEL_API_KEY"), cfg.Providers.Parallel.Key)),
			parallelStatus("fetch", keyOr(os.Getenv("PARALLEL_API_KEY"), cfg.Providers.Parallel.Key)),
			{Surface: "fetch", Name: "local", Mode: "local", Tier: "local"},
		},
		Defaults: statusDefaults{
			SearchLimit: cfg.Defaults.SearchLimit,
			SearchOrder: cfg.Defaults.SearchOrder,
			FetchOrder:  cfg.Defaults.FetchOrder,
		},
	}

	if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
		return json.MarshalWrite(cmd.OutOrStdout(), out, jsontext.WithIndent("  "))
	}

	writeStatusText(cmd, out)
	return nil
}

// tavilyStatus derives the access mode and tier for one surface. depth is
// search_depth on the search surface and extract_depth on fetch.
func tavilyStatus(surface, key, depth string) statusProvider {
	mode := "keyless"
	keyFrom := ""
	if strings.TrimSpace(key) != "" {
		mode = "keyed"
		keyFrom = "env"
		if os.Getenv("TAVILY_API_KEY") == "" {
			keyFrom = "config"
		}
	}
	if strings.TrimSpace(depth) == "" {
		depth = "basic"
	}
	return statusProvider{Surface: surface, Name: "tavily", Mode: mode, Tier: mode + "_" + depth, KeyFrom: keyFrom}
}

func exaStatus(surface, key string) statusProvider {
	mode := "keyless"
	keyFrom := ""
	if strings.TrimSpace(key) != "" {
		mode = "keyed"
		keyFrom = "env"
		if os.Getenv("EXA_API_KEY") == "" {
			keyFrom = "config"
		}
	}
	return statusProvider{Surface: surface, Name: "exa", Mode: mode, Tier: mode, KeyFrom: keyFrom}
}

func keenableStatus(surface, key string) statusProvider {
	mode := "keyless"
	keyFrom := ""
	if strings.TrimSpace(key) != "" {
		mode = "keyed"
		keyFrom = "env"
		if os.Getenv("KEENABLE_API_KEY") == "" {
			keyFrom = "config"
		}
	}
	return statusProvider{Surface: surface, Name: "keenable", Mode: mode, Tier: mode, KeyFrom: keyFrom}
}

// deepseek is keyed-only: without a key the provider is simply unusable.
func deepseekStatus(surface, key string) statusProvider {
	mode := "no key"
	keyFrom := ""
	tier := ""
	if strings.TrimSpace(key) != "" {
		mode = "keyed"
		tier = "keyed"
		keyFrom = "env"
		if os.Getenv("DEEPSEEK_API_KEY") == "" {
			keyFrom = "config"
		}
	}
	return statusProvider{Surface: surface, Name: "deepseek", Mode: mode, Tier: tier, KeyFrom: keyFrom}
}

func anysearchStatus(surface, key string) statusProvider {
	mode, keyFrom := "keyless", ""
	if strings.TrimSpace(key) != "" {
		mode, keyFrom = "keyed", "config"
		if os.Getenv("ANYSEARCH_API_KEY") != "" {
			keyFrom = "env"
		}
	}
	return statusProvider{Surface: surface, Name: "anysearch", Mode: mode, Tier: mode, KeyFrom: keyFrom}
}

func parallelStatus(surface, key string) statusProvider {
	mode, tier, keyFrom := "no key", "", ""
	if strings.TrimSpace(key) != "" {
		mode, tier, keyFrom = "keyed", "keyed", "config"
		if os.Getenv("PARALLEL_API_KEY") != "" {
			keyFrom = "env"
		}
	}
	return statusProvider{Surface: surface, Name: "parallel", Mode: mode, Tier: tier, KeyFrom: keyFrom}
}

func firecrawlStatus(surface, key string) statusProvider {
	mode, keyFrom := "keyless", ""
	if strings.TrimSpace(key) != "" {
		mode, keyFrom = "keyed", "config"
		if os.Getenv("FIRECRAWL_API_KEY") != "" {
			keyFrom = "env"
		}
	}
	return statusProvider{Surface: surface, Name: "firecrawl", Mode: mode, Tier: mode, KeyFrom: keyFrom}
}

func searxngStatus(baseURL string) statusProvider {
	p := statusProvider{Surface: "search", Name: "searxng", Mode: "not configured"}
	if strings.TrimSpace(baseURL) != "" {
		p.Mode = "keyless"
		p.Tier = "keyless"
	}
	return p
}

func braveStatus(surface, key string) statusProvider {
	mode, tier, keyFrom := "no key", "", ""
	if strings.TrimSpace(key) != "" {
		mode, tier, keyFrom = "keyed", "keyed", "config"
		if os.Getenv("BRAVE_API_KEY") != "" {
			keyFrom = "env"
		}
	}
	return statusProvider{Surface: surface, Name: "brave", Mode: mode, Tier: tier, KeyFrom: keyFrom}
}

func writeStatusText(cmd *cobra.Command, out statusOutput) {
	w := cmd.OutOrStdout()
	note := ""
	if out.ConfigUsed == "defaults" {
		note = " (not found — using defaults)"
	}
	fmt.Fprintf(w, "config   %s%s\n", out.ConfigPath, note)
	fmt.Fprintf(w, "defaults limit=%d  search_order=%s  fetch_order=%s\n",
		out.Defaults.SearchLimit,
		strings.Join(out.Defaults.SearchOrder, ","),
		strings.Join(out.Defaults.FetchOrder, ","))
	fmt.Fprintln(w)
	for _, p := range out.Providers {
		line := fmt.Sprintf("%-8s %-8s", p.Surface, p.Name)
		if p.Tier != "" {
			line += " " + p.Tier
		}
		switch {
		case p.KeyFrom != "":
			line += "  (key from " + p.KeyFrom + ")"
		case p.Mode == "keyless":
			line += "  (no key)"
		case p.Mode == "not configured":
			line += "  (base_url required)"
		case p.Mode == "no key":
			line += "  (key required)"
		}
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
}
