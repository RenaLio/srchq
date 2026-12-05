package deepseek

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/RenaLio/srchq/internal/usage"
)

type balanceResponse struct {
	IsAvailable  *bool `json:"is_available"`
	BalanceInfos []struct {
		Currency        string `json:"currency"`
		TotalBalance    string `json:"total_balance"`
		GrantedBalance  string `json:"granted_balance"`
		ToppedUpBalance string `json:"topped_up_balance"`
	} `json:"balance_infos"`
}

func (p *Provider) UsageName() string { return "deepseek" }

// UsageSnapshot reads GET /user/balance: prepaid balance only — no usage
// counters or limits upstream, so only Remaining is set. Amounts arrive as
// decimal strings and are parsed to float64 for display.
func (p *Provider) UsageSnapshot(ctx context.Context) (usage.Snapshot, error) {
	if p.APIKey == "" {
		return usage.Snapshot{
			Provider: p.Name(),
			PlanName: "keyless",
			Note:     "balance query needs a key (deepseek is keyed-only)",
		}, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(p.BaseURL, "/")+"/user/balance", nil)
	if err != nil {
		return usage.Snapshot{}, err
	}
	req.Header.Set("Authorization", "Bearer "+p.APIKey)

	resp, err := p.Client.Do(req)
	if err != nil {
		return usage.Snapshot{}, fmt.Errorf("deepseek balance: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return usage.Snapshot{}, fmt.Errorf("deepseek balance: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed balanceResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return usage.Snapshot{}, fmt.Errorf("deepseek balance: decode response: %w", err)
	}

	snap := usage.Snapshot{
		Provider: p.Name(),
		PlanName: "prepaid",
	}
	if len(parsed.BalanceInfos) == 0 {
		snap.Note = "no balance info returned"
		return snap, nil
	}

	info := parsed.BalanceInfos[0]
	snap.Unit = strings.ToUpper(strings.TrimSpace(info.Currency))
	remaining, err := strconv.ParseFloat(strings.TrimSpace(info.TotalBalance), 64)
	if err != nil {
		return usage.Snapshot{}, fmt.Errorf("deepseek balance: parse total_balance %q: %w", info.TotalBalance, err)
	}
	snap.Remaining = &remaining
	for _, seg := range []struct {
		name  string
		value string
	}{
		{"granted", info.GrantedBalance},
		{"topped_up", info.ToppedUpBalance},
	} {
		v, err := strconv.ParseFloat(strings.TrimSpace(seg.value), 64)
		if err != nil {
			continue
		}
		balance := v
		snap.Segments = append(snap.Segments, usage.Segment{Name: seg.name, Balance: &balance})
	}
	if parsed.IsAvailable != nil && !*parsed.IsAvailable {
		snap.Note = "balance not available for API calls"
	}
	return snap, nil
}
