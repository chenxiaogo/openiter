package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"openiter/internal/model"

	"github.com/gorilla/websocket"
)

// hostAgentMsg 平台经反向隧道下发给 host-agent 的任务，与 aiagent host-agent 协议一致。
type hostAgentMsg struct {
	Type     string `json:"type"`
	TaskID   string `json:"taskId,omitempty"`
	Command  string `json:"command,omitempty"`
	Path     string `json:"path,omitempty"`
	Root     string `json:"root,omitempty"`
	Content  string `json:"content,omitempty"`
	MaxBytes int    `json:"maxBytes,omitempty"`
	Backup   int    `json:"backup,omitempty"`
	Timeout  int    `json:"timeout,omitempty"` // 毫秒
	Encoding string `json:"encoding,omitempty"`
}

type hostAgentReply struct {
	Type     string         `json:"type"`
	TaskID   string         `json:"taskId,omitempty"`
	Stream   string         `json:"stream,omitempty"`
	Data     string         `json:"data,omitempty"`
	Status   string         `json:"status,omitempty"`
	Content  string         `json:"content,omitempty"`
	Entries  []HostDirEntry `json:"entries,omitempty"`
	Error    string         `json:"error,omitempty"`
	ExitCode int            `json:"exitCode,omitempty"`
	Duration int64          `json:"durationMs,omitempty"`
}

// HostDirEntry 与 host-agent 的 DirEntry 对齐，供运维主机目录浏览回显。
type HostDirEntry struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Size       int64  `json:"size"`
	Permission string `json:"permission"`
	Modified   string `json:"modified"`
}

type hostTask struct {
	ch  chan hostAgentReply
	out strings.Builder
	mu  sync.Mutex
}

type hostConn struct {
	ws        *websocket.Conn
	mu        sync.Mutex
	installMu sync.Mutex
	tasks     map[string]*hostTask
	seq       uint64
	lastSeen  time.Time
	closed    chan struct{}
	closeOnce sync.Once
}

type hostHub struct {
	mu       sync.RWMutex
	conns    map[string]*hostConn
	names    map[string]string
	users    map[string]string
	spaces   map[string]string
	hostInfo map[string]model.AgentDevice
}

// AgentHub 维护所有反向连接的 host-agent。
var AgentHub = &hostHub{
	conns:    map[string]*hostConn{},
	names:    map[string]string{},
	users:    map[string]string{},
	spaces:   map[string]string{},
	hostInfo: map[string]model.AgentDevice{},
}

const hostAgentTimeout = 60 * time.Second

var ErrAgentOffline = errors.New("host-agent 不在线")

func (h *hostHub) Register(deviceID, name, user, space string, ws *websocket.Conn) {
	conn := &hostConn{ws: ws, tasks: map[string]*hostTask{}, lastSeen: time.Now(), closed: make(chan struct{})}
	h.mu.Lock()
	previous := h.conns[deviceID]
	h.conns[deviceID] = conn
	h.names[deviceID] = name
	h.users[deviceID] = user
	h.spaces[deviceID] = space
	delete(h.hostInfo, deviceID)
	h.mu.Unlock()
	h.unregister(deviceID, previous)
	go h.readLoop(deviceID, conn)
	go h.detectHostInfo(deviceID, conn)
}

// detectHostInfo 在代理上线后探测系统、主机名与内网 IP，帮助区分 Linux / macOS 研发机。
func (h *hostHub) detectHostInfo(deviceID string, conn *hostConn) {
	time.Sleep(800 * time.Millisecond)
	const script = "uname -s 2>/dev/null || echo unknown; hostname 2>/dev/null || echo -; (hostname -I 2>/dev/null || ip -4 addr 2>/dev/null | grep -o 'inet [0-9.]*' | head -1 | cut -d' ' -f2 || echo -)"
	reply, output, err := conn.dispatch(hostAgentMsg{Type: "exec", Command: script, Timeout: 10000}, 12*time.Second)
	if err != nil || reply.ExitCode != 0 {
		return
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	info := model.AgentDevice{}
	if len(lines) > 0 {
		info.OS = strings.TrimSpace(lines[0])
	}
	if len(lines) > 1 {
		info.Hostname = strings.TrimSpace(lines[1])
	}
	if len(lines) > 2 {
		for _, field := range strings.Fields(strings.TrimSpace(lines[2])) {
			if net.ParseIP(field) != nil {
				info.IP = field
				break
			}
		}
	}
	h.mu.Lock()
	if h.conns[deviceID] == conn {
		h.hostInfo[deviceID] = info
	}
	h.mu.Unlock()
}

func (h *hostHub) Unregister(deviceID string) {
	h.unregister(deviceID, h.get(deviceID))
}

func (h *hostHub) unregister(deviceID string, conn *hostConn) {
	if conn == nil {
		return
	}
	h.mu.Lock()
	if h.conns[deviceID] == conn {
		delete(h.conns, deviceID)
		delete(h.names, deviceID)
		delete(h.users, deviceID)
		delete(h.spaces, deviceID)
		delete(h.hostInfo, deviceID)
	}
	h.mu.Unlock()
	conn.closeOnce.Do(func() {
		close(conn.closed)
		_ = conn.ws.Close()
	})
}

func (h *hostHub) readLoop(deviceID string, conn *hostConn) {
	defer h.unregister(deviceID, conn)
	for {
		_, data, err := conn.ws.ReadMessage()
		if err != nil {
			return
		}
		var reply hostAgentReply
		if json.Unmarshal(data, &reply) != nil {
			continue
		}
		conn.mu.Lock()
		conn.lastSeen = time.Now()
		task := conn.tasks[reply.TaskID]
		conn.mu.Unlock()
		if task == nil {
			continue
		}
		task.mu.Lock()
		if reply.Type == "exec_output" {
			task.out.WriteString(reply.Data)
		} else {
			select {
			case task.ch <- reply:
			default:
			}
		}
		task.mu.Unlock()
	}
}

func (h *hostHub) get(deviceID string) *hostConn {
	h.mu.RLock()
	conn := h.conns[deviceID]
	h.mu.RUnlock()
	return conn
}

func (h *hostHub) List(user, space string) []model.AgentDevice {
	items := []model.AgentDevice{}
	now := time.Now()
	h.mu.RLock()
	defer h.mu.RUnlock()
	for id, conn := range h.conns {
		conn.mu.Lock()
		lastSeen := conn.lastSeen
		conn.mu.Unlock()
		if now.Sub(lastSeen) > 2*hostAgentTimeout {
			continue
		}
		if user != "" && h.users[id] != user {
			continue
		}
		if space != "" && h.spaces[id] != space {
			continue
		}
		info := h.hostInfo[id]
		items = append(items, model.AgentDevice{
			ID: id, Name: h.names[id], User: h.users[id], Space: h.spaces[id],
			OS: info.OS, Hostname: info.Hostname, IP: info.IP,
			ConnectedAt: lastSeen, LastSeen: lastSeen, Online: true,
		})
	}
	return items
}

// dispatch 下发任务并等待结果；exec 类任务的 stdout/stderr 分片由 readLoop 聚合到 task.out。
func (c *hostConn) dispatch(msg hostAgentMsg, timeout time.Duration) (hostAgentReply, string, error) {
	c.mu.Lock()
	c.seq++
	taskID := fmt.Sprintf("%d", c.seq)
	task := &hostTask{ch: make(chan hostAgentReply, 1)}
	c.tasks[taskID] = task
	msg.TaskID = taskID
	err := c.ws.WriteJSON(msg)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.tasks, taskID)
		c.mu.Unlock()
	}()
	if err != nil {
		return hostAgentReply{}, "", fmt.Errorf("%w：%v", ErrAgentOffline, err)
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case reply := <-task.ch:
		if reply.Error != "" {
			return reply, "", fmt.Errorf("%s", reply.Error)
		}
		task.mu.Lock()
		output := task.out.String()
		task.mu.Unlock()
		return reply, output, nil
	case <-c.closed:
		return hostAgentReply{}, "", ErrAgentOffline
	case <-timer.C:
		if strings.HasPrefix(msg.Type, "project_file_") {
			return hostAgentReply{}, "", fmt.Errorf("项目下发响应超时，请确认研发机运行最新版 host-agent")
		}
		return hostAgentReply{}, "", fmt.Errorf("host-agent 响应超时")
	}
}

// AgentExec 在指定研发机上执行命令，返回合并输出与退出码。
func (h *hostHub) AgentExec(user model.User, deviceID, command, workDir string, timeoutMS int) (string, int, int64, error) {
	h.mu.RLock()
	conn := h.conns[deviceID]
	allowed := h.users[deviceID] == user.Name && h.spaces[deviceID] == user.Space
	h.mu.RUnlock()
	if conn == nil || !allowed {
		return "", -1, 0, fmt.Errorf("本机代理不在线或不可访问")
	}
	if strings.TrimSpace(command) == "" {
		return "", -1, 0, fmt.Errorf("命令不能为空")
	}
	if timeoutMS <= 0 {
		timeoutMS = 120000
	}
	reply, output, err := conn.dispatch(hostAgentMsg{
		Type: "exec", Command: command, Path: workDir, Timeout: timeoutMS,
	}, time.Duration(timeoutMS+5000)*time.Millisecond)
	if err != nil {
		return output, -1, reply.Duration, err
	}
	return output, reply.ExitCode, reply.Duration, nil
}

// AgentFileList 列出研发机/运维主机上的目录内容（path 为空时进入账号家目录）。
func (h *hostHub) AgentFileList(user model.User, deviceID, path string) ([]HostDirEntry, error) {
	conn, err := h.projectConn(user, deviceID)
	if err != nil {
		return nil, err
	}
	reply, _, err := conn.dispatch(hostAgentMsg{Type: "file_list", Path: path}, hostAgentTimeout)
	if err != nil {
		return nil, err
	}
	return reply.Entries, nil
}

// AgentReadFile 读取主机上的任意文件（路径相对账号家目录，支持 ~/ 展开）。
func (h *hostHub) AgentReadFile(user model.User, deviceID, path string, maxBytes int) (string, error) {
	conn, err := h.projectConn(user, deviceID)
	if err != nil {
		return "", err
	}
	if maxBytes <= 0 {
		maxBytes = 256 << 10
	}
	reply, _, err := conn.dispatch(hostAgentMsg{Type: "file_read", Path: path, MaxBytes: maxBytes}, hostAgentTimeout)
	if err != nil {
		return "", err
	}
	return reply.Content, nil
}

// AgentWriteFile 写入主机上的文件，backup 为真时先把原文件改名为 .bak。
func (h *hostHub) AgentWriteFile(user model.User, deviceID, path, content string, backup bool) error {
	conn, err := h.projectConn(user, deviceID)
	if err != nil {
		return err
	}
	request := hostAgentMsg{Type: "file_write", Path: path, Content: content}
	if backup {
		request.Backup = 1
	}
	_, _, err = conn.dispatch(request, hostAgentTimeout)
	return err
}

// AgentFileRead 读取研发机上项目内的文件内容，路径相对项目根目录。
func (h *hostHub) AgentFileRead(user model.User, deviceID, projectDir, rel string, maxBytes int) (string, error) {
	conn, err := h.projectConn(user, deviceID)
	if err != nil {
		return "", err
	}
	if maxBytes <= 0 {
		maxBytes = 256 << 10
	}
	reply, _, err := conn.dispatch(hostAgentMsg{Type: "project_file_read", Root: projectDir, Path: rel, MaxBytes: maxBytes}, hostAgentTimeout)
	if err != nil {
		return "", err
	}
	return reply.Content, nil
}

// AgentFileWrite 写入研发机上项目内的文件，backup 为真时保留 .bak。
func (h *hostHub) AgentFileWrite(user model.User, deviceID, projectDir, rel, content string, backup bool) error {
	conn, err := h.projectConn(user, deviceID)
	if err != nil {
		return err
	}
	request := hostAgentMsg{Type: "project_file_write", Root: projectDir, Path: rel, Content: content}
	if backup {
		request.Backup = 1
	}
	_, _, err = conn.dispatch(request, hostAgentTimeout)
	return err
}

// projectConn 校验设备归属后返回连接，供项目文件读写复用。
func (h *hostHub) projectConn(user model.User, deviceID string) (*hostConn, error) {
	h.mu.RLock()
	conn := h.conns[deviceID]
	allowed := h.users[deviceID] == user.Name && h.spaces[deviceID] == user.Space
	h.mu.RUnlock()
	if conn == nil {
		return nil, ErrAgentOffline
	}
	if !allowed {
		return nil, fmt.Errorf("设备不可访问")
	}
	return conn, nil
}

// AgentInstall 在当前用户所属的设备上安装生成的配置包。
func (h *hostHub) AgentInstall(user model.User, deviceID, target, scope, projectDir string, files []model.ExportFile) ([]model.InstalledFile, error) {
	h.mu.RLock()
	conn := h.conns[deviceID]
	allowed := h.users[deviceID] == user.Name && h.spaces[deviceID] == user.Space
	h.mu.RUnlock()
	if conn == nil {
		return nil, ErrAgentOffline
	}
	if !allowed {
		return nil, fmt.Errorf("设备不可访问")
	}
	conn.installMu.Lock()
	defer conn.installMu.Unlock()
	readType, writeType := "file_read", "file_write"
	if scope == "project" {
		readType, writeType = "project_file_read", "project_file_write"
	} else {
		projectDir = ""
	}
	installed := make([]model.InstalledFile, 0, len(files))
	for _, file := range files {
		if file.Path == "OPENITER-README.md" {
			continue
		}
		rel := installRelPath(target, scope, file.Path)
		address := filepath.ToSlash(rel)
		if scope != "project" {
			address = "~/" + address
		}
		request := hostAgentMsg{Type: readType, Root: projectDir, Path: address, MaxBytes: 2 << 20}
		reply, _, err := conn.dispatch(request, hostAgentTimeout)
		if err != nil && (scope == "project" || reply.Type != "file_result" || !legacyFileMissing(reply.Error)) {
			return installed, fmt.Errorf("读取 %s 失败：%w", rel, err)
		}
		content, status := file.Content, "created"
		if err == nil && reply.Status != "missing" {
			status = "updated"
			if isInstallConfig(file.Path) && strings.TrimSpace(reply.Content) != "" {
				status = "merged"
				if filepath.Ext(rel) == ".json" {
					content, err = mergeJSONText(reply.Content, content)
				} else {
					content = mergeTOMLText(reply.Content, content)
				}
				if err != nil {
					return installed, fmt.Errorf("合并 %s 失败：%w", rel, err)
				}
			}
		}
		if err == nil && reply.Status != "missing" && content == reply.Content {
			status = "unchanged"
		} else {
			request.Type, request.Content, request.Backup = writeType, content, 1
			if _, _, err := conn.dispatch(request, hostAgentTimeout); err != nil {
				return installed, fmt.Errorf("写入 %s 失败：%w", rel, err)
			}
		}
		installed = append(installed, model.InstalledFile{Path: rel, Status: status})
	}
	return installed, nil
}

func legacyFileMissing(message string) bool {
	message = strings.ToLower(message)
	return strings.Contains(message, "no such file or directory") || strings.Contains(message, "the system cannot find the")
}
