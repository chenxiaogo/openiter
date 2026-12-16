package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"openiter/internal/model"
	"openiter/internal/service"
	"openiter/internal/store"
)

// TestWorkPulseSummaryAndEvents 覆盖侧栏角标的数据源：
//  1. /api/work/pulse 返回的审批数必须与「非发起人 + 有权限」口径一致
//  2. 数据写入后版本号推进，SSE 连接能收到新的摘要
//
// 这是「侧栏数字不动」的回归测试：如果 pulse 没挂到 Update 上，
// 第二段断言（版本号变化）会失败。
func TestWorkPulseSummaryAndEvents(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(state, map[string]User{}, true, &http.Client{}, context.Background())
	app := &Handler{Service: svc}
	router := app.Routes()

	get := func(path, demoRole string, target any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Demo-Role", demoRole)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code >= 300 {
			t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body.String())
		}
		if target != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), target); err != nil {
				t.Fatalf("GET %s 响应无法解析：%v", path, err)
			}
		}
	}

	// 造一条停在审批节点的运行：发起人是 demo-member，审批人 demo-orgadmin。
	err = svc.Update(func(d *model.Data) error {
		d.Runs["run-pulse"] = model.Run{
			ID: "run-pulse", Workflow: "flow", Owner: "demo-member", Space: "OpenIter 平台团队",
			OrgID: "org-openiter", Status: "waiting", Mode: "live",
			Intent: model.Intent{Title: "补登录审计"},
			Steps: []model.Step{
				{Node: model.Node{ID: "review", Name: "人工审批", Kind: "approval"}, Status: "waiting"},
			},
		}
		d.WorkIssues["issue-pulse"] = model.WorkIssue{
			ID: "issue-pulse", Title: "补登录审计", State: model.IssueReview,
			Owner: "demo-member", Space: "OpenIter 平台团队", OrgID: "org-openiter",
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var admin service.WorkPulse
	get("/api/work/pulse", "enterprise_admin", &admin)
	if admin.PendingApprovals != 1 {
		t.Fatalf("客户管理员应看到 1 条待审批，got %d", admin.PendingApprovals)
	}
	if admin.Issues[model.IssueReview] != 1 {
		t.Fatalf("待评审任务数应为 1，got %+v", admin.Issues)
	}
	if admin.Version == 0 {
		t.Fatal("版本号应由 Update 推进")
	}

	// 发起人自己不该看到「待我审批」：与前端 canApproveStep 的口径一致。
	var member service.WorkPulse
	get("/api/work/pulse", "enterprise_member", &member)
	if member.PendingApprovals != 0 {
		t.Fatalf("发起人不应看到自己的待审批，got %d", member.PendingApprovals)
	}

	// 再写一次：版本号必须继续推进，SSE 才会唤醒前端刷新。
	before := svc.PulseVersion()
	changes, unsubscribe := svc.SubscribePulse()
	defer unsubscribe()
	if err = svc.Update(func(d *model.Data) error {
		issue := d.WorkIssues["issue-pulse"]
		issue.State = model.IssueDone
		d.WorkIssues["issue-pulse"] = issue
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if svc.PulseVersion() <= before {
		t.Fatalf("写入后版本号应推进：before=%d after=%d", before, svc.PulseVersion())
	}
	// Notify 合并 120ms 内的写入，等一小会儿再读通道。
	select {
	case version := <-changes:
		if version == 0 {
			t.Fatal("推送的版本号不应为 0")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("订阅通道应收到变更信号")
	}
}
