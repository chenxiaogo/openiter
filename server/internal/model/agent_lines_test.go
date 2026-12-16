package model

import "testing"

// 老库里没有业务线配置时，要按内置目录补齐，否则流水线会退化成单阶段。
func TestSeedAgentLinesCreatesBuiltinLines(t *testing.T) {
	data := Data{Configs: map[string]Config{}}
	if !SeedAgentLines(&data) {
		t.Fatal("空库应产生改动")
	}
	delivery, exists := data.Configs["delivery"]
	if !exists || delivery.Kind != "agent-line" {
		t.Fatalf("应补齐研发交付业务线：%+v", data.Configs["delivery"])
	}
	ids := make([]string, 0, len(delivery.Capabilities))
	for _, capability := range delivery.Capabilities {
		ids = append(ids, capability.ID)
	}
	want := []string{"general", "requirement", "architecture", "coding", "testing", "defect", "release"}
	if len(ids) != len(want) {
		t.Fatalf("子能力 = %v，期望 %v", ids, want)
	}
	for i, id := range want {
		if ids[i] != id {
			t.Fatalf("第 %d 个子能力 = %q，期望 %q", i, ids[i], id)
		}
	}
	for _, line := range []string{"ai-drama", "commerce"} {
		if _, exists := data.Configs[line]; !exists {
			t.Fatalf("应补齐业务线 %s", line)
		}
	}
	if _, exists := data.Configs["ai-storage"]; exists {
		t.Fatal("不应再预置 AI 云存分析业务线")
	}
}

// 已配置的业务线不能被覆盖：用户改过的子能力目录必须原样保留。
func TestSeedAgentLinesKeepsUserCapabilities(t *testing.T) {
	data := Data{Configs: map[string]Config{
		"delivery": {ID: "delivery", Name: "我的交付线", Kind: "agent-line", Capabilities: []AgentCapability{
			{ID: "requirement", Name: "需求"},
		}},
	}}
	SeedAgentLines(&data)
	delivery := data.Configs["delivery"]
	if delivery.Name != "我的交付线" {
		t.Fatalf("名称被覆盖：%q", delivery.Name)
	}
	if len(delivery.Capabilities) != 1 || delivery.Capabilities[0].ID != "requirement" {
		t.Fatalf("子能力被覆盖：%+v", delivery.Capabilities)
	}
}

// 只有空子能力时才补，避免业务线在管理页显示成「没有能力」。
func TestSeedAgentLinesFillsEmptyCapabilities(t *testing.T) {
	data := Data{Configs: map[string]Config{
		"delivery": {ID: "delivery", Name: "研发交付", Kind: "agent-line"},
	}}
	if !SeedAgentLines(&data) {
		t.Fatal("补齐空子能力应算改动")
	}
	if len(data.Configs["delivery"].Capabilities) == 0 {
		t.Fatal("空子能力应被补齐")
	}
}

// 历史 Agent 没有业务线/能力时要按角色归位，已有值一律不动。
func TestSeedAgentLinesBackfillsAgentPlacement(t *testing.T) {
	data := Data{Configs: map[string]Config{
		"analyst": {ID: "analyst", Kind: "agent", Role: "analyst"},
		"coder":   {ID: "coder", Kind: "agent", Role: "coder", Group: "commerce", Category: "content"},
	}}
	SeedAgentLines(&data)
	if data.Configs["analyst"].Group != "delivery" {
		t.Fatalf("缺业务线的 Agent 应归到 delivery：%q", data.Configs["analyst"].Group)
	}
	if data.Configs["analyst"].Category != "requirement" {
		t.Fatalf("analyst 能力应归为 requirement：%q", data.Configs["analyst"].Category)
	}
	if data.Configs["coder"].Group != "commerce" || data.Configs["coder"].Category != "content" {
		t.Fatalf("已有业务线/能力不应被覆盖：%+v", data.Configs["coder"])
	}
}

// 幂等：连续调用两次不应再产生改动。
func TestSeedAgentLinesIdempotent(t *testing.T) {
	data := Data{Configs: map[string]Config{}}
	SeedAgentLines(&data)
	if SeedAgentLines(&data) {
		t.Fatal("第二次调用不应再产生改动")
	}
}
