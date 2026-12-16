package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// TestAssistantMCPProtocol 用 mock MCP 服务验证握手、SSE 响应与工具调用。
func TestAssistantMCPProtocol(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("期望 POST，实际 %s", r.Method)
		}
		if accept := r.Header.Get("Accept"); !strings.Contains(accept, "text/event-stream") {
			t.Errorf("Accept 缺少 SSE：%s", accept)
		}
		var req mcpRPCRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("解析请求失败：%v", err)
			return
		}
		if req.Method == "initialize" {
			w.Header().Set("Mcp-Session-Id", "session-1")
			w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05"}}`))
			return
		}
		if got := r.Header.Get("Mcp-Session-Id"); got != "session-1" {
			t.Errorf("未回传 Mcp-Session-Id：%q", got)
		}
		if req.Method == "tools/list" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Write([]byte("id: resume-token\ndata:\n\n" +
				"data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progressToken\":\"list\",\"progress\":1}}\n\n" +
				"data: {\"jsonrpc\":\"2.0\",\"id\":2,\"result\":{\"tools\":[]}}\n\n" +
				"event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\n" +
				"data: \"result\":{\"tools\":[{\"name\":\"query\",\"description\":\"查询数据\",\"inputSchema\":{\"type\":\"object\"}}]}}\n\n"))
			return
		}
		if req.Method == "tools/call" {
			params, _ := req.Params.(map[string]any)
			callArgs, _ := params["arguments"].(map[string]any)
			if params["name"] != "query" || callArgs["sql"] != "select 1" {
				t.Errorf("工具入参异常：%v", params)
			}
			w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"结果 OK"}],"isError":false}}`))
			return
		}
	}))
	defer server.Close()

	ctx := context.Background()
	client := &assistantMCPClient{client: server.Client(), sessions: map[string]string{}, toolsCache: map[string]mcpToolsCache{}}
	tools, err := client.ListTools(ctx, server.URL, nil)
	if err != nil {
		t.Fatalf("tools/list 失败：%v", err)
	}
	if len(tools) != 1 || tools[0].Name != "query" {
		t.Fatalf("工具清单异常：%v", tools)
	}
	result, err := client.CallTool(ctx, server.URL, nil, "query", map[string]any{"sql": "select 1"})
	if err != nil {
		t.Fatalf("tools/call 失败：%v", err)
	}
	if result != "结果 OK" {
		t.Fatalf("工具结果异常：%q", result)
	}
	if got := mcpToolName("db-server", "query"); got != "mcp_db_server_query" {
		t.Fatalf("工具名规范化异常：%s", got)
	}
}

func TestMCPResponseFrames(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want []string
	}{
		{name: "plain JSON", raw: " \n{\"a\":1}\n", want: []string{`{"a":1}`}},
		{name: "single data line", raw: "event: message\ndata: {\"a\":1}\n\n", want: []string{`{"a":1}`}},
		{
			name: "multiline data with CRLF and a following event",
			raw:  ": heartbeat\r\n\r\nevent: message\r\ndata: {\r\ndata:   \"a\":1\r\ndata: }\r\n\r\ndata: {\"a\":2}\r\n\r\n",
			want: []string{"{\n  \"a\":1\n}", `{"a":2}`},
		},
		{name: "empty event", raw: "id: resume-token\ndata:\n\n"},
		{name: "data at end of response", raw: `data:{"a":1}`, want: []string{`{"a":1}`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := slices.Collect(mcpResponseFrames(tc.raw)); !slices.Equal(got, tc.want) {
				t.Fatalf("mcpResponseFrames() = %q, want %q", got, tc.want)
			}
		})
	}
}
