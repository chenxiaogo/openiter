package service

import (
	"strings"
	"testing"

	"openiter/internal/model"
)

func TestChatSessionTitle(t *testing.T) {
	user := User{Name: "alice", Space: "s1", OrgID: "org1"}
	data := &Data{WorkIssues: map[string]model.WorkIssue{
		"issue-1": {ID: "issue-1", Title: "检查项目", Space: "s1", OrgID: "org1", Owner: "alice"},
		"issue-2": {ID: "issue-2", Title: "别的项目", Space: "s2", OrgID: "org2", Owner: "bob"},
	}}
	question := "请按任务描述和验收标准完成交付。若任务涉及缺陷修复，先确认复现条件、根因和影响范围。平台会运行自动化测试。\n\n任务：检查项目"

	if got := chatSessionTitle(data, "issue-1", user, question); got != "检查项目" {
		t.Fatalf("关联任务应作为会话标题，得到 %q", got)
	}
	if got := chatSessionTitle(data, "issue-2", user, question); !strings.HasPrefix(got, "请按任务描述") {
		t.Fatalf("越权任务不应作为标题，得到 %q", got)
	}
	if got := chatSessionTitle(data, "missing", user, question); !strings.HasPrefix(got, "请按任务描述") {
		t.Fatalf("任务不存在时应回退问题文本，得到 %q", got)
	}
	if got := chatSessionTitle(data, "", user, question); len([]rune(got)) != 24 {
		t.Fatalf("普通对话应截前 24 字，得到 %q", got)
	}
	short := chatSessionTitle(data, "", user, "短问题")
	if short != "短问题" {
		t.Fatalf("短问题应原样保留，得到 %q", short)
	}
}
