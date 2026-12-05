// Package mcp implements the minimal client surface needed to invoke a tool
// on a streamable-HTTP MCP server: a JSON-RPC tools/call POST whose reply is
// either plain JSON or an SSE stream of "data:" frames.
package mcp

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// MaxBodyBytes bounds the accepted response body.
const MaxBodyBytes = 1 << 20

type toolResponse struct {
	Result struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	} `json:"result"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// CallTool invokes tool with args on the MCP server at endpoint and returns
// the concatenated text content of the reply.
func CallTool(ctx context.Context, client *http.Client, endpoint, tool string, args map[string]any) (string, error) {
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      tool,
			"arguments": args,
		},
	})
	if err != nil {
		return "", err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json, text/event-stream")

	resp, err := client.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("mcp: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(detail)))
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxBodyBytes))
	if err != nil {
		return "", err
	}
	payload, err := ssePayload(raw)
	if err != nil {
		return "", fmt.Errorf("mcp: %w", err)
	}

	var parsed toolResponse
	if err := json.Unmarshal([]byte(payload), &parsed); err != nil {
		return "", fmt.Errorf("mcp: decode response: %w", err)
	}
	if parsed.Error != nil {
		return "", fmt.Errorf("mcp: %s", parsed.Error.Message)
	}
	if parsed.Result.IsError {
		text := toolText(parsed.Result.Content)
		return "", fmt.Errorf("mcp: %s", strings.TrimSpace(text))
	}
	return toolText(parsed.Result.Content), nil
}

func toolText(content []struct {
	Text string `json:"text"`
}) string {
	var b strings.Builder
	for _, c := range content {
		if c.Text != "" {
			b.WriteString(c.Text)
			b.WriteString("\n")
		}
	}
	return b.String()
}

// ssePayload returns the JSON payload of an MCP response. The body may be
// plain JSON or an SSE stream of "data:" frames; the last non-empty frame
// carries the full result.
func ssePayload(raw []byte) (string, error) {
	s := strings.TrimSpace(string(raw))
	if strings.HasPrefix(s, "{") {
		return s, nil
	}
	var payload string
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "data:") {
			if v := strings.TrimSpace(strings.TrimPrefix(line, "data:")); v != "" {
				payload = v
			}
		}
	}
	if payload == "" {
		return "", errors.New("no data payload")
	}
	return payload, nil
}
