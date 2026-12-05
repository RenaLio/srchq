package main

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/RenaLio/srchq/internal/config"
	"github.com/RenaLio/srchq/internal/search"
)

// mcpTavilyMock 一个 mock 同时服务 /search 与 /extract——MCP 里的 search
// 与 fetch 两个工具共用同一份 tavily base_url。
func mcpTavilyMock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/search":
			io.WriteString(w, `{"results":[{"title":"Hono","url":"https://hono.dev","content":"routing","score":0.7,"published_date":"2026-11-30"}]}`)
		case "/extract":
			io.WriteString(w, `{"results":[{"url":"https://a.example","raw_content":"hello world"}]}`)
		default:
			io.WriteString(w, `{"results":[]}`)
		}
	}))
	t.Cleanup(srv.Close)
	writeConfig(t, `
[providers.tavily]
base_url = "`+srv.URL+`"
`+keylessOffline+exaOffline)
	t.Setenv("TAVILY_API_KEY", "test-key")
	t.Setenv("EXA_API_KEY", "")
}

func connectMCP(t *testing.T, cfg *config.Config) *mcp.ClientSession {
	t.Helper()
	server := buildMCPServer(cfg)

	ctx := context.Background()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, serverTransport, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func firstText(r *mcp.CallToolResult) string {
	for _, c := range r.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			return tc.Text
		}
	}
	return ""
}

func TestMCPToolsList(t *testing.T) {
	mcpTavilyMock(t)
	path, _ := config.ResolvePath("")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	cs := connectMCP(t, cfg)
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	names := map[string]bool{}
	for _, tool := range list.Tools {
		names[tool.Name] = true
	}
	if !names["srchq_web_search"] || !names["srchq_web_fetch"] {
		t.Fatalf("tools = %v, want srchq_web_search + srchq_web_fetch", names)
	}
}

func TestMCPSearchTool(t *testing.T) {
	mcpTavilyMock(t)
	path, _ := config.ResolvePath("")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	cs := connectMCP(t, cfg)
	call, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "srchq_web_search",
		Arguments: map[string]any{"query": "hono", "count": 2},
	})
	if err != nil {
		t.Fatalf("search call: %v", err)
	}
	if call.IsError {
		t.Fatalf("search tool error: %+v", call.Content)
	}
	var resp search.Response
	if err := jsonUnmarshalToolText(call, &resp); err != nil {
		t.Fatalf("payload: %v", err)
	}
	okProvider := false
	for _, pr := range resp.Providers {
		if pr.OK && len(pr.Results) > 0 && pr.Results[0].Title == "Hono" {
			okProvider = true
		}
	}
	if !okProvider {
		t.Fatalf("no provider with Hono result: %+v", resp.Providers)
	}
}

func TestMCPFetchTool(t *testing.T) {
	mcpTavilyMock(t)
	path, _ := config.ResolvePath("")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	cs := connectMCP(t, cfg)
	call, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "srchq_web_fetch",
		Arguments: map[string]any{"urls": []string{"https://a.example"}, "max_chars": 5},
	})
	if err != nil {
		t.Fatalf("fetch call: %v", err)
	}
	if call.IsError {
		t.Fatalf("fetch tool error: %+v", call.Content)
	}
	text := firstText(call)
	if !strings.Contains(text, `"ok":true`) || !strings.Contains(text, "hello") {
		t.Errorf("payload = %s", text)
	}
}

func TestMCPRejectsBadInput(t *testing.T) {
	mcpTavilyMock(t)
	path, _ := config.ResolvePath("")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	cs := connectMCP(t, cfg)
	ctx := context.Background()

	// 缺 query：schema 校验在 handler 之前拒绝。
	call, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "srchq_web_search"})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if !call.IsError {
		t.Fatalf("missing query: result = %+v, want IsError", call)
	}

	// 超过 10 个 URL：handler 层拒绝。
	urls := make([]string, 11)
	for i := range urls {
		urls[i] = "https://x.example"
	}
	fcall, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "srchq_web_fetch",
		Arguments: map[string]any{"urls": urls},
	})
	if err != nil {
		t.Fatalf("fetch call: %v", err)
	}
	if !fcall.IsError || !strings.Contains(firstText(fcall), "too many urls") {
		t.Fatalf("fetch result = %+v, want too many urls error", fcall)
	}
}

// jsonUnmarshalToolText 取工具结果里的第一段文本并反序列化。
func jsonUnmarshalToolText(r *mcp.CallToolResult, v any) error {
	return json.Unmarshal([]byte(firstText(r)), v)
}
