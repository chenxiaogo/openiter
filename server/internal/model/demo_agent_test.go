package model

import (
	"testing"
)

// 历史数据里的演示 Agent 应在加载时被清理，不再出现在业务线 Agent 列表里。
func TestNormalizeRemovesLegacyDemoAgents(t *testing.T) {
	data := Seed()
	data.Configs["doubao"] = Config{ID: "doubao", Name: "豆包", Kind: "agent", Role: "general"}
	data.Configs["qianwen"] = Config{ID: "qianwen", Name: "千问", Kind: "agent", Role: "general"}
	data.Configs["codex"] = Config{ID: "codex", Name: "Codex", Kind: "agent", Role: "general"}
	data.Normalize()
	for _, id := range demoAgentIDs {
		if _, exists := data.Configs[id]; exists {
			t.Errorf("演示 Agent %s 未被清理", id)
		}
	}
}

// 专业 Agent 必须保留，清理逻辑不能误伤真实子能力。
func TestNormalizeKeepsBusinessAgents(t *testing.T) {
	data := Seed()
	data.Normalize()
	for _, id := range []string{"analyst", "investigator", "coder", "tester"} {
		if _, exists := data.Configs[id]; !exists {
			t.Errorf("业务线 Agent %s 被误删", id)
		}
	}
}

// 用户基于演示 ID 自行改造过的 Agent 不应被清理。
func TestNormalizeKeepsCustomizedAgentWithSameID(t *testing.T) {
	data := Seed()
	data.Configs["doubao"] = Config{ID: "doubao", Name: "我的豆包", Kind: "agent", Role: "coder", Group: "delivery"}
	data.Normalize()
	if _, exists := data.Configs["doubao"]; !exists {
		t.Fatal("用户改造过的 Agent 被误删")
	}
}

// 群聊成员里的演示 ID 要被剔除，避免出现幽灵成员。
func TestNormalizeStripsDemoMembersFromSessions(t *testing.T) {
	data := Seed()
	data.Sessions["chat-legacy"] = ChatSession{
		ID: "chat-legacy", Space: "研发体验空间", Kind: "group",
		Members: []string{"analyst", "doubao", "coder", "qianwen", "codex"},
	}
	data.Normalize()
	session := data.Sessions["chat-legacy"]
	if len(session.Members) != 2 {
		t.Fatalf("members = %v, want [analyst coder]", session.Members)
	}
	for _, member := range session.Members {
		if member == "doubao" || member == "qianwen" || member == "codex" {
			t.Errorf("演示成员 %s 仍在群聊里", member)
		}
	}
}

func TestNormalizeRemovesUnusedDemoChats(t *testing.T) {
	data := Seed()
	data.Normalize()
	if len(data.Sessions) != 0 || len(data.Messages) != 0 {
		t.Fatal("新状态不应自动生成演示会话")
	}
	for id, messages := range map[string][]ChatMessage{
		"chat-demo-group":   {{ID: "m1", Role: "user"}, {ID: "m2", Role: "assistant"}},
		"chat-demo-analyst": {{ID: "chat-demo-analyst-m1", Role: "assistant"}},
		"chat-demo-doubao":  {{ID: "chat-demo-doubao-m1", Role: "assistant"}, {ID: "real-message", Role: "user"}},
		"chat-demo-qianwen": {{ID: "chat-demo-qianwen-m1", Role: "assistant"}},
		"chat-real":         {{ID: "real-message", Role: "user"}},
	} {
		data.Sessions[id] = ChatSession{ID: id, Owner: "demo-lead", Space: "研发体验空间", Title: "需求理解"}
		data.Messages[id] = messages
	}
	data.Sessions["chat-real-task"] = ChatSession{ID: "chat-real-task", ConversationID: "chat-demo-qianwen"}
	for i := 0; i < 2; i++ {
		data.Normalize()
	}
	for _, id := range []string{"chat-demo-group", "chat-demo-analyst"} {
		if _, exists := data.Sessions[id]; exists || len(data.Messages[id]) != 0 {
			t.Errorf("旧演示会话 %s 仍存在", id)
		}
	}
	for _, id := range []string{"chat-real", "chat-demo-doubao", "chat-demo-qianwen"} {
		if _, exists := data.Sessions[id]; !exists || len(data.Messages[id]) == 0 {
			t.Errorf("包含真实记录的会话 %s 丢失", id)
		}
	}
}
