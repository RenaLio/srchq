package main

import (
	"encoding/json/v2"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"srchq/internal/config"
)

const usageBarWidth = 20

func newUsageCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "usage",
		Short: "Show provider credit usage (tavily only, requires key)",
		Long: `Show credit/quota usage per provider as a progress bar. Only tavily
supports balance queries today; exa standard keys cannot query balance.
Keyless access is free and rate-limited — there is nothing to query.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			return runUsage(cmd, cfg)
		},
	}
	return cmd
}

type tavilyUsageResponse struct {
	Key struct {
		Usage int  `json:"usage"`
		Limit *int `json:"limit"`
	} `json:"key"`
	Account struct {
		CurrentPlan string `json:"current_plan"`
		PlanUsage   int    `json:"plan_usage"`
		PlanLimit   int    `json:"plan_limit"`
		PaygoUsage  int    `json:"paygo_usage"`
		PaygoLimit  int    `json:"paygo_limit"`
	} `json:"account"`
}

func runUsage(cmd *cobra.Command, cfg *config.Config) error {
	w := cmd.OutOrStdout()

	key := keyOr(os.Getenv("TAVILY_API_KEY"), cfg.Providers.Tavily.Key)
	if strings.TrimSpace(key) == "" {
		fmt.Fprintln(w, "tavily  keyless — free rate-limited access, no balance to query")
		fmt.Fprintln(w, "exa     unsupported — standard keys cannot query balance")
		return nil
	}

	usage, err := fetchTavilyUsage(cmd, cfg, key)
	if err != nil {
		return err
	}

	plan := usage.Account.CurrentPlan
	if plan == "" {
		plan = "?"
	}
	fmt.Fprintf(w, "tavily  (plan %s)\n", plan)
	fmt.Fprintln(w, "  "+quotaLine("plan", usage.Account.PlanUsage, usage.Account.PlanLimit))
	if usage.Account.PaygoLimit > 0 {
		fmt.Fprintln(w, "  "+quotaLine("paygo", usage.Account.PaygoUsage, usage.Account.PaygoLimit))
	}
	if usage.Key.Limit != nil {
		fmt.Fprintln(w, "  "+quotaLine("key", usage.Key.Usage, *usage.Key.Limit))
	}
	fmt.Fprintln(w, "exa     unsupported — standard keys cannot query balance")
	return nil
}

func fetchTavilyUsage(cmd *cobra.Command, cfg *config.Config, key string) (*tavilyUsageResponse, error) {
	base := firstNonEmpty(
		os.Getenv("SRCHQ_TAVILY_URL"),
		cfg.Providers.Tavily.BaseURL,
		"https://api.tavily.com",
	)

	req, err := http.NewRequestWithContext(cmd.Context(), http.MethodGet, strings.TrimRight(base, "/")+"/usage", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, &exitError{code: 4, err: fmt.Errorf("tavily usage: %w", err)}
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, &exitError{code: 4, err: fmt.Errorf("tavily usage: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))}
	}

	return parseTavilyUsage(body)
}

func parseTavilyUsage(body []byte) (*tavilyUsageResponse, error) {
	var parsed tavilyUsageResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, &exitError{code: 4, err: fmt.Errorf("tavily usage: decode response: %w", err)}
	}
	return &parsed, nil
}

func quotaLine(label string, used, total int) string {
	if total <= 0 {
		return fmt.Sprintf("%-8s used %d (no limit)", label, used)
	}
	pct := float64(used) / float64(total)
	if pct > 1 {
		pct = 1
	}
	filled := int(math.Round(pct * usageBarWidth))
	bar := strings.Repeat("█", filled) + strings.Repeat("░", usageBarWidth-filled)
	return fmt.Sprintf("%-8s %s %3.0f%% (%d/%d)", label, bar, pct*100, used, total)
}
