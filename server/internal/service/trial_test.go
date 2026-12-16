package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"openiter/internal/store"
)

// TestTrialRunsOnlyAgentNodes 验证试运行只调模型跑 Agent 节点：
// 审批 / 门禁 / 发布 / 归档一律跳过，且不产生正式运行记录与外部副作用。
func TestTrialRunsOnlyAgentNodes(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"节点输出"}}]}`))
	}))
	defer server.Close()
	t.Setenv("OPENITER_MODEL_URL", server.URL)
	t.Setenv("OPENITER_MODEL", "trial-model")

	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := New(state, nil, false, server.Client(), context.Background())
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	nodes := []Node{
		{ID: "understand", Name: "理解", Kind: "agent", Agent: "analyst"},
		{ID: "g1", Name: "方案评审", Kind: "approval", Needs: []string{"understand"}},
		{ID: "apply", Name: "实施", Kind: "agent", Agent: "analyst", Needs: []string{"g1"}},
		{ID: "deploy", Name: "发布", Kind: "deploy", Needs: []string{"apply"}},
		{ID: "archive", Name: "归档", Kind: "archive", Needs: []string{"deploy"}},
	}
	result, err := app.Trial(context.Background(), data, TrialRequest{Input: "给订单列表加筛选", Nodes: nodes}, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "completed" {
		t.Fatalf("status: %s / %s", result.Status, result.Error)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("只应调用 2 次模型（两个 Agent 节点），实际 %d", got)
	}
	statuses := make(map[string]string, len(result.Steps))
	for _, step := range result.Steps {
		statuses[step.ID] = step.Status
	}
	for _, id := range []string{"understand", "apply"} {
		if statuses[id] != "completed" {
			t.Fatalf("Agent 节点 %s 应为 completed，实际 %s", id, statuses[id])
		}
	}
	for _, id := range []string{"g1", "deploy", "archive"} {
		if statuses[id] != "skipped" {
			t.Fatalf("非 Agent 节点 %s 应为 skipped，实际 %s", id, statuses[id])
		}
	}
	// 试运行不落 Run，运行中心不该出现新记录。
	after, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Runs) != len(data.Runs) {
		t.Fatalf("试运行不应产生运行记录：%d -> %d", len(data.Runs), len(after.Runs))
	}
	if !strings.Contains(result.Output, "节点输出") {
		t.Fatalf("汇总输出缺少节点产物：%s", result.Output)
	}
}

// TestTrialRejectsUnknownDependency 验证依赖不存在的节点会在开始前报错，而不是静默跳过。
func TestTrialRejectsUnknownDependency(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := New(state, nil, false, http.DefaultClient, context.Background())
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	nodes := []Node{{ID: "apply", Name: "实施", Kind: "agent", Agent: "analyst", Needs: []string{"missing"}}}
	if _, err := app.Trial(context.Background(), data, TrialRequest{Input: "x", Nodes: nodes}, "tester"); err == nil {
		t.Fatal("依赖缺失应报错")
	}
}

// TestTrialRejectsNonModelExecutor 验证试运行不会真的去跑容器 / Playwright 执行器。
func TestTrialRejectsNonModelExecutor(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := New(state, nil, false, http.DefaultClient, context.Background())
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	nodes := []Node{{ID: "code", Name: "写代码", Kind: "agent", Agent: "coder"}}
	result, err := app.Trial(context.Background(), data, TrialRequest{Input: "x", Nodes: nodes}, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "failed" || !strings.Contains(result.Error, "OpenAI 兼容模型") {
		t.Fatalf("非模型执行器应失败并给出说明：%+v", result)
	}
}
