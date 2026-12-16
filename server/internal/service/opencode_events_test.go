package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 旧版 OpenCode 会返回 text 事件，应直接汇总为摘要。
func TestParseOpencodeEventsLegacyText(t *testing.T) {
	output := strings.Join([]string{
		`{"type":"step_start","part":{"type":"step-start"}}`,
		`{"type":"text","part":{"type":"text","text":"已实现 Subtract 并补充测试。"}}`,
	}, "\n")
	summary, err := parseOpencodeEvents(output)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary, "Subtract") {
		t.Fatalf("summary = %q", summary)
	}
}

// 新版 OpenCode 只有 step/tool 事件，也必须给出可用摘要而不是空串。
func TestParseOpencodeEventsNewToolOnly(t *testing.T) {
	output := strings.Join([]string{
		`{"type":"step_start","part":{"type":"step-start"}}`,
		`{"type":"tool_use","part":{"type":"tool","tool":"edit","state":{"status":"completed","title":"calc.go"}}}`,
		`{"type":"tool_use","part":{"type":"tool","tool":"write","state":{"status":"completed","title":"calc_test.go"}}}`,
		`{"type":"step_finish","part":{"type":"step-finish"}}`,
	}, "\n")
	summary, err := parseOpencodeEvents(output)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary, "edit") || !strings.Contains(summary, "calc.go") {
		t.Fatalf("summary = %q", summary)
	}
}

// 工具调用的详情（命令 / 文件）要进入 progress，前端「工具调用 N 步」才会显示具体内容。
func TestOpencodeToolDetailInProgress(t *testing.T) {
	progress := &chatProgressBuffer{}
	out := chatCLIOutput{executor: "opencode", progress: progress}
	lines := strings.Join([]string{
		`{"type":"tool_use","part":{"type":"tool","tool":"bash","callID":"c1","state":{"status":"running","title":"npm test"}}}`,
		`{"type":"tool_use","part":{"type":"tool","tool":"edit","callID":"c2","state":{"status":"completed","input":{"filePath":"src/a.go"}}}}`,
	}, "\n")
	out.Write([]byte(lines + "\n"))
	snapshot := progress.Snapshot()
	if len(snapshot.Tools) != 2 {
		t.Fatalf("工具数 = %d，want 2：%+v", len(snapshot.Tools), snapshot.Tools)
	}
	if snapshot.Tools[0].Detail != "npm test" {
		t.Errorf("bash 详情 = %q，want npm test", snapshot.Tools[0].Detail)
	}
	if snapshot.Tools[1].Detail != "src/a.go" {
		t.Errorf("edit 详情 = %q，want src/a.go", snapshot.Tools[1].Detail)
	}
}

// 错误事件要能冒泡成错误，避免静默成功。
func TestParseOpencodeEventsError(t *testing.T) {
	output := `{"type":"error","error":{"message":"provider auth failed"}}`
	if _, err := parseOpencodeEvents(output); err == nil {
		t.Fatal("error event was swallowed")
	}
}

// 完全无事件时返回空摘要，交给调用方用工作区变更兜底。
// step_finish 的 token 占用要进入 progress，供「上下文已使用」显示（取最近值、不累加）。
func TestOpencodeStepFinishContextTokens(t *testing.T) {
	progress := &chatProgressBuffer{}
	out := chatCLIOutput{executor: "opencode", progress: progress}
	lines := strings.Join([]string{
		`{"type":"step_finish","part":{"type":"step-finish","tokens":{"total":8951,"input":7153,"output":6,"cache":{"read":1792,"write":0}}}}`,
		`{"type":"step_finish","part":{"type":"step-finish","tokens":{"total":12345,"input":11000,"output":345,"reasoning":0,"cache":{"read":0,"write":0}}}}`,
	}, "\n")
	out.Write([]byte(lines + "\n"))
	snapshot := progress.Snapshot()
	if snapshot.ContextTokens != 12345 {
		t.Fatalf("上下文占用 = %d，want 最近一轮 12345（不累加）", snapshot.ContextTokens)
	}
}

// contextWindow 探测结果要能被 setContext 记录，且单独更新窗口不覆盖已用 token。
func TestProgressSetContextKeepsBoth(t *testing.T) {
	progress := &chatProgressBuffer{}
	progress.setContext(0, 960000)
	progress.setContext(190600, 0)
	snapshot := progress.Snapshot()
	if snapshot.ContextWindow != 960000 || snapshot.ContextTokens != 190600 {
		t.Fatalf("上下文 = %d/%d，want 190600/960000", snapshot.ContextTokens, snapshot.ContextWindow)
	}
}

// opencode models --verbose 的 JSON 块里读 limit.context，按模型名匹配。
func TestQueryExecutorModelWindow(t *testing.T) {
	script := filepath.Join(t.TempDir(), "opencode")
	body := `#!/bin/sh
cat <<'EOF'
opencode/big-pickle
{
  "id": "big-pickle",
  "providerID": "opencode",
  "limit": {"context": 200000, "output": 32000}
}
opencode-zen-free/hy4-flash-free
{
  "id": "hy4-flash-free",
  "providerID": "opencode-zen-free",
  "limit": {"context": 960000, "output": 32000}
}
EOF
`
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	if got := queryExecutorModelWindow(context.Background(), "opencode", script, "opencode-zen-free/hy4-flash-free"); got != 960000 {
		t.Fatalf("全名匹配窗口 = %d，want 960000", got)
	}
	if got := queryExecutorModelWindow(context.Background(), "opencode", script, "hy4-flash-free"); got != 960000 {
		t.Fatalf("裸名匹配窗口 = %d，want 960000", got)
	}
	if got := queryExecutorModelWindow(context.Background(), "opencode", script, "models-not-exist"); got != 0 {
		t.Fatalf("未知模型窗口 = %d，want 0", got)
	}
}

func TestParseOpencodeEventsEmpty(t *testing.T) {
	summary, err := parseOpencodeEvents("not json at all\n")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(summary) != "" {
		t.Fatalf("summary = %q", summary)
	}
}
