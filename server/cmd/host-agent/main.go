// host-agent 本地代理：部署在目标虚拟机上，主动通过 WebSocket 反向连接云端，
// 让位于公网、无法主动拨入内网/NAT 后虚拟机的运维平台也能执行命令、操作文件。
//
// 原理：云端按 agent token 反查主机并注册一条隧道；云端下发的 exec / file_* 任务
// 通过这条隧道送达本进程，本进程在本地用 bash / os 执行后把结果流式回传。
//
// 用法：
//
//	host-agent -server wss://your-server.com/api/host-agent/connect -token hat_xxx
//
// 也可用环境变量 HOST_AGENT_SERVER / HOST_AGENT_TOKEN 提供。
// 断线后自动重连（指数退避）。
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/gorilla/websocket"
)

// serverMsg 云端下发到本 agent 的任务。
type serverMsg struct {
	Type     string `json:"type"`
	TaskID   string `json:"taskId"`
	Command  string `json:"command"`
	Path     string `json:"path"`
	Root     string `json:"root"`
	Content  string `json:"content"`
	MaxBytes int    `json:"maxBytes"`
	Backup   int    `json:"backup"`
	Timeout  int    `json:"timeout"` // 毫秒
	Encoding string `json:"encoding,omitempty"`
	// PTY 交互式终端
	Rows int    `json:"rows,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Term string `json:"term,omitempty"`
}

// agentMsg 本 agent 回传给云端的消息。
type agentMsg struct {
	Type       string     `json:"type"`
	TaskID     string     `json:"taskId"`
	Stream     string     `json:"stream,omitempty"`
	Data       string     `json:"data,omitempty"`
	ExitCode   int        `json:"exitCode,omitempty"`
	Status     string     `json:"status,omitempty"`
	Content    string     `json:"content,omitempty"`
	Error      string     `json:"error,omitempty"`
	Entries    []DirEntry `json:"entries,omitempty"`
	DurationMs int64      `json:"durationMs,omitempty"`
	Encoding   string     `json:"encoding,omitempty"`
}

// DirEntry 与云端 sshx.DirEntry 结构对齐。
type DirEntry struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Size       int64  `json:"size"`
	Permission string `json:"permission"`
	Owner      string `json:"owner"`
	Group      string `json:"group"`
	Modified   string `json:"modified"`
}

var writeMu sync.Mutex

// ptySessions 管理本机所有在途的交互式终端会话，key = ptyID。
var (
	ptyMu       sync.Mutex
	ptySessions = map[string]*ptySession{}
)

func main() {
	server := flag.String("server", envOr("HOST_AGENT_SERVER", ""), "云端 agent 端点，如 wss://example.com/api/agent/connect")
	token := flag.String("token", envOr("HOST_AGENT_TOKEN", ""), "本机设备 ID（同一账号下唯一）")
	user := flag.String("user", envOr("HOST_AGENT_USER", ""), "OpenIter 用户名（正式模式必需）")
	password := flag.String("password", envOr("HOST_AGENT_PASSWORD", ""), "OpenIter 密码（正式模式必需）")
	role := flag.String("role", envOr("HOST_AGENT_ROLE", "developer"), "演示模式角色")
	flag.Parse()

	if *server == "" || *token == "" {
		log.Fatal("必须提供 -server 和 -token（或环境变量 HOST_AGENT_SERVER / HOST_AGENT_TOKEN）")
	}

	rawURL := *server
	if strings.Contains(rawURL, "?") {
		rawURL += "&"
	} else {
		rawURL += "?"
	}
	rawURL += "token=" + *token

	header := http.Header{}
	if *user != "" {
		header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(*user+":"+*password)))
	}
	header.Set("X-Demo-Role", *role)

	dialer, err := deviceDialer(rawURL, os.Getenv("HOST_AGENT_TLS_CA_FILE"), os.Getenv("HOST_AGENT_TLS_CERT_FILE"), os.Getenv("HOST_AGENT_TLS_KEY_FILE"))
	if err != nil {
		log.Fatal(err)
	}
	for {
		if err := connect(rawURL, header, dialer); err != nil {
			log.Printf("连接断开/失败: %v，5s 后重连", err)
			time.Sleep(5 * time.Second)
			continue
		}
		// connect 正常返回（不应发生，除非被关闭）
		time.Sleep(5 * time.Second)
	}
}

func deviceDialer(address, caFile, certFile, keyFile string) (*websocket.Dialer, error) {
	dialer := *websocket.DefaultDialer
	if caFile == "" && certFile == "" && keyFile == "" {
		return &dialer, nil
	}
	if !strings.HasPrefix(address, "wss://") {
		return nil, fmt.Errorf("设备 TLS 配置需要 wss:// 地址")
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		pool := x509.NewCertPool()
		if err != nil || !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("无法加载 HOST_AGENT_TLS_CA_FILE")
		}
		config.RootCAs = pool
	}
	if certFile != "" || keyFile != "" {
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return nil, fmt.Errorf("加载设备证书和私钥：%w", err)
		}
		config.Certificates = []tls.Certificate{cert}
	}
	dialer.TLSClientConfig = config
	return &dialer, nil
}

func connect(rawURL string, header http.Header, dialer *websocket.Dialer) error {
	log.Printf("连接云端 %s", maskURL(rawURL))
	c, _, err := dialer.Dial(rawURL, header)
	if err != nil {
		return err
	}
	defer c.Close()
	log.Println("已连上云端，等待任务...")

	// 周期 ping 保活
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			writeMu.Lock()
			_ = c.WriteJSON(agentMsg{Type: "ping"})
			writeMu.Unlock()
		}
	}()

	for {
		_, data, err := c.ReadMessage()
		if err != nil {
			return err
		}
		var msg serverMsg
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "exec":
			go handleExec(c, msg)
		case "file_read":
			go handleFileRead(c, msg)
		case "file_write":
			go handleFileWrite(c, msg)
		case "file_list":
			go handleFileList(c, msg)
		case "project_file_read", "project_file_write":
			go handleProjectFile(c, msg)
		case "pty_start":
			go handlePtyStart(c, msg)
		case "pty_input":
			handlePtyInput(msg)
		case "pty_resize":
			handlePtyResize(msg)
		case "pty_close":
			handlePtyClose(msg)
		default:
			// ping 等心跳由云端忽略，无需处理
		}
	}
}

// defaultWorkDir 返回账号家目录（$HOME）；目录不存在（如容器内未创建）时返回空，
// 调用方应回退到 agent 启动目录，保持与旧行为兼容。
func defaultWorkDir() string {
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		return ""
	}
	if fi, err := os.Stat(h); err != nil || !fi.IsDir() {
		return ""
	}
	return h
}

func handleExec(c *websocket.Conn, msg serverMsg) {
	ctx := context.Background()
	var cancel context.CancelFunc
	if msg.Timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(msg.Timeout)*time.Millisecond)
	} else {
		ctx, cancel = context.WithCancel(ctx)
	}
	defer cancel()

	start := time.Now()
	cmd := buildShellCmd(ctx, msg.Command, false)
	// 云端可指定工作目录；未指定时回落到账号家目录
	if d := expandPath(msg.Path); d != "" {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			cmd.Dir = d
		}
	}
	if cmd.Dir == "" {
		if d := defaultWorkDir(); d != "" {
			cmd.Dir = d
		}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		sendResult(c, msg.TaskID, -1, "failed", err.Error())
		return
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		sendResult(c, msg.TaskID, -1, "failed", err.Error())
		return
	}
	if err := cmd.Start(); err != nil {
		sendResult(c, msg.TaskID, -1, "failed", err.Error())
		return
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go streamTo(c, msg.TaskID, "stdout", stdout, &wg)
	go streamTo(c, msg.TaskID, "stderr", stderr, &wg)
	wg.Wait()

	runErr := cmd.Wait()
	exitCode := 0
	status := "success"
	if runErr != nil {
		status = "failed"
		exitCode = 1
		if ee, ok := runErr.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		}
	}
	sendResultFull(c, msg.TaskID, exitCode, status, time.Since(start).Milliseconds())
}

func streamTo(c *websocket.Conn, taskID, stream string, r io.Reader, wg *sync.WaitGroup) {
	defer wg.Done()
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			writeMu.Lock()
			_ = c.WriteJSON(agentMsg{Type: "exec_output", TaskID: taskID, Stream: stream, Data: string(buf[:n])})
			writeMu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func sendResult(c *websocket.Conn, taskID string, exitCode int, status, errMsg string) {
	writeMu.Lock()
	defer writeMu.Unlock()
	_ = c.WriteJSON(agentMsg{Type: "exec_result", TaskID: taskID, ExitCode: exitCode, Status: status, Error: errMsg})
}

func sendResultFull(c *websocket.Conn, taskID string, exitCode int, status string, durationMs int64) {
	writeMu.Lock()
	defer writeMu.Unlock()
	_ = c.WriteJSON(agentMsg{Type: "exec_result", TaskID: taskID, ExitCode: exitCode, Status: status, DurationMs: durationMs})
}

// expandPath 把 "~/" 展开为当前用户家目录，让云端无需探测本机路径即可下发配置。
func expandPath(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if path == "~" {
				return home
			}
			return filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	return path
}

func handleFileRead(c *websocket.Conn, msg serverMsg) {
	data, err := os.ReadFile(expandPath(msg.Path))
	if err != nil {
		writeMu.Lock()
		_ = c.WriteJSON(agentMsg{Type: "file_result", TaskID: msg.TaskID, Error: err.Error()})
		writeMu.Unlock()
		return
	}
	if msg.MaxBytes > 0 && len(data) > msg.MaxBytes {
		data = data[:msg.MaxBytes]
	}
	// 云端要求 base64 时编码返回，保证二进制文件（压缩包/图片等）不损坏
	content := string(data)
	enc := ""
	if msg.Encoding == "base64" {
		content = base64.StdEncoding.EncodeToString(data)
		enc = "base64"
	}
	writeMu.Lock()
	_ = c.WriteJSON(agentMsg{Type: "file_result", TaskID: msg.TaskID, Content: content, Encoding: enc})
	writeMu.Unlock()
}

func handleFileWrite(c *websocket.Conn, msg serverMsg) {
	path := expandPath(msg.Path)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		writeMu.Lock()
		_ = c.WriteJSON(agentMsg{Type: "file_result", TaskID: msg.TaskID, Error: "创建目录失败: " + err.Error()})
		writeMu.Unlock()
		return
	}
	if msg.Backup == 1 {
		if _, err := os.Stat(path); err == nil {
			_ = os.Rename(path, path+".bak")
		}
	}
	content := []byte(msg.Content)
	// 云端以 base64 下发时先解码，保证二进制文件正确落盘
	if msg.Encoding == "base64" {
		dec, decErr := base64.StdEncoding.DecodeString(msg.Content)
		if decErr != nil {
			writeMu.Lock()
			_ = c.WriteJSON(agentMsg{Type: "file_result", TaskID: msg.TaskID, Error: "base64 解码失败: " + decErr.Error()})
			writeMu.Unlock()
			return
		}
		content = dec
	}
	if err := os.WriteFile(path, content, 0644); err != nil {
		writeMu.Lock()
		_ = c.WriteJSON(agentMsg{Type: "file_result", TaskID: msg.TaskID, Error: err.Error()})
		writeMu.Unlock()
		return
	}
	writeMu.Lock()
	_ = c.WriteJSON(agentMsg{Type: "file_result", TaskID: msg.TaskID})
	writeMu.Unlock()
}

func handleProjectFile(c *websocket.Conn, msg serverMsg) {
	reply := agentMsg{Type: "file_result", TaskID: msg.TaskID}
	reply.Content, reply.Status, reply.Error = projectFile(msg)
	writeMu.Lock()
	defer writeMu.Unlock()
	_ = c.WriteJSON(reply)
}

func projectFile(msg serverMsg) (content, status, message string) {
	dir := strings.TrimSpace(msg.Root)
	name := filepath.FromSlash(msg.Path)
	if !filepath.IsAbs(dir) || !filepath.IsLocal(name) || filepath.Clean(name) == "." {
		return "", "", "请提供目标电脑上已存在的项目绝对路径"
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", "", "无法打开项目目录：" + err.Error()
	}
	defer root.Close()
	previous, err := readProjectFile(root, name)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return "", "", err.Error()
	}
	if msg.Type == "project_file_read" {
		if missing {
			return "", "missing", ""
		}
		return string(previous), "", ""
	}
	if len(msg.Content) > 2<<20 {
		return "", "", "配置文件超过 2 MiB"
	}
	parent := filepath.Dir(name)
	if parent != "." {
		var current string
		for _, part := range strings.Split(parent, string(filepath.Separator)) {
			current = filepath.Join(current, part)
			if err := root.Mkdir(current, 0700); err != nil && !os.IsExist(err) {
				return "", "", err.Error()
			}
		}
	}
	if !missing && msg.Backup == 1 {
		if err := writeProjectFile(root, name+".bak", previous); err != nil {
			return "", "", "备份失败：" + err.Error()
		}
	}
	if err := writeProjectFile(root, name, []byte(msg.Content)); err != nil {
		return "", "", err.Error()
	}
	return "", "", ""
}

func readProjectFile(root *os.Root, name string) ([]byte, error) {
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 2<<20 {
		return nil, fmt.Errorf("%s 不是可用的配置文件或超过 2 MiB", name)
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (2<<20)+1))
	if len(data) > 2<<20 {
		return nil, fmt.Errorf("%s 超过 2 MiB", name)
	}
	return data, err
}

func writeProjectFile(root *os.Root, name string, content []byte) error {
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(content)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func handleFileList(c *websocket.Conn, msg serverMsg) {
	entries, err := listDir(expandPath(msg.Path))
	if err != nil {
		writeMu.Lock()
		_ = c.WriteJSON(agentMsg{Type: "file_result", TaskID: msg.TaskID, Error: err.Error()})
		writeMu.Unlock()
		return
	}
	writeMu.Lock()
	_ = c.WriteJSON(agentMsg{Type: "file_result", TaskID: msg.TaskID, Entries: entries})
	writeMu.Unlock()
}

func listDir(dir string) ([]DirEntry, error) {
	if dir == "" {
		// 未指定路径时进入账号家目录，而非 agent 的启动目录
		if d := defaultWorkDir(); d != "" {
			dir = d
		} else {
			dir = "."
		}
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	infos, err := f.Readdir(-1)
	if err != nil {
		return nil, err
	}
	out := make([]DirEntry, 0, len(infos))
	for _, fi := range infos {
		t := "file"
		switch {
		case fi.IsDir():
			t = "dir"
		case fi.Mode()&os.ModeSymlink != 0:
			t = "link"
		}
		out = append(out, DirEntry{
			Name:       fi.Name(),
			Type:       t,
			Size:       fi.Size(),
			Permission: fi.Mode().String(),
			Modified:   fi.ModTime().Format("2006-01-02 15:04"),
		})
	}
	return out, nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// defaultShell 返回本机可用的登录 shell。
// 优先用 $SHELL；否则按常见路径探测 bash（Debian/CentOS 等），
// 缺失时回落到 /bin/sh（Alpine 等 busybox 精简镜像只有 sh，没有 bash）。
func defaultShell() string {
	for _, cand := range []string{
		os.Getenv("SHELL"),
		"/bin/bash", "/usr/bin/bash",
		"/bin/sh", "/bin/ash",
	} {
		if cand == "" {
			continue
		}
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return "/bin/sh"
}

// maskURL 日志中隐去 token，避免泄露凭证。
func maskURL(u string) string {
	if i := strings.Index(u, "token="); i >= 0 {
		return u[:i] + "token=***"
	}
	return u
}

// ============================================================
// 交互式终端（PTY）
// ============================================================

// hostNsenterPrefix 当 agent 跑在容器里、且已挂载宿主机根(/host)并共享宿主机 PID(pid=host)时，
// 返回切入宿主机命名空间的 nsenter 前缀，让平台下发的命令/终端直接跑在宿主机上而非 agent 容器里。
// 由 HOST_AGENT_ENTER_HOST 控制：
//
//	"0"/"false"/"off" -> 强制关闭（命令在 agent 容器内执行，靠 /host 挂载访问宿主机文件）
//	"1"/"true"/"on"   -> 强制开启（无权限时 nsenter 会如实报 Permission denied）
//	未设置/"auto"     -> 自动检测：容器内且 /host 已挂载时探测 nsenter 是否可用，
//	                     不可用（缺 CAP_SYS_ADMIN / 用户命名空间隔离）则自动降级为容器内执行并告警，
//	                     避免每条命令都抛出权限错误。
//
// 命名空间参数可用 HOST_AGENT_NSENTER_FLAGS 覆盖（默认 "-t 1 -m -u -i -n -p"），
// 例如某些环境进不了 IPC 命名空间时可改为 "-t 1 -m -u -n -p" 去掉 -i。
func hostNsenterPrefix() []string {
	switch strings.ToLower(os.Getenv("HOST_AGENT_ENTER_HOST")) {
	case "0", "false", "off":
		return nil
	case "1", "true", "on":
		return nsenterCmd()
	}
	// auto
	if _, err := os.Stat("/.dockerenv"); err != nil {
		return nil // 不在容器内，无需切换
	}
	if _, err := os.Stat("/host"); err != nil {
		return nil // 未挂载宿主机根
	}
	if !nsenterAvailable() {
		log.Printf("[host-mode] 检测到容器环境且已挂载 /host，但 nsenter 切入宿主机命名空间失败" +
			"（缺 CAP_SYS_ADMIN 或存在用户命名空间隔离）。已自动降级为容器内执行，终端/命令将运行在 agent" +
			" 容器内（文件仍可经 /host 访问宿主机）。如需真正切入宿主机，请以特权模式运行容器" +
			"（privileged: true 或 user: host），或设置 HOST_AGENT_ENTER_HOST=0 显式关闭。")
		return nil
	}
	return nsenterCmd()
}

// nsenterCmd 返回 nsenter 命令前缀（含默认或自定义命名空间参数）。
func nsenterCmd() []string {
	flags := os.Getenv("HOST_AGENT_NSENTER_FLAGS")
	if flags == "" {
		flags = "-t 1 -m -u -i -n -p"
	}
	return append([]string{"nsenter"}, strings.Fields(flags)...)
}

var (
	nsenterProbed bool
	nsenterOK     bool
)

// nsenterAvailable 探测本环境是否能用 nsenter 切入宿主机命名空间（仅探测一次并缓存）。
// 仅当明确看到 "Permission denied"（进不去命名空间）才判定为不可用；其他错误
// （如探针命令 true 在宿主环境找不到）视为命名空间已可进入，仍认为可用。
func nsenterAvailable() bool {
	if nsenterProbed {
		return nsenterOK
	}
	nsenterProbed = true
	cmd := exec.Command("nsenter", append(strings.Fields("-t 1 -m -u -i -n -p"), "true")...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Env = append(os.Environ(), "PATH=/usr/bin:/bin:/sbin", "LC_ALL=C")
	if err := cmd.Run(); err != nil {
		if strings.Contains(stderr.String(), "Permission denied") {
			nsenterOK = false
			return false
		}
	}
	nsenterOK = true
	return true
}

// defaultShellInHost 返回宿主机侧可用的 shell 路径（该路径在宿主机挂载命名空间内解析）。
// 通过 /host 前缀探测宿主机文件系统，与 defaultShell 相同的优先级。
func defaultShellInHost() string {
	cands := []string{"/bin/bash", "/usr/bin/bash", "/bin/sh", "/bin/ash"}
	if s := os.Getenv("SHELL"); s != "" {
		cands = append([]string{s}, cands...)
	}
	for _, c := range cands {
		if _, err := os.Stat("/host" + c); err == nil {
			return c
		}
	}
	return "/bin/sh"
}

// buildShellCmd 构建执行命令：interactive=true 为交互终端(-i)，否则为一次性命令(-c)。
// 处于宿主机模式时经 nsenter 切入宿主机命名空间执行。ctx 为 nil 时用 exec.Command（PTY 场景）。
func buildShellCmd(ctx context.Context, command string, interactive bool) *exec.Cmd {
	inHost := hostNsenterPrefix() != nil
	shell := defaultShell()
	if inHost {
		shell = defaultShellInHost()
	}
	args := []string{"-c", command}
	if interactive {
		args = []string{"-i"}
	}
	if !inHost {
		if ctx != nil {
			return exec.CommandContext(ctx, shell, args...)
		}
		return exec.Command(shell, args...)
	}
	argv := append(append([]string{}, hostNsenterPrefix()...), shell)
	argv = append(argv, args...)
	if ctx != nil {
		return exec.CommandContext(ctx, argv[0], argv[1:]...)
	}
	return exec.Command(argv[0], argv[1:]...)
}

// ptySession 一个在本机运行的交互式 shell 会话。
type ptySession struct {
	id     string
	conn   *websocket.Conn
	master *os.File
	cmd    *exec.Cmd
	done   chan struct{}
}

// winsize 对应内核 struct winsize，用于 TIOCSWINSZ 设置终端尺寸。
type winsize struct {
	Row    uint16
	Col    uint16
	Xpixel uint16
	Ypixel uint16
}

func setWinsize(fd uintptr, rows, cols int) error {
	if rows <= 0 {
		rows = 40
	}
	if cols <= 0 {
		cols = 120
	}
	ws := winsize{Row: uint16(rows), Col: uint16(cols)}
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL, fd,
		uintptr(syscall.TIOCSWINSZ),
		uintptr(unsafe.Pointer(&ws)),
	)
	if errno != 0 {
		return errno
	}
	return nil
}

// handlePtyStart 打开 /dev/ptmx，启动用户登录 shell 并把其 stdio 绑定到从设备。
func handlePtyStart(c *websocket.Conn, msg serverMsg) {
	rows, cols := msg.Rows, msg.Cols
	if rows <= 0 {
		rows = 40
	}
	if cols <= 0 {
		cols = 120
	}
	term := msg.Term
	if term == "" {
		term = "xterm-256color"
	}

	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		ptySend(c, agentMsg{Type: "pty_error", TaskID: msg.TaskID, Error: "打开 PTY 失败: " + err.Error()})
		return
	}
	// unlockpt：解锁从设备
	var zero uint32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(),
		uintptr(syscall.TIOCSPTLCK), uintptr(unsafe.Pointer(&zero))); errno != 0 {
		master.Close()
		ptySend(c, agentMsg{Type: "pty_error", TaskID: msg.TaskID, Error: "解锁 PTY 失败: " + errno.Error()})
		return
	}

	// 取从设备序号（TIOCGPTN）
	var slaveN uint32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(),
		uintptr(syscall.TIOCGPTN), uintptr(unsafe.Pointer(&slaveN))); errno != 0 {
		master.Close()
		ptySend(c, agentMsg{Type: "pty_error", TaskID: msg.TaskID, Error: "获取 PTY 从设备失败"})
		return
	}
	slavePath := "/dev/pts/" + strconv.Itoa(int(slaveN))

	if err := setWinsize(master.Fd(), rows, cols); err != nil {
		master.Close()
		ptySend(c, agentMsg{Type: "pty_error", TaskID: msg.TaskID, Error: "设置终端尺寸失败: " + err.Error()})
		return
	}

	cmd := buildShellCmd(nil, "", true)
	// 交互终端默认打开在账号家目录，而非 agent 启动目录
	if d := defaultWorkDir(); d != "" {
		cmd.Dir = d
	}
	slave, err := os.OpenFile(slavePath, os.O_RDWR, 0)
	if err != nil {
		master.Close()
		ptySend(c, agentMsg{Type: "pty_error", TaskID: msg.TaskID, Error: "打开 PTY 从设备失败: " + err.Error()})
		return
	}
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	// 新会话并把从设备设为控制终端：
	// slave 已作为 Stdin/Stdout/Stderr（子进程 fd 0/1/2），Ctty=0 即指向它。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	cmd.Env = append(os.Environ(), "TERM="+term)

	if err := cmd.Start(); err != nil {
		slave.Close()
		master.Close()
		ptySend(c, agentMsg{Type: "pty_error", TaskID: msg.TaskID, Error: "启动 shell 失败: " + err.Error()})
		return
	}
	slave.Close() // 父进程无需保留从设备 fd

	sess := &ptySession{
		id: msg.TaskID, conn: c, master: master, cmd: cmd,
		done: make(chan struct{}),
	}
	ptyMu.Lock()
	ptySessions[msg.TaskID] = sess
	ptyMu.Unlock()

	ptySend(c, agentMsg{Type: "pty_ready", TaskID: msg.TaskID})

	// 读 PTY 主设备 -> 回传云端
	go func() {
		buf := make([]byte, 4096)
		for {
			n, rerr := master.Read(buf)
			if n > 0 {
				ptySend(c, agentMsg{Type: "pty_output", TaskID: msg.TaskID, Data: string(buf[:n])})
			}
			if rerr != nil {
				break
			}
		}
	}()

	// 等待 shell 退出
	go func() {
		werr := cmd.Wait()
		code := 0
		if werr != nil {
			code = 1
			if ee, ok := werr.(*exec.ExitError); ok {
				code = ee.ExitCode()
			}
		}
		ptySend(c, agentMsg{Type: "pty_exit", TaskID: msg.TaskID, ExitCode: code})
		ptyMu.Lock()
		delete(ptySessions, msg.TaskID)
		ptyMu.Unlock()
		master.Close()
		close(sess.done)
	}()
}

func handlePtyInput(msg serverMsg) {
	ptyMu.Lock()
	sess := ptySessions[msg.TaskID]
	ptyMu.Unlock()
	if sess == nil {
		return
	}
	_, _ = sess.master.Write([]byte(msg.Content))
}

func handlePtyResize(msg serverMsg) {
	ptyMu.Lock()
	sess := ptySessions[msg.TaskID]
	ptyMu.Unlock()
	if sess == nil {
		return
	}
	_ = setWinsize(sess.master.Fd(), msg.Rows, msg.Cols)
}

func handlePtyClose(msg serverMsg) {
	ptyMu.Lock()
	sess := ptySessions[msg.TaskID]
	ptyMu.Unlock()
	if sess == nil {
		return
	}
	if sess.cmd.Process != nil {
		_ = sess.cmd.Process.Signal(syscall.SIGHUP)
	}
	_ = sess.master.Close()
}

// ptySend 串行写一条 PTY 消息（与 exec/file 共用 writeMu）。
func ptySend(c *websocket.Conn, m agentMsg) {
	writeMu.Lock()
	defer writeMu.Unlock()
	_ = c.WriteJSON(m)
}
