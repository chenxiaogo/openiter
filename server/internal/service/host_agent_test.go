package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"openiter/internal/model"

	"github.com/gorilla/websocket"
)

// 模拟 host-agent：按平台下发的任务回传 exec_output / exec_result / file_result。
func mockAgent(t *testing.T, onTask func(hostAgentMsg)) *websocket.Conn {
	t.Helper()
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			var msg hostAgentMsg
			if conn.ReadJSON(&msg) != nil {
				return
			}
			if onTask != nil {
				onTask(msg)
			}
			switch msg.Type {
			case "exec":
				if strings.Contains(msg.Command, "uname -s") {
					_ = conn.WriteJSON(hostAgentReply{Type: "exec_output", TaskID: msg.TaskID, Stream: "stdout", Data: "Linux\nmy-dev-box\n192.168.1.42\n"})
				} else {
					_ = conn.WriteJSON(hostAgentReply{Type: "exec_output", TaskID: msg.TaskID, Stream: "stdout", Data: "hello-"})
					_ = conn.WriteJSON(hostAgentReply{Type: "exec_output", TaskID: msg.TaskID, Stream: "stdout", Data: "openiter"})
				}
				_ = conn.WriteJSON(hostAgentReply{Type: "exec_result", TaskID: msg.TaskID, ExitCode: 0, Duration: 12})
			case "file_read":
				_ = conn.WriteJSON(hostAgentReply{Type: "file_result", TaskID: msg.TaskID, Content: "{\"mcpServers\":{\"old\":{}}}"})
			case "file_list":
				_ = conn.WriteJSON(hostAgentReply{Type: "file_result", TaskID: msg.TaskID, Entries: []HostDirEntry{}})
			case "file_write":
				_ = conn.WriteJSON(hostAgentReply{Type: "file_result", TaskID: msg.TaskID})
			}
		}
	}))
	t.Cleanup(server.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestAgentHubExec(t *testing.T) {
	var got hostAgentMsg
	conn := mockAgent(t, func(msg hostAgentMsg) { got = msg })
	hub := &hostHub{conns: map[string]*hostConn{}, names: map[string]string{}, users: map[string]string{}, spaces: map[string]string{}, hostInfo: map[string]model.AgentDevice{}}
	hub.Register("dev-1", "研发机", "u", "s", conn)
	defer hub.Unregister("dev-1")

	output, code, duration, err := hub.AgentExec(model.User{Name: "u", Space: "s"}, "dev-1", "echo hello-openiter", "~/project", 5000)
	if err != nil || code != 0 {
		t.Fatalf("exec: code=%d err=%v", code, err)
	}
	if output != "hello-openiter" {
		t.Fatalf("output=%q", output)
	}
	if duration != 12 {
		t.Fatalf("duration=%d", duration)
	}
	if got.Type != "exec" || got.Command != "echo hello-openiter" || got.Path != "~/project" {
		t.Fatalf("task=%+v", got)
	}
}

func TestAgentHubInstallMergesJSON(t *testing.T) {
	var written string
	conn := mockAgent(t, func(msg hostAgentMsg) {
		if msg.Type == "file_write" {
			written = msg.Content
		}
	})
	hub := &hostHub{conns: map[string]*hostConn{}, names: map[string]string{}, users: map[string]string{}, spaces: map[string]string{}, hostInfo: map[string]model.AgentDevice{}}
	hub.Register("dev-2", "研发机", "u", "s", conn)
	defer hub.Unregister("dev-2")

	files, err := hub.AgentInstall(model.User{Name: "u", Space: "s"}, "dev-2", "codebuddy", "user", "", []model.ExportFile{
		{Path: ".mcp.json", Content: `{"mcpServers":{"new":{"type":"http"}}}`},
		{Path: "OPENITER-README.md", Content: "readme"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Status != "merged" {
		t.Fatalf("files=%+v", files)
	}
	if !strings.Contains(written, `"old"`) || !strings.Contains(written, `"new"`) {
		t.Fatalf("merged content=%s", written)
	}
}

func TestAgentHubDetectHostInfo(t *testing.T) {
	conn := mockAgent(t, nil)
	hub := &hostHub{conns: map[string]*hostConn{}, names: map[string]string{}, users: map[string]string{}, spaces: map[string]string{}, hostInfo: map[string]model.AgentDevice{}}
	hub.Register("dev-3", "研发机", "u", "s", conn)
	defer hub.Unregister("dev-3")

	// detectHostInfo 在注册后 800ms 执行，等待探测完成
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		items := hub.List("u", "s")
		if len(items) == 1 && items[0].Hostname != "" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("未探测到主机信息")
}
