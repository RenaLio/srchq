package tavily

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/RenaLio/srchq/internal/usage"
)

type usageAPIResponse struct {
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

func (p *Provider) UsageName() string { return "tavily" }

// UsageSnapshot maps the /usage endpoint (requests as the unit) into the
// unified snapshot. Keyless accounts have nothing to query and get a
// note-style snapshot instead.
func (p *Provider) UsageSnapshot(ctx context.Context) (usage.Snapshot, error) {
	if p.APIKey == "" {
		return usage.Snapshot{
			Provider: p.Name(),
			PlanName: "keyless",
			Note:     "free rate-limited access, no balance to query",
		}, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(p.BaseURL, "/")+"/usage", nil)
	if err != nil {
		return usage.Snapshot{}, err
	}
	req.Header.Set("Authorization", authScheme+" "+p.APIKey)

	resp, err := p.Client.Do(req)
	if err != nil {
		return usage.Snapshot{}, fmt.Errorf("tavily usage: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return usage.Snapshot{}, fmt.Errorf("tavily usage: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed usageAPIResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return usage.Snapshot{}, fmt.Errorf("tavily usage: decode response: %w", err)
	}

	snap := usage.Snapshot{
		Provider: p.Name(),
		Unit:     "requests",
		PlanName: firstNonEmptyStr(parsed.Account.CurrentPlan, "keyed"),
	}
	if parsed.Key.Limit != nil {
		used, total := float64(parsed.Key.Usage), float64(*parsed.Key.Limit)
		snap.Used, snap.Total = &used, &total
		snap.Segments = append(snap.Segments, usage.Segment{Name: "key", Used: &used, Total: &total})
	}
	if parsed.Account.PlanLimit > 0 {
		used, total := float64(parsed.Account.PlanUsage), float64(parsed.Account.PlanLimit)
		snap.Segments = append(snap.Segments, usage.Segment{Name: "plan", Used: &used, Total: &total})
	}
	if parsed.Account.PaygoLimit > 0 {
		used, total := float64(parsed.Account.PaygoUsage), float64(parsed.Account.PaygoLimit)
		snap.Segments = append(snap.Segments, usage.Segment{Name: "paygo", Used: &used, Total: &total})
	}
	return snap, nil
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
