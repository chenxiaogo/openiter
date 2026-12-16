package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 简版 MCP 客户端，移植自 k8s 平台运维助手（ops_assistant_mcp.go），适配 OpenIter 的
// MCPServer 配置口径：端点与请求头通过环境变量名引用，密钥不落状态文件。
// 协议只用到 initialize / tools/list / tools/call，兼容 streamable_http 与 SSE 帧响应。

type mcpToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}

type mcpRPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type mcpRPCResponse struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type mcpToolsCache struct {
	tools []mcpToolDef
	at    time.Time
}

type assistantMCPClient struct {
	client     *http.Client
	mu         sync.Mutex
	sessions   map[string]string
	toolsCache map[string]mcpToolsCache
}

var assistantMCP = &assistantMCPClient{
	client:     &http.Client{Timeout: 30 * time.Second},
	sessions:   map[string]string{},
	toolsCache: map[string]mcpToolsCache{},
}

// mcpEndpoint 解析 MCPServer 引用的环境变量，返回端点与请求头。
func mcpEndpoint(srv MCPServer) (string, map[string]string, error) {
	address := strings.TrimSpace(os.Getenv(strings.TrimSpace(srv.URLRef)))
	if address == "" {
		return "", nil, errors.New("MCP 端点环境变量未配置：" + srv.URLRef)
	}
	headers := map[string]string{}
	if ref := strings.TrimSpace(srv.HeadersRef); ref != "" {
		if raw := strings.TrimSpace(os.Getenv(ref)); raw != "" {
			if err := json.Unmarshal([]byte(raw), &headers); err != nil {
				return "", nil, fmt.Errorf("MCP 请求头环境变量 %s 不是合法 JSON：%v", ref, err)
			}
		}
	}
	return address, headers, nil
}

func mcpTruncate(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}

// mcpResponseFrames 按 SSE 事件边界拼接 data 行，也接受普通 JSON 响应。
func mcpResponseFrames(s string) iter.Seq[string] {
	s = strings.TrimPrefix(s, "\uFEFF")
	return func(yield func(string) bool) {
		if body := strings.TrimSpace(s); strings.HasPrefix(body, "{") {
			yield(body)
			return
		}

		var data []string
		for line := range strings.SplitSeq(s, "\n") {
			line = strings.TrimSuffix(line, "\r")
			if line == "" {
				if frame := strings.TrimSpace(strings.Join(data, "\n")); frame != "" && !yield(frame) {
					return
				}
				data = data[:0]
				continue
			}
			field, value, _ := strings.Cut(line, ":")
			if field == "data" {
				data = append(data, strings.TrimPrefix(value, " "))
			}
		}
		if frame := strings.TrimSpace(strings.Join(data, "\n")); frame != "" {
			yield(frame)
		}
	}
}

func (c *assistantMCPClient) call(ctx context.Context, endpoint string, headers map[string]string, method string, params any, attachSession bool) (json.RawMessage, error) {
	if strings.TrimSpace(endpoint) == "" {
		return nil, errors.New("MCP 服务器地址为空")
	}
	rpcRequest := mcpRPCRequest{JSONRPC: "2.0", ID: 1, Method: method, Params: params}
	body, err := json.Marshal(rpcRequest)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if attachSession {
		c.mu.Lock()
		sid := c.sessions[endpoint]
		c.mu.Unlock()
		if sid != "" {
			req.Header.Set("Mcp-Session-Id", sid)
		}
	}
	for key, value := range headers {
		if key != "" && value != "" {
			req.Header.Set(key, value)
		}
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 MCP 服务器失败：%w", err)
	}
	defer resp.Body.Close()
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		c.mu.Lock()
		c.sessions[endpoint] = sid
		c.mu.Unlock()
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("读取 MCP 响应失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("MCP 服务器返回 %d：%s", resp.StatusCode, mcpTruncate(string(raw), 300))
	}
	requestID := strconv.Itoa(rpcRequest.ID)
	for frame := range mcpResponseFrames(string(raw)) {
		var rpc mcpRPCResponse
		if err := json.Unmarshal([]byte(frame), &rpc); err != nil {
			return nil, fmt.Errorf("解析 MCP 响应失败：%w", err)
		}
		if string(rpc.ID) != requestID {
			continue
		}
		if rpc.Error != nil {
			return nil, fmt.Errorf("MCP 错误 %d：%s", rpc.Error.Code, rpc.Error.Message)
		}
		if rpc.Result != nil {
			return rpc.Result, nil
		}
	}
	return nil, fmt.Errorf("MCP 未返回请求 %s 的响应", requestID)
}

func (c *assistantMCPClient) ensureSession(ctx context.Context, endpoint string, headers map[string]string) {
	c.mu.Lock()
	ready := c.sessions[endpoint] != ""
	c.mu.Unlock()
	if ready {
		return
	}
	// attachSession=false 避免 initialize 自身再次触发握手造成递归。
	_, _ = c.call(ctx, endpoint, headers, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "openiter-assistant", "version": "1.0"},
	}, false)
}

func (c *assistantMCPClient) ListTools(ctx context.Context, endpoint string, headers map[string]string) ([]mcpToolDef, error) {
	c.mu.Lock()
	cached, ok := c.toolsCache[endpoint]
	c.mu.Unlock()
	if ok && time.Since(cached.at) < 5*time.Minute {
		return cached.tools, nil
	}
	c.ensureSession(ctx, endpoint, headers)
	result, err := c.call(ctx, endpoint, headers, "tools/list", map[string]any{}, true)
	if err != nil {
		return nil, err
	}
	var out struct {
		Tools []mcpToolDef `json:"tools"`
	}
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("解析 tools/list 结果失败：%w", err)
	}
	c.mu.Lock()
	c.toolsCache[endpoint] = mcpToolsCache{tools: out.Tools, at: time.Now()}
	c.mu.Unlock()
	return out.Tools, nil
}

func (c *assistantMCPClient) CallTool(ctx context.Context, endpoint string, headers map[string]string, name string, args map[string]any) (string, error) {
	result, err := c.call(ctx, endpoint, headers, "tools/call", map[string]any{"name": name, "arguments": args}, true)
	if err != nil {
		return "", err
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(result, &out); err != nil {
		return "", fmt.Errorf("解析 tools/call 结果失败：%w", err)
	}
	var buf bytes.Buffer
	for _, item := range out.Content {
		if item.Text == "" {
			continue
		}
		if buf.Len() > 0 {
			buf.WriteString("\n")
		}
		buf.WriteString(item.Text)
	}
	if out.IsError {
		return "", fmt.Errorf("工具执行失败：%s", buf.String())
	}
	return buf.String(), nil
}

// mcpNameClean 把名字压成 [a-z0-9_]，保证注册名合法且稳定。
func mcpNameClean(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	var b strings.Builder
	for _, r := range v {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

func mcpToolName(server, tool string) string {
	return "mcp_" + mcpNameClean(server) + "_" + mcpNameClean(tool)
}

func mcpServerPrefix(server string) string {
	return "mcp_" + mcpNameClean(server) + "_"
}

// AssistantMCPTools 把所有启用 MCP 服务器的工具注册进助手工具清单。
// 连接失败的服务器只跳过，不影响内置工具与对话主流程。
func (a *Service) AssistantMCPTools(ctx context.Context, data Data) []MCPTool {
	out := make([]MCPTool, 0, 8)
	names := make([]string, 0, len(data.MCPServers))
	for name := range data.MCPServers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		srv := data.MCPServers[name]
		if !srv.Enabled {
			continue
		}
		endpoint, headers, err := mcpEndpoint(srv)
		if err != nil {
			continue
		}
		tools, err := assistantMCP.ListTools(ctx, endpoint, headers)
		if err != nil {
			continue
		}
		for _, tool := range tools {
			if strings.TrimSpace(tool.Name) == "" {
				continue
			}
			if len(srv.Tools) > 0 && !containsString(srv.Tools, tool.Name) {
				continue
			}
			desc := strings.TrimSpace(tool.Description)
			if desc == "" {
				desc = tool.Name
			}
			schema := tool.InputSchema
			if len(schema) == 0 {
				schema = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			out = append(out, MCPTool{
				Name:        mcpToolName(srv.Name, tool.Name),
				Description: "[MCP·" + srv.Name + "] " + desc,
				InputSchema: schema,
				Server:      name,
			})
		}
	}
	return out
}

// CallAssistantMCPTool 按注册名反查 MCP 服务器与远端工具并调用。
func (a *Service) CallAssistantMCPTool(ctx context.Context, data Data, name string, args map[string]any) (string, error) {
	names := make([]string, 0, len(data.MCPServers))
	for key := range data.MCPServers {
		names = append(names, key)
	}
	sort.Strings(names)
	for _, key := range names {
		srv := data.MCPServers[key]
		if !srv.Enabled {
			continue
		}
		endpoint, headers, err := mcpEndpoint(srv)
		if err != nil {
			continue
		}
		tools, err := assistantMCP.ListTools(ctx, endpoint, headers)
		if err != nil {
			continue
		}
		for _, tool := range tools {
			if mcpToolName(srv.Name, tool.Name) != name {
				continue
			}
			// 模型按 {"arguments":{...}} 传参时先解包，避免远端收到双层结构。
			callArgs := args
			if wrapped, ok := args["arguments"]; ok {
				if obj, ok := wrapped.(map[string]any); ok {
					callArgs = obj
				}
			}
			return assistantMCP.CallTool(ctx, endpoint, headers, tool.Name, callArgs)
		}
	}
	return "", fmt.Errorf("找不到 MCP 工具：%s", name)
}

// TestAssistantMCPServer 保存前验证端点与请求头是否可用。
func (a *Service) TestAssistantMCPServer(ctx context.Context, srv MCPServer) ([]mcpToolDef, error) {
	endpoint, headers, err := mcpEndpoint(srv)
	if err != nil {
		return nil, err
	}
	return assistantMCP.ListTools(ctx, endpoint, headers)
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if strings.TrimSpace(item) == value {
			return true
		}
	}
	return false
}
