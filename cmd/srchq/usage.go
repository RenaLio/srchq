package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/spf13/cobra"

	"github.com/RenaLio/srchq/internal/config"
	"github.com/RenaLio/srchq/internal/usage"
)

const usageBarWidth = 20

// usageEntry 是渲染层的统一行：快照 / 错误 / 不支持原因 三选一。
type usageEntry struct {
	Provider string          `json:"provider"`
	Snapshot *usage.Snapshot `json:"snapshot,omitempty"`
	Error    string          `json:"error,omitempty"`
	Note     string          `json:"note,omitempty"`
}

type usageReport struct {
	Providers []usageEntry `json:"providers"`
}

func newUsageCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "usage",
		Short: "Show provider credit/balance usage",
		Long: `Show credit/balance usage per provider as progress bars or balances.
Providers without a usage API are listed as unsupported with the reason.
Exit 4 only when every provider that supports balance queries fails.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			return runUsage(cmd, cfg)
		},
	}
	cmd.Flags().Bool("json", false, "stable JSON output")
	return cmd
}

// usageProviders 依次构造支持额度查询的 provider（方案 X：同一厂商
// struct 的额外面）。不支持的厂商在 unsupportedUsageList 中标注原因。
func usageProviders(cfg *config.Config) []usage.Provider {
	return []usage.Provider{
		newTavily(cfg),
		newKeenable(cfg),
		newDeepSeek(cfg),
		newFirecrawl(cfg),
	}
}

type unsupportedUsage struct {
	Provider string
	Note     string
}

func unsupportedUsageList() []unsupportedUsage {
	return []unsupportedUsage{
		{Provider: "exa", Note: "standard keys cannot query balance"},
		{Provider: "brave", Note: "balance query not implemented; check the Brave API dashboard"},
		{Provider: "anysearch", Note: "no public usage/balance API documented; check the AnySearch console"},
		{Provider: "parallel", Note: "balance/usage needs separate Account OAuth token; not the search API key"},
		{Provider: "searxng", Note: "self-hosted service; no standard balance API"},
	}
}

func runUsage(cmd *cobra.Command, cfg *config.Config) error {
	entries := make([]usageEntry, 0, 6)
	capableFailures, capableTotal := 0, 0

	for _, p := range usageProviders(cfg) {
		snap, err := p.UsageSnapshot(cmd.Context())
		if err != nil {
			entries = append(entries, usageEntry{Provider: p.UsageName(), Error: err.Error()})
			capableFailures++
		} else {
			entries = append(entries, usageEntry{Provider: p.UsageName(), Snapshot: &snap})
		}
		capableTotal++
	}
	for _, u := range unsupportedUsageList() {
		entries = append(entries, usageEntry{Provider: u.Provider, Note: u.Note})
	}

	if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
		return json.MarshalWrite(cmd.OutOrStdout(), usageReport{Providers: entries}, jsontext.WithIndent("  "))
	}

	for _, e := range entries {
		writeUsageEntry(cmd.OutOrStdout(), e)
	}

	if capableTotal > 0 && capableFailures == capableTotal {
		return &exitError{code: 4, err: fmt.Errorf("all usage queries failed")}
	}
	return nil
}

func writeUsageEntry(w io.Writer, e usageEntry) {
	if e.Error != "" {
		fmt.Fprintf(w, "%-8s error — %s\n", e.Provider, e.Error)
		return
	}
	s := e.Snapshot
	if s == nil {
		fmt.Fprintf(w, "%-8s unsupported — %s\n", e.Provider, e.Note)
		return
	}
	if s.Note != "" {
		plan := s.PlanName
		if plan == "" {
			plan = "?"
		}
		fmt.Fprintf(w, "%-8s %s — %s\n", s.Provider, plan, s.Note)
		return
	}
	plan := s.PlanName
	if plan == "" {
		plan = "?"
	}
	fmt.Fprintf(w, "%-8s (%s)\n", s.Provider, plan)
	if s.Used != nil && s.Total != nil && *s.Total > 0 {
		fmt.Fprintln(w, "  "+quotaLine("used", *s.Used, *s.Total, s.Unit))
	} else if s.Remaining != nil {
		fmt.Fprintf(w, "  available %.2f %s\n", *s.Remaining, s.Unit)
	} else if s.Used != nil {
		fmt.Fprintf(w, "  used %.0f %s\n", *s.Used, s.Unit)
	}
	for _, seg := range s.Segments {
		if seg.Balance != nil {
			fmt.Fprintf(w, "  %-8s balance %.2f\n", seg.Name, *seg.Balance)
			continue
		}
		if seg.Used == nil {
			continue
		}
		if seg.Total != nil && *seg.Total > 0 {
			fmt.Fprintln(w, "  "+quotaLine(seg.Name, *seg.Used, *seg.Total, ""))
		} else {
			fmt.Fprintf(w, "  %-8s used %.0f (no limit)\n", seg.Name, *seg.Used)
		}
	}
}

func quotaLine(label string, used, total float64, unit string) string {
	if total <= 0 {
		return fmt.Sprintf("%-8s used %.0f (no limit)", label, used)
	}
	pct := used / total
	if pct > 1 {
		pct = 1
	}
	filled := int(math.Round(pct * usageBarWidth))
	bar := strings.Repeat("█", filled) + strings.Repeat("░", usageBarWidth-filled)
	line := fmt.Sprintf("%-8s %s %3.0f%% (%s/%s", label, bar, pct*100, fmtNum(used), fmtNum(total))
	if unit != "" {
		line += " " + unit
	}
	return line + ")"
}

// fmtNum 整数不带小数点，非整数保留两位。
func fmtNum(f float64) string {
	if f == float64(int64(f)) {
		return fmt.Sprintf("%d", int64(f))
	}
	return fmt.Sprintf("%.2f", f)
}
