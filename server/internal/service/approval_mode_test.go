package service

import (
	"context"
	"path/filepath"
	"testing"

	"openiter/internal/store"
)

// newApprovalTestService 构造只依赖本地状态的服务实例。
func newApprovalTestService(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return &Service{Store: st, Shutdown: context.Background()}
}

// 全权执行模式下审批节点自动放行，运行应直接推进到完成。
func TestAdvanceSkipsApprovalInFullAccess(t *testing.T) {
	app := newApprovalTestService(t)
	run := Run{
		ID: "run-full", Space: "test", Mode: "demo", Environment: "dev", Status: "running",
		ApprovalMode: "full_access",
		Steps: []Step{
			{Node: Node{ID: "g1", Name: "G1 方案评审", Kind: "approval"}, Status: "pending"},
			{Node: Node{ID: "archive", Name: "归档", Kind: "archive", Needs: []string{"g1"}}, Status: "pending"},
		},
	}
	if err := app.Update(func(d *Data) error { d.Runs[run.ID] = run; return nil }); err != nil {
		t.Fatal(err)
	}
	app.Advance(run.ID)
	stored := app.runOf(t, run.ID)
	if stored.Status != "completed" {
		t.Fatalf("status = %q, want completed", stored.Status)
	}
	for _, step := range stored.Steps {
		if step.ID == "g1" && step.Status != "skipped" {
			t.Fatalf("g1 status = %q, want skipped", step.Status)
		}
	}
}

// 逐步审批模式下审批节点必须停下来等人，不能被自动放行。
func TestAdvanceWaitsApprovalInManual(t *testing.T) {
	app := newApprovalTestService(t)
	run := Run{
		ID: "run-manual", Space: "test", Mode: "demo", Environment: "dev", Status: "running",
		ApprovalMode: "manual",
		Steps: []Step{
			{Node: Node{ID: "g1", Name: "G1 方案评审", Kind: "approval"}, Status: "pending"},
			{Node: Node{ID: "archive", Name: "归档", Kind: "archive", Needs: []string{"g1"}}, Status: "pending"},
		},
	}
	if err := app.Update(func(d *Data) error { d.Runs[run.ID] = run; return nil }); err != nil {
		t.Fatal(err)
	}
	app.Advance(run.ID)
	stored := app.runOf(t, run.ID)
	if stored.Status != "waiting" {
		t.Fatalf("status = %q, want waiting", stored.Status)
	}
}

// 生产发布二次审批是全权执行也跳不过的红线。
func TestIsProdApprovalAlwaysRequired(t *testing.T) {
	prod := Run{Environment: "prod", ApprovalMode: "full_access"}
	if !isProdApproval(prod, Step{Node: Node{ID: "prod-deploy", Kind: "approval"}}) {
		t.Fatal("prod approval should not be skippable")
	}
	// 非生产环境、或非 prod- 前缀的审批点，全权执行下可以放行。
	if isProdApproval(prod, Step{Node: Node{ID: "g1", Kind: "approval"}}) {
		t.Fatal("g1 in prod should be skippable")
	}
	dev := Run{Environment: "dev", ApprovalMode: "full_access"}
	if isProdApproval(dev, Step{Node: Node{ID: "prod-deploy", Kind: "approval"}}) {
		t.Fatal("dev approval should be skippable")
	}
}

// runOf 读取最新运行快照。
func (a *Service) runOf(t *testing.T, id string) Run {
	t.Helper()
	data, err := a.Data()
	if err != nil {
		t.Fatal(err)
	}
	return data.Runs[id]
}
