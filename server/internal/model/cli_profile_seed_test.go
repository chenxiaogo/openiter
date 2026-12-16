package model

import "testing"

// 老库 v1 只有三个语言类起步模板：升级到 v2 应清掉它们，补齐场景化开箱模板。
func TestSeedCLIProfilesUpgradesOldState(t *testing.T) {
	d := Data{
		CLIProfileSeedVersion: 1,
		Configs: map[string]Config{
			"profile-golang":          {ID: "profile-golang", Kind: "framework", CLIProfile: true},
			"profile-php":             {ID: "profile-php", Kind: "framework", CLIProfile: true},
			"profile-automation-test": {ID: "profile-automation-test", Kind: "framework", CLIProfile: true},
		},
	}
	if !SeedCLIProfiles(&d) {
		t.Fatal("老库应当被种子改动")
	}
	for _, id := range obsoleteCLIProfileIDs {
		if _, ok := d.Configs[id]; ok {
			t.Fatalf("无用的旧模板 %s 仍留在库里", id)
		}
	}
	profiles := builtinCLIProfiles()
	if len(profiles) < 6 {
		t.Fatalf("开箱模板太少：%d", len(profiles))
	}
	for _, profile := range profiles {
		got, ok := d.Configs[profile.ID]
		if !ok {
			t.Fatalf("开箱模板 %s 未注入", profile.ID)
		}
		if !got.CLIProfile || got.Kind != "framework" {
			t.Fatalf("模板 %s 不是 CLI 能力模板", profile.ID)
		}
		if got.Instruction == "" {
			t.Fatalf("模板 %s 缺少执行指令", profile.ID)
		}
	}
	if d.CLIProfileSeedVersion != cliProfileSeedVersionCurrent {
		t.Fatalf("种子版本号未推进：got %d", d.CLIProfileSeedVersion)
	}
	if SeedCLIProfiles(&d) {
		t.Fatal("同版本种子重复执行不应再改动数据")
	}
}

// 被任务引用的旧模板要保留，避免历史任务的 ProfileID 断链导致执行报「模板不存在」。
func TestSeedCLIProfilesKeepsReferencedLegacy(t *testing.T) {
	d := Data{
		CLIProfileSeedVersion: 1,
		Configs: map[string]Config{
			"profile-golang": {ID: "profile-golang", Kind: "framework", CLIProfile: true},
		},
		WorkIssues: map[string]WorkIssue{
			"issue-1": {ID: "issue-1", ProfileID: "profile-golang"},
		},
	}
	SeedCLIProfiles(&d)
	if _, ok := d.Configs["profile-golang"]; !ok {
		t.Fatal("被任务引用的旧模板被删除，会导致历史任务断链")
	}
}

// 用户改过的同 ID 模板不被覆盖，用户删光后重启也不复活（版本号闸门）。
func TestSeedCLIProfilesKeepsUserEditsAndNoRevive(t *testing.T) {
	custom := builtinCLIProfiles()[0]
	custom.Name = "我的定制模板"
	custom.Instruction = "用户自定义指令"
	d := Data{
		Configs:               map[string]Config{custom.ID: custom},
		CLIProfileSeedVersion: cliProfileSeedVersionCurrent,
	}
	SeedCLIProfiles(&d)
	if got := d.Configs[custom.ID]; got.Name != "我的定制模板" || got.Instruction != "用户自定义指令" {
		t.Fatal("用户改过的同 ID 模板被种子覆盖")
	}
	if len(d.Configs) != 1 {
		t.Fatal("已标记种子执行过，却仍重新注入模板")
	}
}

// 所有模板绑定的 Skill 必须是内置且启用的：下发时会校验，绑错 ID 会让用户执行任务报错。
func TestBuiltinCLIProfilesBindOnlyEnabledBuiltinSkills(t *testing.T) {
	enabled := map[string]bool{}
	for _, skill := range builtinAssistantSkills() {
		enabled[skill.ID] = skill.Enabled && skill.Content != ""
	}
	for _, profile := range builtinCLIProfiles() {
		if len(profile.MCPServerIDs) != 0 {
			t.Fatalf("模板 %s 不应绑定 MCP（内置 MCP 默认停用，下发会报错）", profile.ID)
		}
		if len(profile.SkillIDs) == 0 {
			t.Fatalf("模板 %s 没有绑定任何 Skill", profile.ID)
		}
		for _, id := range profile.SkillIDs {
			if !enabled[id] {
				t.Fatalf("模板 %s 绑定了未启用或不存在的 Skill %s", profile.ID, id)
			}
		}
	}
}
