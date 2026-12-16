package model

import (
	"strings"
	"testing"
)

// 内置执行蓝图收敛为三条主线：功能交付、缺陷修复、自动化测试。
func TestSeedBlueprintCatalog(t *testing.T) {
	data := Seed()
	data.Normalize()
	want := map[string]string{
		"openspec-requirement": "requirement",
		"openspec-bug":         "bug",
		"automation-test":      "test",
	}
	for id, kind := range want {
		flow, exists := data.Workflows[id]
		if !exists {
			t.Fatalf("缺少内置蓝图 %s", id)
		}
		if flow.Type != kind {
			t.Fatalf("蓝图 %s 类型 = %s，期望 %s", id, flow.Type, kind)
		}
	}
	if len(data.Workflows) != len(want) {
		ids := make([]string, 0, len(data.Workflows))
		for id := range data.Workflows {
			ids = append(ids, id)
		}
		t.Fatalf("内置蓝图应只有 %d 条，实际 %d：%v", len(want), len(data.Workflows), ids)
	}
}

// 老状态文件按「框架×需求/缺陷」批量生成的蓝图应在加载时收敛为三条内置蓝图，
// 引用被清理蓝图的事件规则按类型回接，内置模板回接到保留蓝图。
func TestNormalizeConvergesLegacyBlueprints(t *testing.T) {
	data := Seed()
	legacy := []string{
		"local-development-requirement", "local-development-bug",
		"spec-kit-requirement", "spec-kit-bug",
		"grill-me-requirement", "grill-me-bug",
	}
	for _, id := range legacy {
		framework, kind := id, ""
		switch {
		case strings.HasSuffix(id, "-requirement"):
			framework, kind = strings.TrimSuffix(id, "-requirement"), "requirement"
		default:
			framework, kind = strings.TrimSuffix(id, "-bug"), "bug"
		}
		data.Workflows[id] = Workflow{ID: id, Name: "旧蓝图", Framework: framework, Type: kind, Enabled: true}
	}
	data.EventRules["tb-bug"] = EventRule{ID: "tb-bug", WorkflowID: "spec-kit-bug", Type: "bug", Enabled: true}
	data.Templates = map[string]Template{"api-regression": {ID: "api-regression", Name: "接口回归", WorkflowID: "spec-kit-requirement"}}
	data.Normalize()
	for _, id := range legacy {
		if _, exists := data.Workflows[id]; exists {
			t.Fatalf("旧生成蓝图 %s 未被清理", id)
		}
	}
	for _, id := range []string{"openspec-requirement", "openspec-bug", "automation-test"} {
		if _, exists := data.Workflows[id]; !exists {
			t.Fatalf("内置蓝图 %s 缺失", id)
		}
	}
	if rule := data.EventRules["tb-bug"]; rule.WorkflowID != "openspec-bug" {
		t.Fatalf("事件规则未回接，WorkflowID = %s", rule.WorkflowID)
	}
	if template := data.Templates["api-regression"]; template.WorkflowID != "automation-test" {
		t.Fatalf("模板未回接，WorkflowID = %s", template.WorkflowID)
	}
}

func TestNormalizeAddsArchitectureToExistingFeatureDelivery(t *testing.T) {
	data := Seed()
	data.BlueprintVersion = 2
	delete(data.Configs, "architect")
	flow := data.Workflows[FeatureDeliveryWorkflow]
	flow.Nodes = []Node{
		{ID: "understand", Kind: "agent", Agent: "analyst"},
		{ID: "propose", Kind: "agent", Agent: "analyst", Command: "/opsx:propose", Needs: []string{"understand"}},
		{ID: "g1", Kind: "approval", Needs: []string{"propose"}},
	}
	data.Workflows[flow.ID] = flow
	data.Templates = map[string]Template{"requirement-kit": {ID: "requirement-kit", WorkflowID: flow.ID, Nodes: flow.Nodes}}
	data.Normalize()
	data.Normalize()
	for _, nodes := range [][]Node{data.Workflows[flow.ID].Nodes, data.Templates["requirement-kit"].Nodes} {
		if len(nodes) != 4 || nodes[1].Agent != "architect" || strings.Join(nodes[1].Needs, ",") != "understand" || strings.Join(nodes[2].Needs, ",") != "architecture" || strings.Join(nodes[3].Needs, ",") != "propose" {
			t.Fatalf("业务和架构交接节点或依赖不正确：%+v", nodes)
		}
	}
	if agent := data.Configs["architect"]; agent.Kind != "agent" || agent.Executor != "model" {
		t.Fatalf("缺少技术架构师配置：%+v", agent)
	}
}

// 收敛完成后用户删除内置蓝图，不应被 Normalize 重新加回来。
func TestNormalizeDoesNotResurrectDeletedBlueprints(t *testing.T) {
	data := Seed()
	data.Normalize()
	delete(data.Workflows, "automation-test")
	data.Normalize()
	if _, exists := data.Workflows["automation-test"]; exists {
		t.Fatal("用户删除的内置蓝图不应被加回来")
	}
}
