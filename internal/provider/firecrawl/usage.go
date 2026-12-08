package firecrawl

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/RenaLio/srchq/internal/usage"
)

func (p *Provider) UsageName() string { return p.Name() }

func (p *Provider) UsageSnapshot(ctx context.Context) (usage.Snapshot, error) {
	if p.APIKey == "" {
		return usage.Snapshot{Provider: p.Name(), PlanName: "keyless", Note: "free IP-limited access; credit usage requires an API key"}, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(p.BaseURL, "/")+"/v2/team/credit-usage", nil)
	if err != nil {
		return usage.Snapshot{}, err
	}
	req.Header.Set("Authorization", "Bearer "+p.APIKey)
	resp, err := p.Client.Do(req)
	if err != nil {
		return usage.Snapshot{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return usage.Snapshot{}, fmt.Errorf("firecrawl usage: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}
	var parsed struct {
		Success bool   `json:"success"`
		Error   string `json:"error"`
		Data    *struct {
			Remaining *float64 `json:"remainingCredits"`
		} `json:"data"`
	}
	if err := json.UnmarshalRead(io.LimitReader(resp.Body, 1<<20), &parsed); err != nil {
		return usage.Snapshot{}, fmt.Errorf("firecrawl usage: decode response: %w", err)
	}
	if !parsed.Success || parsed.Data == nil || parsed.Data.Remaining == nil {
		return usage.Snapshot{}, fmt.Errorf("firecrawl usage: missing credit balance or unsuccessful response: %s", parsed.Error)
	}
	return usage.Snapshot{Provider: p.Name(), PlanName: "keyed", Unit: "credits", Remaining: parsed.Data.Remaining}, nil
}
