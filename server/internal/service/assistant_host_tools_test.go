package service

import (
	"context"
	"strings"
	"sync"
	"testing"

	"openiter/internal/model"

	"github.com/gorilla/websocket"
)

// taskRecorder 线程安全地记录下发的任务：Register 会并发触发 detectHostInfo，
// 直接用裸切片会在 -race 下报数据竞争。
type taskRecorder struct {
	mu   sync.Mutex
	msgs []hostAgentMsg
}

func (r *taskRecorder) add(msg hostAgentMsg) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.msgs = append(r.msgs, msg)
}

func (r *taskRecorder) snapshot() []hostAgentMsg {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]hostAgentMsg, len(r.msgs))
	copy(out, r.msgs)
	return out
}

func newTestHub(t *testing.T, conn *websocket.Conn, deviceID string) *hostHub {
	t.Helper()
	hub := &hostHub{conns: map[string]*hostConn{}, names: map[string]string{}, users: map[string]string{}, spaces: map[string]string{}, hostInfo: map[string]model.AgentDevice{}}
	hub.Register(deviceID, "运维机", "u", "s", conn)
	t.Cleanup(func() { hub.Unregister(deviceID) })
	return hub
}

// 平台侧新增的三个主机文件工具必须真正下发 file_* 任务，
// 而不是把路径拼进 shell 命令。
func TestHostFileToolsDispatchFileTasks(t *testing.T) {
	recorder := &taskRecorder{}
	conn := mockAgent(t, recorder.add)
	hub := newTestHub(t, conn, "ops-1")

	entries, err := hub.AgentFileList(model.User{Name: "u", Space: "s"}, "ops-1", "~/logs")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("entries=%+v", entries)
	}
	content, err := hub.AgentReadFile(model.User{Name: "u", Space: "s"}, "ops-1", "~/app.conf", 0)
	if err != nil || !strings.Contains(content, "mcpServers") {
		t.Fatalf("read: %q, %v", content, err)
	}
	if err := hub.AgentWriteFile(model.User{Name: "u", Space: "s"}, "ops-1", "~/app.conf", "x=1", true); err != nil {
		t.Fatalf("write: %v", err)
	}

	var types []string
	for _, msg := range recorder.snapshot() {
		types = append(types, msg.Type)
		if msg.Type == "exec" && (strings.Contains(msg.Command, "app.conf") || strings.Contains(msg.Command, "logs")) {
			t.Fatalf("文件操作被拼成 shell 命令：%q", msg.Command)
		}
	}
	joined := strings.Join(types, ",")
	if !strings.Contains(joined, "file_list") || !strings.Contains(joined, "file_read") || !strings.Contains(joined, "file_write") {
		t.Fatalf("未走文件通道：%s", joined)
	}
}

// 主机文件工具的设备归属校验与 exec 一致：别的用户拿不到连接。
func TestHostFileToolsRejectForeignDevice(t *testing.T) {
	conn := mockAgent(t, nil)
	hub := newTestHub(t, conn, "ops-2")
	if _, err := hub.AgentFileList(model.User{Name: "other", Space: "s"}, "ops-2", ""); err == nil {
		t.Fatal("其他用户不应能列目录")
	}
}

// 写主机文件属于高风险，需要人工确认；读文件、列目录不需要。
func TestHostFileToolRisk(t *testing.T) {
	if risk, reason := AssessToolCall(AssistantHostWriteFileTool, map[string]any{"path": "/etc/app.conf"}); risk != "high" || reason == "" {
		t.Fatalf("write risk=%q reason=%q", risk, reason)
	}
	for _, name := range []string{AssistantHostListFilesTool, AssistantHostReadFileTool} {
		if risk, _ := AssessToolCall(name, map[string]any{"path": "/var/log/app.log"}); risk != "" {
			t.Fatalf("%s 应免审批，得到 %q", name, risk)
		}
	}
	if risk, _ := AssessToolCall(AssistantHostWriteFileTool, map[string]any{"content": "rm -rf /"}); risk != "critical" {
		t.Fatal("红线命令未拦截")
	}
}

// 缺 device_id 时给出可执行的提示，而不是让调用方猜。
func TestHostToolsRequireDevice(t *testing.T) {
	app := &Service{}
	if _, err := app.CallAssistantHostTool(context.Background(), model.User{Name: "u", Space: "s"}, AssistantHostReadFileTool, map[string]any{"path": "a.log"}); err == nil || !strings.Contains(err.Error(), "openiter_list_hosts") {
		t.Fatalf("err=%v", err)
	}
}
