package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"openiter/internal/model"
)

// TestChatBoardFlowToolsPersist 是「AI 说了就要做到」的回归测试。
//
// 通过 mock 上游模型，让对话链路依次调用：
// openiter_create_issue → openiter_update_issue → openiter_comment_issue → openiter_split_issue
// 然后断言这些改动**真的落库**。此前这些工具不存在，助手只能在回复里描述，
// 用户看到的就是「AI 说改了但看板没变」。
func TestChatBoardFlowToolsPersist(t *testing.T) {
	user := User{Name: "operator", Space: "test", Role: "admin", IsSystemAdmin: true}
	var createdIssueID string

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tools    []json.RawMessage `json:"tools"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		// 没有工具列表时（例如专家流水线内部调用）直接给文本。
		if len(req.Tools) == 0 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"好的"}}]}`))
			return
		}
		var results []string
		for _, message := range req.Messages {
			if message.Role == "tool" {
				results = append(results, message.Content)
			}
		}
		var tool string
		args := map[string]any{}
		switch len(results) {
		case 0:
			tool, args = "openiter_create_issue", map[string]any{
				"title": "导出对账 CSV", "body": "按客户维度导出近 30 天对账明细", "labels": "finance",
			}
		case 1:
			// 建单结果里必须能取到 ID，否则后续步骤无从下手。
			var issue model.WorkIssue
			if json.Unmarshal([]byte(results[0]), &issue) != nil || issue.ID == "" {
				http.Error(w, "create_issue 未返回可用 ID: "+results[0], 400)
				return
			}
			createdIssueID = issue.ID
			tool, args = "openiter_update_issue", map[string]any{
				"issueId": issue.ID, "priority": "P0", "acceptance": "导出结果与财务系统对账一致",
			}
		case 2:
			if !strings.Contains(results[1], "已更新") {
				http.Error(w, "update_issue 未生效: "+results[1], 400)
				return
			}
			tool, args = "openiter_comment_issue", map[string]any{
				"issueId": createdIssueID, "content": "注意金额需要保留两位小数",
			}
		case 3:
			if !strings.Contains(results[2], "已评论") {
				http.Error(w, "comment_issue 未生效: "+results[2], 400)
				return
			}
			tool, args = "openiter_split_issue", map[string]any{
				"issueId": createdIssueID, "parts": "实现导出接口\n补对账测试用例",
			}
		case 4:
			if !strings.Contains(results[3], "2 个子任务") {
				http.Error(w, "split_issue 未生效: "+results[3], 400)
				return
			}
			tool, args = "openiter_list_inbox", map[string]any{}
		default:
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"已完成建单、改单、评论与拆解"}}]}`))
			return
		}
		encodedArgs, _ := json.Marshal(args)
		message := map[string]any{"tool_calls": []any{map[string]any{
			"id": "call-" + tool, "type": "function",
			"function": map[string]string{"name": tool, "arguments": string(encodedArgs)},
		}}}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": message}}})
	}))
	defer upstream.Close()

	app := testApp(t)
	if err := app.Update(func(d *Data) error {
		d.Assistant.ApprovalMode = "full_access"
		d.LLMProviders = []LLMProvider{{Code: "platform", BaseURL: upstream.URL, Enabled: true, APIKey: "test-key"}}
		d.LLMModels = []model.LLMModel{{Name: "platform-model", Bindings: []model.LLMBinding{{Account: "platform#0", Upstream: "platform-model"}}}}
		d.AIRouteGroups = []model.AIRouteGroup{{ID: "platform-route", Name: "platform-route", Enabled: true, Models: []string{"platform-model"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), userKey{}, user), 8*time.Second)
	defer cancel()
	body := `{"question":"建一个对账导出任务，优先级 P0，补充金额保留两位小数的要求，再拆成两步","model":"platform-route","conversationOnly":true,"platformActions":true}`
	req := httptest.NewRequest(http.MethodPost, "/api/chat/stream", strings.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.chatStream(rec, req)

	response := rec.Body.String()
	if !strings.Contains(response, `"error":false`) {
		t.Fatalf("对话链路未正常结束：%s", response)
	}
	if !strings.Contains(response, `"workIssueId":"issue-`) {
		t.Fatalf("tool_end 应带上 workIssueId 供前端跳转：%s", response)
	}

	// 核心断言：改动必须真的落在数据里。
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	if createdIssueID == "" {
		t.Fatal("没有创建任务")
	}
	issue := data.WorkIssues[createdIssueID]
	if issue.ID == "" {
		t.Fatalf("任务未落库：%s", createdIssueID)
	}
	if issue.Title != "导出对账 CSV" {
		t.Fatalf("标题不符：%q", issue.Title)
	}
	if issue.Priority != "P0" {
		t.Fatalf("update_issue 未改优先级：%q", issue.Priority)
	}
	if issue.Acceptance != "导出结果与财务系统对账一致" {
		t.Fatalf("update_issue 未改验收标准：%q", issue.Acceptance)
	}
	// 未传的 body 必须保留，不能被整体覆盖清空。
	if !strings.Contains(issue.Body, "近 30 天对账明细") {
		t.Fatalf("update_issue 误清空了描述：%q", issue.Body)
	}

	commentFound := false
	for _, comment := range data.WorkComments {
		if comment.IssueID == createdIssueID && strings.Contains(comment.Content, "两位小数") {
			commentFound = true
		}
	}
	if !commentFound {
		t.Fatal("comment_issue 未落库")
	}

	children := 0
	for _, item := range data.WorkIssues {
		if item.ParentID == createdIssueID {
			children++
		}
	}
	if children != 2 {
		t.Fatalf("split_issue 应产生 2 个子任务，got %d", children)
	}
}
