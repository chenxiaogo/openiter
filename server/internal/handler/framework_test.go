package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 框架注册 → 工作流同步：改完阶段后应能一键重建需求/缺陷工作流。
func TestRebuildFrameworkWorkflows(t *testing.T) {
	app := testApp(t)
	var frameworkID string
	if err := app.Update(func(d *Data) error {
		d.Configs["demo-fw"] = Config{
			ID: "demo-fw", Name: "Demo 框架", Kind: "framework",
			Stages: []Node{
				{ID: "explore", Name: "探索", Kind: "agent", Agent: "analyst", Command: "demo explore"},
				{ID: "apply", Name: "实现", Kind: "agent", Agent: "coder", Command: "demo apply"},
			},
		}
		delete(d.Workflows, "demo-fw-requirement")
		delete(d.Workflows, "demo-fw-bug")
		frameworkID = "demo-fw"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/frameworks/"+frameworkID+"/workflows", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("id", frameworkID)
		req = req.WithContext(context.WithValue(req.Context(), userKey{}, User{Name: "admin", Role: "admin", Space: "test"}))
		result := httptest.NewRecorder()
		app.rebuildFrameworkWorkflows(result, req)
		return result
	}
	response := post(`{"overwrite":true}`)
	if response.Code != http.StatusOK {
		t.Fatalf("同步失败：%d %s", response.Code, response.Body.String())
	}
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	flow, exists := data.Workflows["demo-fw-requirement"]
	if !exists {
		t.Fatal("应生成需求工作流")
	}
	// 框架阶段要进入工作流，且自动补上评审/门禁/归档等公共尾巴。
	var names []string
	for _, node := range flow.Nodes {
		names = append(names, node.ID)
	}
	joined := strings.Join(names, ",")
	for _, want := range []string{"explore", "apply", "g1", "precheck", "archive"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("工作流缺少节点 %s：%s", want, joined)
		}
	}
	// 只重建单个类型，另一条保持不变。
	before := len(data.Workflows["demo-fw-bug"].Nodes)
	if response := post(`{"kind":"bug"}`); response.Code != http.StatusOK {
		t.Fatalf("单类型同步失败：%d %s", response.Code, response.Body.String())
	}
	data, _ = app.Data()
	if len(data.Workflows["demo-fw-bug"].Nodes) != before {
		t.Fatal("另一类型工作流节点数不应变化")
	}
	// 非框架配置应被拒绝。
	if response := post(`{"kind":"invalid"}`); response.Code != http.StatusBadRequest {
		t.Fatalf("非法类型应返回 400：%d", response.Code)
	}
}

func TestRebuildFrameworkWorkflowsRejectsUnknownFramework(t *testing.T) {
	app := testApp(t)
	req := httptest.NewRequest(http.MethodPost, "/api/frameworks/missing/workflows", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("id", "missing")
	req = req.WithContext(context.WithValue(req.Context(), userKey{}, User{Name: "admin", Role: "admin", Space: "test"}))
	result := httptest.NewRecorder()
	app.rebuildFrameworkWorkflows(result, req)
	if result.Code != http.StatusBadRequest {
		t.Fatalf("不存在的框架应返回 400：%d %s", result.Code, result.Body.String())
	}
}
