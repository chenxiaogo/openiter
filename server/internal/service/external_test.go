package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openiter/internal/model"
)

func TestTBPollImportsMockDefectIdempotently(t *testing.T) {
	app := newTriggerTestApp(t)
	mockTB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if request["action"] != "list" {
			http.Error(w, "unexpected action", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{
			"id": "BUG-42", "title": "导出 CSV 返回 500", "description": "空列表时触发 panic",
			"reproduction": "打开导出页并提交空筛选", "acceptance": "空列表应返回空 CSV", "priority": "P1",
		}}})
	}))
	defer mockTB.Close()
	app.Client = mockTB.Client()

	t.Setenv("OPENITER_TB_ENABLED", "1")
	t.Setenv("OPENITER_TB_INTEGRATION", "test-tb")
	t.Setenv("OPENITER_TB_ENDPOINT", mockTB.URL)
	if err := app.Update(func(data *Data) error {
		data.Configs["test-tb"] = model.Config{ID: "test-tb", Kind: "integration", Endpoint: "OPENITER_TB_ENDPOINT"}
		data.EventRules["test-tb-rule"] = model.EventRule{
			ID: "test-tb-rule", Name: "模拟 TB 缺陷", Source: "TB", Type: "bug", Owner: "alice",
			Priority: "P2", Enabled: true, Space: "测试空间",
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	app.TBPoll()
	app.TBPoll()
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.WorkIssues) != 1 {
		t.Fatalf("重复轮询应只创建一个看板任务，got %d", len(data.WorkIssues))
	}
	var issue model.WorkIssue
	for _, item := range data.WorkIssues {
		issue = item
	}
	if issue.Title != "导出 CSV 返回 500" || issue.State != model.IssueBacklog || !issue.Triage || issue.Priority != "P1" {
		t.Fatalf("TB 缺陷字段或初始状态不正确：%+v", issue)
	}
	if !strings.Contains(issue.Body, "空列表应返回空 CSV") || !strings.Contains(issue.Body, "打开导出页并提交空筛选") {
		t.Fatalf("验收标准或复现步骤未保留：%s", issue.Body)
	}
	if !SlicesContains(issue.Labels, "TB") || !SlicesContains(issue.Labels, "tb:BUG-42") {
		t.Fatalf("缺少来源标签：%v", issue.Labels)
	}
	if data.WorkIssueDedupe["TB|test-tb-rule|BUG-42"] != issue.ID {
		t.Fatalf("TB 外部 ID 未建立去重映射：%v", data.WorkIssueDedupe)
	}
}
