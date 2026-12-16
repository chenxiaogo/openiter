package model

import "testing"

// 老库默认只有 4 条 IoT 技能、MCP 服务为空：种子要清掉无关技能、补齐内置资产。
func TestSeedCapabilitiesUpgradesOldState(t *testing.T) {
	d := Data{Assistant: AssistantConfig{Skills: []AssistantSkill{
		{ID: "iot-apply", Name: "iot-apply", Content: "IoT 技能", Enabled: true},
		{ID: "iot-propose", Name: "iot-propose", Content: "IoT 技能", Enabled: true},
		{ID: "iot-explore", Name: "iot-explore", Content: "IoT 技能", Enabled: true},
		{ID: "iot-archive", Name: "iot-archive", Content: "IoT 技能", Enabled: true},
	}}}
	if !SeedCapabilities(&d) {
		t.Fatal("老库应当被种子改动")
	}
	for _, skill := range d.Assistant.Skills {
		if obsoleteSkillIDs[skill.ID] {
			t.Fatalf("无用的 IoT 技能 %s 仍留在助手技能里", skill.ID)
		}
	}
	wantSkills := map[string]bool{
		"code-review": true, "bug-diagnosis": true, "test-case-design": true,
		"release-checklist": true, "sql-assistant": true, "meeting-notes": true,
	}
	for id := range wantSkills {
		found := false
		for _, skill := range d.Assistant.Skills {
			if skill.ID == id {
				found = true
				if !skill.Enabled || !skill.Builtin {
					t.Fatalf("内置技能 %s 应默认启用并标记 Builtin", id)
				}
			}
		}
		if !found {
			t.Fatalf("内置技能 %s 未注入", id)
		}
	}
	for _, id := range []string{"github", "postgres", "k8s", "feishu", "context7", "playwright"} {
		srv, ok := d.MCPServers[id]
		if !ok {
			t.Fatalf("内置 MCP 服务 %s 未注入", id)
		}
		if srv.Enabled {
			t.Fatalf("内置 MCP 服务 %s 应默认停用（等用户配好环境变量）", id)
		}
		if srv.URLRef == "" || !srv.Builtin {
			t.Fatalf("内置 MCP 服务 %s 应登记环境变量名并标记 Builtin", id)
		}
	}
	if d.CapabilitySeedVersion != capabilitySeedVersionCurrent {
		t.Fatalf("种子版本号未推进：got %d", d.CapabilitySeedVersion)
	}
	if SeedCapabilities(&d) {
		t.Fatal("同版本种子重复执行不应再改动数据")
	}
}

// 用户已装的同名技能 / 已登记的同名 MCP 连接保持原样，种子只补缺失项。
func TestSeedCapabilitiesKeepsUserEdits(t *testing.T) {
	d := Data{
		Assistant: AssistantConfig{Skills: []AssistantSkill{
			{ID: "code-review", Name: "我的评审规范", Content: "用户自定义内容", Enabled: false},
			{ID: "my-skill", Name: "私有技能", Content: "别动我", Enabled: true},
		}},
		MCPServers: map[string]MCPServer{
			"github": {ID: "github", Name: "我的 GitHub", URLRef: "MY_GITHUB", Enabled: true},
		},
	}
	SeedCapabilities(&d)
	var review, mine bool
	for _, skill := range d.Assistant.Skills {
		switch skill.ID {
		case "code-review":
			review = true
			if skill.Name != "我的评审规范" || skill.Content != "用户自定义内容" || skill.Enabled {
				t.Fatal("用户改过的同 ID 技能被种子覆盖")
			}
		case "my-skill":
			mine = true
			if skill.Content != "别动我" {
				t.Fatal("用户自建技能被种子改动")
			}
		}
	}
	if !review || !mine {
		t.Fatal("用户技能在种子执行后丢失")
	}
	if srv := d.MCPServers["github"]; srv.Name != "我的 GitHub" || srv.URLRef != "MY_GITHUB" || !srv.Enabled {
		t.Fatal("用户已登记的 MCP 连接被种子覆盖")
	}
	if _, ok := d.MCPServers["gitlab"]; !ok {
		t.Fatal("种子没有补齐缺失的 MCP 连接")
	}
}

// 用户删光内置资产后重启不应复活（版本号闸门，与 workboard 示例同口径）。
func TestSeedCapabilitiesDoesNotReviveAfterDelete(t *testing.T) {
	d := Data{CapabilitySeedVersion: capabilitySeedVersionCurrent}
	SeedCapabilities(&d)
	if len(d.Assistant.Skills) != 0 || len(d.MCPServers) != 0 {
		t.Fatal("已标记种子执行过，却仍重新注入内置资产")
	}
}

// Seed() 生成的新库：默认装好一批内置技能，但 MCP 目录由启动迁移补齐。
func TestSeedShipsBuiltinSkillsOnly(t *testing.T) {
	d := Seed()
	if len(d.Assistant.Skills) < 10 {
		t.Fatalf("新库内置技能太少：%d", len(d.Assistant.Skills))
	}
	for _, skill := range d.Assistant.Skills {
		if !skill.Builtin {
			t.Fatalf("Seed 里的技能 %s 未标记 Builtin", skill.ID)
		}
		if obsoleteSkillIDs[skill.ID] {
			t.Fatalf("Seed 里仍有 IoT 技能 %s", skill.ID)
		}
	}
}
