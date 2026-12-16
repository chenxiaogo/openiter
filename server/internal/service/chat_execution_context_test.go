package service

import (
	"strings"
	"testing"
	"time"

	"openiter/internal/model"
)

func TestExecutorContextPromptCarriesHistory(t *testing.T) {
	user := model.User{Name: "tester", Space: "s"}
	session := model.ChatSession{ID: "chat-1", Owner: user.Name, Space: user.Space, WorkIssueID: "issue-1"}
	data := Data{
		WorkIssues: map[string]model.WorkIssue{
			"issue-1": {ID: "issue-1", Title: "修复登录问题", State: model.IssueRunning, Body: "输入手机号后报 500", Acceptance: "登录成功", Owner: user.Name, Space: user.Space},
		},
		WorkComments: map[string]model.WorkComment{
			"c1": {ID: "c1", IssueID: "issue-1", Author: "tester", Content: "日志在 /tmp/app.log", At: time.Now()},
		},
	}
	project := model.LocalProject{Name: "demo", ProjectDir: t.TempDir(), TestCommand: []string{"go", "test", "./..."}}
	history := []ChatMessage{
		{ID: "m1", Role: "user", Content: "先看一下登录接口"},
		{ID: "m2", Role: "assistant", Content: "定位到 handler/login.go 空指针", ExecutionTools: []model.ChatExecutionTool{
			{Name: "read", Detail: "server/handler/login.go", Status: "completed"},
			{Name: "bash", Detail: "go test ./server/...", Status: "completed"},
		}},
	}

	prompt := (&Service{}).executorContextPrompt(data, user, session, project, "继续", "", "1. 理解与取证", history)
	for _, want := range []string{
		"## 当前任务\n继续",
		"## 关联看板任务",
		"修复登录问题",
		"验收标准：\n登录成功",
		"日志在 /tmp/app.log",
		"## 最近的对话上下文",
		"user：先看一下登录接口",
		"assistant：定位到 handler/login.go 空指针",
		"## 上次执行已调用的工具",
		"- read：server/handler/login.go",
		"- bash：go test ./server/...",
		"## 执行环境",
		"项目：demo",
		"自动化测试命令：go test ./...",
		"## 同类任务的历史经验（Playbook）",
		"1. 理解与取证",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt 缺少 %q：\n%s", want, prompt)
		}
	}
	if strings.Index(prompt, "## 当前任务") > strings.Index(prompt, "## 最近的对话上下文") {
		t.Error("当前诉求应放在历史之前，避免被长上下文淹没")
	}
}

func TestExecutorContextPromptIncrementalTestGuidance(t *testing.T) {
	user := model.User{Name: "tester", Space: "s"}
	// make test（本项目即全量 go test ./...）应给出按包/用例的增量命令，避免每轮全量编译。
	prompt := (&Service{}).executorContextPrompt(Data{}, user, model.ChatSession{},
		model.LocalProject{Name: "openiter", TestCommand: []string{"make", "test"}}, "改个字段", "", "", nil)
	for _, want := range []string{"go test ./internal/<改动包>", "收尾时再跑一次全量", "make test"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("Go 项目 prompt 缺少增量测试指引 %q：\n%s", want, prompt)
		}
	}
	if !strings.Contains(prompt, "工具使用约束") || !strings.Contains(prompt, "纯后端、配置、文档类改动不要启动浏览器") {
		t.Errorf("prompt 缺少浏览器按需调用约束：\n%s", prompt)
	}
	// 非 Go 命令也要有「先子集后全量」的护栏，只是不给具体 go 命令。
	other := incrementalTestGuidance([]string{"npm", "test"})
	if !strings.Contains(other, "相关的测试子集") || strings.Contains(other, "go test") {
		t.Errorf("非 Go 项目指引不当：%s", other)
	}
}

func TestExecutorContextPromptIssueInvisibleSkipsContext(t *testing.T) {
	user := model.User{Name: "tester", Space: "s"}
	data := Data{
		WorkIssues: map[string]model.WorkIssue{
			"secret": {ID: "secret", Title: "别人的任务", State: model.IssueTodo, Owner: "other", Space: "other"},
		},
	}
	prompt := (&Service{}).executorContextPrompt(data, user, model.ChatSession{}, model.LocalProject{}, "加个接口", "secret", "", nil)
	if strings.Contains(prompt, "别人的任务") {
		t.Errorf("不可见任务不应进入 prompt：\n%s", prompt)
	}
}

func TestRecentExecutorToolsTruncatesAndLimits(t *testing.T) {
	history := []ChatMessage{
		{Role: "assistant", ExecutionTools: []model.ChatExecutionTool{
			{Name: "read", Detail: "a.go", Status: "completed"},
			{Name: "bash", Detail: strings.Repeat("x", 2000), Status: "failed"},
		}},
		{Role: "tool", Content: "不应进入"},
	}
	lines := recentExecutorTools(history)
	if len(lines) != 2 {
		t.Fatalf("工具条数 = %d，want 2：%v", len(lines), lines)
	}
	if !strings.Contains(lines[1], "failed") {
		t.Error("失败状态应标注，便于执行器知道上次哪里出错")
	}
	for _, line := range lines {
		if len([]rune(line)) > executorToolRunes+80 {
			t.Errorf("工具详情未截断：%d 字符", len([]rune(line)))
		}
	}
}

func TestRecentConversationTurnsSkipsToolsAndTruncates(t *testing.T) {
	messages := []ChatMessage{
		{Role: "user", Content: "问题"},
		{Role: "tool", Content: "不应出现"},
		{Role: "assistant", Content: strings.Repeat("x", 10000)},
		{Role: "user", Content: "继续"},
	}
	turns := recentConversationTurns(messages, 6)
	var joined strings.Builder
	for _, turn := range turns {
		joined.WriteString(turn.Content)
	}
	if strings.Contains(joined.String(), "不应出现") {
		t.Error("tool 消息不应进入上下文")
	}
	if !strings.Contains(joined.String(), "继续") {
		t.Error("最近消息应在上下文中")
	}
	for _, turn := range turns {
		if len([]rune(turn.Content)) > 601 {
			t.Errorf("历史未截断：%d 字符", len([]rune(turn.Content)))
		}
	}
	// 时间正序：最后一条应是「继续」。
	if got := turns[len(turns)-1].Content; got != "继续" {
		t.Fatalf("最后一条 = %q， want 继续", got)
	}
}
