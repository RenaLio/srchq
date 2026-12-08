package parallel

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const DefaultBaseURL = "https://api.parallel.ai"

type Provider struct {
	APIKey     string
	BaseURL    string
	Client     *http.Client
	PDFSupport bool
}

func New(apiKey string) *Provider {
	return &Provider{APIKey: strings.TrimSpace(apiKey), BaseURL: DefaultBaseURL, Client: &http.Client{Timeout: 65 * time.Second}, PDFSupport: true}
}
func (p *Provider) Name() string     { return "parallel" }
func (p *Provider) Configured() bool { return p.APIKey != "" }

func (p *Provider) post(ctx context.Context, path string, payload, output any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("x-api-key", p.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("parallel: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}
	if err := json.UnmarshalRead(io.LimitReader(resp.Body, 32<<20), output); err != nil {
		return fmt.Errorf("parallel: decode response: %w", err)
	}
	return nil
}
