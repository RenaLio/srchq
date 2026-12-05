package keenable

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/RenaLio/srchq/internal/usage"
)

type billingResponse struct {
	Account *struct {
		Balance struct {
			Available struct {
				Amount float64 `json:"amount"`
			} `json:"available"`
		} `json:"balance"`
	} `json:"account"`
}

func (p *Provider) UsageName() string { return "keenable" }

// UsageSnapshot reads GET /v1/billing: with a key, account.balance.available
// is what the organization can still spend (free allowance + prepaid, USD).
// There is no total/limit concept upstream, so only Remaining is set —
// the CLI renders "available X USD" instead of a percentage bar.
func (p *Provider) UsageSnapshot(ctx context.Context) (usage.Snapshot, error) {
	if p.APIKey == "" {
		return usage.Snapshot{
			Provider: p.Name(),
			PlanName: "keyless",
			Note:     "balance query needs a key (keyless access is free and rate-limited)",
		}, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(p.BaseURL, "/")+"/v1/billing", nil)
	if err != nil {
		return usage.Snapshot{}, err
	}
	p.authorize(req)

	resp, err := p.Client.Do(req)
	if err != nil {
		return usage.Snapshot{}, fmt.Errorf("keenable billing: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return usage.Snapshot{}, fmt.Errorf("keenable billing: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed billingResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return usage.Snapshot{}, fmt.Errorf("keenable billing: decode response: %w", err)
	}
	if parsed.Account == nil {
		return usage.Snapshot{
			Provider: p.Name(),
			PlanName: "keyless",
			Note:     "no account view without a key",
		}, nil
	}

	remaining := parsed.Account.Balance.Available.Amount
	return usage.Snapshot{
		Provider:  p.Name(),
		PlanName:  "keyed",
		Unit:      "USD",
		Remaining: &remaining,
	}, nil
}
