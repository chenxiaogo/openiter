package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

func (a *Handler) mcpServerInfo(w http.ResponseWriter, r *http.Request) {
	send(w, 200, map[string]any{"name": "openiter-mcp", "version": "1.0.0", "tools": len(a.MCPTools())})
}

func (a *Handler) mcpHandle(w http.ResponseWriter, r *http.Request) {
	var req MCPRequest
	if !read(w, r, &req) {
		return
	}
	if req.JSONRPC != "2.0" {
		send(w, 200, MCPResponse{JSONRPC: "2.0", ID: req.ID, Error: map[string]any{"code": -32600, "message": "invalid request"}})
		return
	}
	key := r.Header.Get("X-Api-Key")
	if key == "" {
		key = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	expected := os.Getenv("OPENITER_MCP_KEY")
	readOnly := expected == ""
	if expected != "" && key != expected {
		send(w, 401, MCPResponse{JSONRPC: "2.0", ID: req.ID, Error: map[string]any{"code": -32001, "message": "unauthorized"}})
		return
	}
	result, err := a.MCPDispatch(req, readOnly, actor(r))
	response := MCPResponse{JSONRPC: "2.0", ID: req.ID}
	if err != nil {
		response.Error = map[string]any{"code": -32603, "message": err.Error()}
	} else {
		response.Result = result
	}
	send(w, 200, response)
}

func (a *Handler) mcpTest(w http.ResponseWriter, r *http.Request) {
	var config Config
	if !read(w, r, &config) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := a.CallURL(ctx, os.Getenv(config.Endpoint), os.Getenv(config.AuthRef), MCPRequest{JSONRPC: "2.0", ID: 1, Method: "initialize", Params: map[string]any{"protocolVersion": "2024-11-05"}}, nil); err != nil {
		fail(w, 502, err.Error())
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

func (a *Handler) mcpSSE(w http.ResponseWriter, r *http.Request) {
	if a.CallbackBase() == "" {
		fail(w, 503, "未配置 OPENITER_PUBLIC_URL")
		return
	}
	sessionID := id()
	channel := make(chan []byte, 32)
	mcpSessions.Lock()
	mcpSessions.Clients[sessionID] = channel
	mcpSessions.Unlock()
	defer func() {
		mcpSessions.Lock()
		delete(mcpSessions.Clients, sessionID)
		mcpSessions.Unlock()
		close(channel)
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	fmt.Fprintf(w, "event: Endpoint\ndata: ./messages?sessionId=%s\n\n", sessionID)
	_ = http.NewResponseController(w).Flush()
	for {
		select {
		case payload := <-channel:
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", payload)
			_ = http.NewResponseController(w).Flush()
		case <-time.After(20 * time.Second):
			fmt.Fprint(w, ": keepalive\n\n")
			_ = http.NewResponseController(w).Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (a *Handler) mcpMessages(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("sessionId")
	mcpSessions.Lock()
	channel := mcpSessions.Clients[sessionID]
	mcpSessions.Unlock()
	if channel == nil {
		fail(w, 404, "MCP 会话不存在")
		return
	}
	var req MCPRequest
	if !read(w, r, &req) {
		return
	}
	expected := os.Getenv("OPENITER_MCP_KEY")
	if expected != "" && r.Header.Get("X-Api-Key") != expected {
		fail(w, 401, "MCP 鉴权失败")
		return
	}
	// 登录会话用户（助手对话链路）不受端点级只读限制；匿名调用才降级只读。
	readOnly := expected == "" && actor(r).Name == ""
	if readOnly {
		for _, tool := range a.MCPTools() {
			if tool.Name == "openiter_create_work_item" {
				readOnly = true
			}
		}
	}
	result, err := a.MCPDispatch(req, readOnly, actor(r))
	response := MCPResponse{JSONRPC: "2.0", ID: req.ID}
	if err != nil {
		response.Error = map[string]any{"code": -32603, "message": err.Error()}
	} else {
		response.Result = result
	}
	payload, _ := json.Marshal(response)
	channel <- payload
	send(w, 200, map[string]bool{"ok": true})
}

func (a *Handler) mcpStream(w http.ResponseWriter, r *http.Request) {
	var req MCPRequest
	if !read(w, r, &req) {
		return
	}
	expected := os.Getenv("OPENITER_MCP_KEY")
	key := r.Header.Get("X-Api-Key")
	if key == "" {
		key = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	if expected != "" && key != expected {
		fail(w, 401, "MCP 鉴权失败")
		return
	}
	result, err := a.MCPDispatch(req, expected == "", actor(r))
	response := MCPResponse{JSONRPC: "2.0", ID: req.ID}
	if err != nil {
		response.Error = map[string]any{"code": -32603, "message": err.Error()}
	} else {
		response.Result = result
	}
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "event: message\ndata: ")
	payload, _ := json.Marshal(response)
	_, _ = w.Write(payload)
	fmt.Fprint(w, "\n\n")
	_ = http.NewResponseController(w).Flush()
}

func (a *Handler) saveMCPServer(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "integration:edit") {
		return
	}
	var server MCPServer
	if !read(w, r, &server) {
		return
	}
	if !ValidID.MatchString(server.ID) || server.ID != r.PathValue("id") || !ValidID.MatchString(server.URLRef) {
		fail(w, 400, "MCP 服务配置无效")
		return
	}
	_ = a.Update(func(d *Data) error { d.MCPServers[server.ID] = server; return nil })
	a.Audit(actor(r).Name, "mcp.save", server.ID, "", "", r.Context())
	send(w, 200, server)
}
