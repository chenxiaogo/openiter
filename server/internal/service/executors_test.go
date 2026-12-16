package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeChatExecutorID(t *testing.T) {
	cases := map[string]string{
		"":           ChatExecutorBuiltin,
		"  ":         ChatExecutorBuiltin,
		"auto":       ChatExecutorBuiltin,
		"system":     ChatExecutorBuiltin,
		"builtin":    ChatExecutorBuiltin,
		"Codex":      "codex",
		" opencode ": "opencode",
	}
	for input, want := range cases {
		if got := normalizeChatExecutorID(input); got != want {
			t.Fatalf("normalizeChatExecutorID(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestChatExecutorsAlwaysIncludesBuiltin(t *testing.T) {
	list := ChatExecutors(context.Background())
	if len(list) == 0 {
		t.Fatal("执行器目录不能为空")
	}
	if list[0].ID != ChatExecutorBuiltin || !list[0].Available {
		t.Fatalf("系统自带执行器应始终可用，got %+v", list[0])
	}
	// 内置目录必须覆盖用户点名的几个编码 Agent。
	ids := map[string]bool{}
	for _, item := range list {
		ids[item.ID] = true
	}
	for _, want := range []string{"codex", "opencode", "codebuddy", "claude", "gemini", "copilot", "qwen", "cursor", "droid", "crush", "goose", "aider"} {
		if !ids[want] {
			t.Fatalf("执行器目录缺少 %s：%+v", want, list)
		}
	}
}

func TestChatExecutorCommandDefaults(t *testing.T) {
	t.Setenv("OPENITER_OPENCODE_MODEL", "")
	t.Setenv("OPENITER_MODEL_URL", "")
	dir := t.TempDir()
	cases := []struct {
		id   string
		want []string
	}{
		{"codex", []string{"exec", "--cd", dir, "--skip-git-repo-check", "--full-auto", "--json", "--", "实现需求"}},
		{"opencode", []string{"run", "--pure", "--dir", dir, "--format", "json", "实现需求"}},
		{"codebuddy", []string{"--verbose", "--output-format", "stream-json", "--include-partial-messages", "--permission-mode", "acceptEdits", "--allowedTools", "Read Write Edit Glob Grep Bash", "--disallowedTools", "Bash(rm:*) Bash(rmdir:*) Bash(unlink:*) Bash(shred:*)", "-p", "实现需求"}},
		{"claude", []string{"--verbose", "--output-format", "stream-json", "--include-partial-messages", "--permission-mode", "acceptEdits", "--allowedTools", "Read Write Edit Glob Grep Bash", "--disallowedTools", "Bash(rm:*) Bash(rmdir:*) Bash(unlink:*) Bash(shred:*)", "-p", "实现需求"}},
		{"gemini", []string{"--prompt", "实现需求", "--output-format", "text", "--approval-mode", "auto_edit"}},
		{"copilot", []string{"-p", "实现需求", "-s"}},
		{"qwen", []string{"--prompt", "实现需求", "--output-format", "json", "--approval-mode", "auto_edit"}},
		{"cursor", []string{"-p", "实现需求", "--output-format", "json"}},
		{"droid", []string{"exec", "--output-format", "json", "--auto", "low", "实现需求"}},
		{"crush", []string{"run", "--quiet", "实现需求"}},
		{"goose", []string{"run", "-t", "实现需求", "-q"}},
		{"aider", []string{"--message", "实现需求", "--yes", "--no-auto-commits", "--no-stream"}},
	}
	for _, tc := range cases {
		spec, ok := lookupChatExecutorSpec(tc.id)
		if !ok {
			t.Fatalf("缺少执行器 %s", tc.id)
		}
		bin, args, _, err := chatExecutorCommand(spec, dir, "实现需求", "sandbox")
		if err != nil {
			t.Fatalf("%s: %v", tc.id, err)
		}
		if bin != spec.Binary {
			t.Fatalf("%s binary = %q, want %q", tc.id, bin, spec.Binary)
		}
		if strings.Join(args, "\x00") != strings.Join(tc.want, "\x00") {
			t.Fatalf("%s args = %v, want %v", tc.id, args, tc.want)
		}
	}
}

func TestCliExecutorPermissionFollowsMode(t *testing.T) {
	for _, id := range []string{"codebuddy", "claude"} {
		spec, ok := lookupChatExecutorSpec(id)
		if !ok {
			t.Fatalf("缺少执行器 %s", id)
		}
		_, sandboxArgs, _, err := chatExecutorCommand(spec, t.TempDir(), "实现需求", "sandbox")
		if err != nil {
			t.Fatalf("%s sandbox: %v", id, err)
		}
		sandbox := strings.Join(sandboxArgs, " ")
		if strings.Contains(sandbox, "--dangerously-skip-permissions") {
			t.Fatalf("%s 默认模式不应全放开：%v", id, sandboxArgs)
		}
		if !strings.Contains(sandbox, "--allowedTools") || !strings.Contains(sandbox, "--disallowedTools") || !strings.Contains(sandbox, "Bash(rm:*)") {
			t.Fatalf("%s 默认模式应放行常规读写并禁止删除：%v", id, sandboxArgs)
		}
		_, fullArgs, _, err := chatExecutorCommand(spec, t.TempDir(), "实现需求", "full")
		if err != nil {
			t.Fatalf("%s full: %v", id, err)
		}
		full := strings.Join(fullArgs, " ")
		if !strings.Contains(full, "--dangerously-skip-permissions") {
			t.Fatalf("%s 完整访问应放开全部权限（含删除）：%v", id, fullArgs)
		}
		if strings.Contains(full, "--disallowedTools") {
			t.Fatalf("%s 完整访问不应再拦删除：%v", id, fullArgs)
		}
	}
}

func TestChatOpencodeUsesConfiguredGateway(t *testing.T) {
	t.Setenv("OPENITER_OPENCODE_MODEL", "")
	t.Setenv("OPENITER_EXECUTOR_CMD_OPENCODE", "")
	t.Setenv("OPENCODE_CONFIG", "")
	t.Setenv("OPENCODE_CONFIG_CONTENT", "")
	t.Setenv("OPENITER_MODEL_URL", "https://example.test/v1")
	t.Setenv("OPENITER_MODEL", "vendor/model")
	t.Setenv("OPENITER_MODEL_KEY", "test-gateway-key")
	spec, _ := lookupChatExecutorSpec("opencode")
	_, args, env, err := chatExecutorCommand(spec, t.TempDir(), "读取文件", "sandbox")
	if err != nil || !strings.Contains(strings.Join(args, " "), "--model openiter-gateway/vendor/model") {
		t.Fatalf("没有选用平台模型: %v, %v", args, err)
	}
	var hasConfig, hasKey bool
	for _, entry := range env {
		if strings.HasPrefix(entry, "OPENCODE_CONFIG_CONTENT=") {
			hasConfig = strings.Contains(entry, "{env:OPENITER_OPENCODE_GATEWAY_KEY}") && !strings.Contains(entry, "test-gateway-key")
		}
		hasKey = hasKey || entry == "OPENITER_OPENCODE_GATEWAY_KEY=test-gateway-key"
	}
	if !hasConfig || !hasKey {
		t.Fatal("模型配置应引用传入的环境变量")
	}
}

func TestChatExecutorCommandTemplateOverride(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OPENITER_EXECUTOR_CMD_CODEX", `["my-codex","--dir","{dir}","{prompt}","{perm}"]`)
	spec, _ := lookupChatExecutorSpec("codex")
	bin, args, _, err := chatExecutorCommand(spec, dir, "写个测试", "full")
	if err != nil {
		t.Fatal(err)
	}
	if bin != "my-codex" {
		t.Fatalf("binary = %q", bin)
	}
	want := []string{"--dir", dir, "写个测试", "full"}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("args = %v, want %v", args, want)
	}
}

func TestOpencodePermissionFollowsMode(t *testing.T) {
	if !strings.Contains(opencodePermission("sandbox"), `"bash":"deny"`) {
		t.Fatalf("沙箱模式应禁止 bash：%s", opencodePermission("sandbox"))
	}
	if !strings.Contains(opencodePermission("full"), `"bash":"allow"`) {
		t.Fatalf("完整访问应允许 bash：%s", opencodePermission("full"))
	}
}

func TestRunChatExecutorRejectsBadInput(t *testing.T) {
	ctx := context.Background()
	if _, err := RunChatExecutor(ctx, "unknown-executor", t.TempDir(), "hi", "sandbox"); err == nil {
		t.Fatal("未知执行器应报错")
	}
	if _, err := RunChatExecutor(ctx, "codex", "", "hi", "sandbox"); err == nil {
		t.Fatal("未选择项目应报错")
	}
	if _, err := RunChatExecutor(ctx, "codex", filepath.Join(t.TempDir(), "missing"), "hi", "sandbox"); err == nil {
		t.Fatal("项目目录不存在应报错")
	}
}

func TestChatExecutorInstallCommandWhitelist(t *testing.T) {
	if _, err := chatExecutorInstallCommand("builtin"); err == nil {
		t.Fatal("系统自带执行器不应有安装命令")
	}
	if _, err := chatExecutorInstallCommand("unknown-executor"); err == nil {
		t.Fatal("未知执行器应报错")
	}
	command, err := chatExecutorInstallCommand("codex")
	if err != nil || !strings.Contains(command, "@openai/codex") {
		t.Fatalf("codex 默认安装命令 = %q, %v", command, err)
	}
	t.Setenv("OPENITER_EXECUTOR_INSTALL_CODEX", "echo custom-install")
	if command, err := chatExecutorInstallCommand("codex"); err != nil || command != "echo custom-install" {
		t.Fatalf("安装命令应支持环境变量覆盖，got %q, %v", command, err)
	}
}

func TestInstallChatExecutorRunsWhitelistedCommand(t *testing.T) {
	t.Setenv("OPENITER_EXECUTOR_INSTALL_CODEX", "echo installed-ok")
	output, available, err := InstallChatExecutor(context.Background(), "codex")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, "installed-ok") {
		t.Fatalf("安装输出未回显：%q", output)
	}
	// 测试环境通常没有 codex，安装命令成功但探测不到二进制时应返回 false。
	if available {
		t.Log("检测到本机已安装 codex，跳过可用性断言")
	}
}

func TestRunChatExecutorExecutesCommand(t *testing.T) {
	// 用 sh 作为执行器二进制，验证命令模板覆盖与输出汇总链路。
	dir := t.TempDir()
	t.Setenv("OPENITER_EXECUTOR_CMD_CODEX", `["sh","-c","printf 'done:%s' \"$1\"","sh","{prompt}"]`)
	output, err := RunChatExecutor(context.Background(), "codex", dir, "hello", "sandbox")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(output) != "done:hello" {
		t.Fatalf("output = %q", output)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
}

func TestCodeBuddyOutputKeepsThinkingAndSearch(t *testing.T) {
	out := chatCLIOutput{executor: "codebuddy", progress: &chatProgressBuffer{}}
	lines := []string{
		`{"type":"assistant","message":{"content":[{"type":"thinking","text":"先找权限处理逻辑"},{"type":"tool_use","id":"t1","name":"Grep","input":{"pattern":"permission|sandbox"}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"已修好"}]}}`,
		`{"type":"result","result":"已修好","is_error":false}`,
	}
	for _, line := range lines {
		if _, err := out.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	got, err := out.finish()
	if err != nil {
		t.Fatal(err)
	}
	want := "深度思考\n先找权限处理逻辑\n搜索 permission|sandbox\n已修好"
	if got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

// 执行过程中（finish 之前）就要能看到进展：system/init 的就绪信号 + 思考/搜索过程，
// 否则前端会一直停在「等待执行器输出…」，直到停止后才发现其实早有数据。
func TestCodeBuddyProgressStreamsBeforeFinish(t *testing.T) {
	progress := &chatProgressBuffer{}
	out := chatCLIOutput{executor: "codebuddy", progress: progress}
	lines := []string{
		`{"type":"system","subtype":"init","apiKeySource":"www.codebuddy.ai","cwd":"/tmp","tools":["Read","Write"]}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","text":"正在对照截图"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"/tmp/a.png"}}]}}`,
	}
	for _, line := range lines {
		if _, err := out.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	live := progress.Snapshot()
	if !strings.Contains(live.Text, "codebuddy 已启动") {
		t.Fatalf("实时进展缺少 system/init 就绪信号：%q", live.Text)
	}
	if !strings.Contains(live.Text, "正在对照截图") {
		t.Fatalf("实时进展缺少思考过程：%q", live.Text)
	}
	if !strings.Contains(live.Text, "读取") {
		t.Fatalf("实时进展缺少工具过程：%q", live.Text)
	}
	if live.Version == 0 {
		t.Fatal("进展版本未递增，SSE 不会推送")
	}
	// system/init 的内部元数据不能被当成最终答案。
	got, err := out.finish()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "apiKeySource") || strings.Contains(got, "www.codebuddy.ai") {
		t.Fatalf("最终答案泄漏了 system/init 元数据：%q", got)
	}
}

// --include-partial-messages 下 CodeBuddy 的思考以 stream_event/thinking_delta 分片到达，
// 字段名是 thinking 而非 text。长思考期间这些分片必须实时出现在进展里，
// 否则用户只能看到「正在理解任务…」干等，误以为卡死。
func TestCodeBuddyStreamingThinkingDelta(t *testing.T) {
	progress := &chatProgressBuffer{}
	out := chatCLIOutput{executor: "codebuddy", progress: progress}
	lines := []string{
		`{"type":"system","subtype":"init","tools":["Read"]}`,
		`{"type":"stream_event","event":{"type":"content_block_start","content_block":{"type":"thinking"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"先看截图里的表格结构，"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"再按第二张图的格式重写"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"/tmp/a.png"}}}}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"先看截图里的表格结构，再按第二张图的格式重写"}]}}`,
	}
	for _, line := range lines {
		if _, err := out.Write([]byte(line + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	live := progress.Snapshot()
	const thinking = "先看截图里的表格结构，再按第二张图的格式重写"
	if strings.Count(live.Text, thinking) != 1 {
		t.Fatalf("思考分片应连续展示且只出现一次：%q", live.Text)
	}
	for _, want := range []string{"深度思考", thinking + "\n读取"} {
		if !strings.Contains(live.Text, want) {
			t.Fatalf("实时进展缺少 %q：%q", want, live.Text)
		}
	}
	if n := strings.Count(live.Text, "深度思考"); n != 1 {
		t.Fatalf("「深度思考」标题应只出现一次，实际 %d 次：%q", n, live.Text)
	}
}

func TestSummarizeCodeBuddyRawDropsJsonEvents(t *testing.T) {
	raw := `{"type":"system","subtype":"init","tools":["Read"]}` + "\n" +
		`{"type":"result","result":"ok"}` + "\n" +
		"普通文本输出\n"
	got, err := summarizeExecutorOutput("codebuddy", raw)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "system") || strings.Contains(got, "subtype") {
		t.Fatalf("原始 JSON 事件不应作为答案：%q", got)
	}
	if !strings.Contains(got, "普通文本输出") {
		t.Fatalf("普通文本应保留：%q", got)
	}
}
