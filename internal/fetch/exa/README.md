# exa（fetch 适配器）

Exa 的 fetch 适配器，两条通道：

- **keyed**：REST API `/contents`（需要 `x-api-key`）
- **keyless**：托管 MCP 服务器（匿名、限流；REST 无 keyless，仅 MCP 通道支持）

官方文档地址：

- Contents API（keyed）：https://docs.exa.ai/reference/get-contents
- Exa MCP（含 keyless 说明）：https://docs.exa.ai/reference/exa-mcp
- MCP 服务器仓库：https://github.com/exa-labs/exa-mcp-server

Markdown 版：

- Contents API：https://docs.exa.ai/reference/get-contents.md
- Exa MCP：https://docs.exa.ai/reference/exa-mcp.md

文档索引：

- https://docs.exa.ai/llms.txt
