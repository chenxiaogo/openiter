package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openiter/internal/service"
	"openiter/internal/store"
)

// TestApprovalHistorySurvivesBootstrap 锁住「审批记录」的数据契约：
// 审批写入的 Decision 必须能在下一次 bootstrap 下发的 run 里读到，
// 否则收件箱的「审批记录」页会永远显示「暂无审批记录」。
func TestApprovalHistorySurvivesBootstrap(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := &Handler{Service: service.New(state, map[string]User{}, true, &http.Client{}, context.Background())}
	now := time.Now().UTC()
	if err := state.Update(func(d *Data) error {
		d.Runs["run-history"] = Run{
			ID: "run-history", Workflow: "demo", Owner: "someone-else",
			Space: "OpenIter 平台团队", Status: "waiting", Mode: "live",
			Intent:  Intent{Title: "审批历史测试"},
			Steps:   []Step{{Node: Node{ID: "gate-1", Name: "评审"}, Status: "waiting"}},
			Created: now, Updated: now,
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	router := app.Routes()
	call := func(method, path, body string, target any) int {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-Demo-Role", "platform_admin")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code < 300 && target != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), target); err != nil {
				t.Fatalf("%s %s 响应无法解析：%v", method, path, err)
			}
		}
		return rec.Code
	}
	if code := call(http.MethodPost, "/api/runs/run-history/approve", `{"node":"gate-1","reason":"符合预期"}`, nil); code != http.StatusOK {
		t.Fatalf("审批 = %d", code)
	}
	var boot struct {
		Runs map[string]Run `json:"runs"`
	}
	if code := call(http.MethodGet, "/api/bootstrap", "", &boot); code != http.StatusOK {
		t.Fatalf("bootstrap = %d", code)
	}
	run, ok := boot.Runs["run-history"]
	if !ok {
		t.Fatal("bootstrap 未下发该运行")
	}
	if len(run.Decisions) != 1 {
		t.Fatalf("审批记录应随 bootstrap 下发 1 条，got %d", len(run.Decisions))
	}
	decision := run.Decisions[0]
	if decision.Node != "gate-1" || !decision.Approved || decision.Actor == "" || decision.At.IsZero() {
		t.Fatalf("审批记录字段不完整：%+v", decision)
	}
}
