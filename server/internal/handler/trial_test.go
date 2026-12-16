package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestTrialRunEndpointOnlyExecutesAgents 覆盖 /api/workflow-trial：
// 只跑 Agent 节点，审批与发布节点被跳过，且不写入运行中心。
func TestTrialRunEndpointOnlyExecutesAgents(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"试运行输出"}}]}`))
	}))
	defer model.Close()
	t.Setenv("OPENITER_MODEL_URL", model.URL)
	t.Setenv("OPENITER_MODEL", "trial-model")
	app := testApp(t)

	nodes := []Node{
		{ID: "understand", Name: "理解", Kind: "agent", Agent: "analyst"},
		{ID: "g1", Name: "方案评审", Kind: "approval", Needs: []string{"understand"}},
		{ID: "deploy", Name: "发布", Kind: "deploy", Needs: []string{"g1"}},
	}
	body, _ := json.Marshal(TrialRequest{Input: "导出订单 CSV", Nodes: nodes})
	req := httptest.NewRequest("POST", "/api/workflow-trial", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), userKey{}, User{Name: "tester", Space: "test", Role: "admin"}))
	rec := httptest.NewRecorder()
	app.trialRun(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("trial: %d %s", rec.Code, rec.Body.String())
	}
	var result TrialResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "completed" || len(result.Steps) != 3 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Steps[0].Status != "completed" || result.Steps[1].Status != "skipped" || result.Steps[2].Status != "skipped" {
		t.Fatalf("节点状态错误：%+v", result.Steps)
	}
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range data.Runs {
		if run.Space == "test" && run.Workflow == "" && strings.Contains(run.Intent.Title, "导出订单 CSV") {
			t.Fatal("试运行不应产生正式运行记录")
		}
	}
}

func TestTrialRunStreamsBeforeModelReturns(t *testing.T) {
	allowOutput := make(chan struct{})
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-allowOutput:
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"实时节点输出"}}]}`))
		case <-r.Context().Done():
		}
	}))
	defer model.Close()
	t.Setenv("OPENITER_MODEL_URL", model.URL)
	t.Setenv("OPENITER_MODEL", "trial-model")
	app := testApp(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), userKey{}, User{Name: "tester", Space: "test", Role: "admin"})
		app.trialRun(w, r.WithContext(ctx))
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body := `{"input":"导出订单","nodes":[{"id":"a","name":"理解","kind":"agent","agent":"analyst"},{"id":"review","name":"评审","kind":"approval","needs":["a"]}]}`
	req, err := http.NewRequestWithContext(ctx, "POST", server.URL, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/x-ndjson")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	decoder := json.NewDecoder(res.Body)
	readEvent := func(want string, value any) {
		t.Helper()
		var event struct {
			Event string          `json:"event"`
			Data  json.RawMessage `json:"data"`
		}
		if err := decoder.Decode(&event); err != nil {
			t.Fatal(err)
		}
		if event.Event != want {
			t.Fatalf("event = %s (%s), want %s", event.Event, event.Data, want)
		}
		if err := json.Unmarshal(event.Data, value); err != nil {
			t.Fatal(err)
		}
	}
	var step TrialStep
	readEvent("step", &step)
	if step.ID != "a" || step.Status != "running" {
		t.Fatalf("first step = %+v", step)
	}
	close(allowOutput)
	readEvent("step", &step)
	if step.Status != "completed" || step.Output != "实时节点输出" {
		t.Fatalf("completed step = %+v", step)
	}
	readEvent("step", &step)
	if step.ID != "review" || step.Status != "skipped" {
		t.Fatalf("skipped step = %+v", step)
	}
	var result TrialResult
	readEvent("result", &result)
	if result.Status != "completed" || len(result.Steps) != 2 {
		t.Fatalf("result = %+v", result)
	}
}

// TestTrialRunRequiresInput 验证空输入直接 400，不会白调模型。
func TestTrialRunRequiresInput(t *testing.T) {
	app := testApp(t)
	body, _ := json.Marshal(TrialRequest{Nodes: []Node{{ID: "a", Name: "A", Kind: "agent", Agent: "analyst"}}})
	req := httptest.NewRequest("POST", "/api/workflow-trial", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), userKey{}, User{Name: "tester", Space: "test", Role: "admin"}))
	rec := httptest.NewRecorder()
	app.trialRun(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d %s", rec.Code, rec.Body.String())
	}
}

// TestTrialSetsCRUD 覆盖测试集的保存、列表与删除，并验证跨空间不可见。
func TestTrialSetsCRUD(t *testing.T) {
	app := testApp(t)
	user := User{Name: "tester", Space: "test", Role: "admin"}
	save := func(payload string, actorUser User) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/workflow-trial-sets", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(context.WithValue(req.Context(), userKey{}, actorUser))
		rec := httptest.NewRecorder()
		app.saveTrialSet(rec, req)
		return rec
	}
	rec := save(`{"name":"用例 A","workflow":"openspec-requirement","input":"导出订单"}`, user)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	var saved TrialTestSet
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.ID == "" || saved.Space != "test" {
		t.Fatalf("saved: %+v", saved)
	}
	list := func(actorUser User) []TrialTestSet {
		req := httptest.NewRequest("GET", "/api/workflow-trial-sets", nil)
		req = req.WithContext(context.WithValue(req.Context(), userKey{}, actorUser))
		rec := httptest.NewRecorder()
		app.trialSets(rec, req)
		var items []TrialTestSet
		_ = json.Unmarshal(rec.Body.Bytes(), &items)
		return items
	}
	if items := list(user); len(items) == 0 {
		t.Fatal("本空间应能看到测试集")
	}
	if items := list(User{Name: "other", Space: "other-space", Role: "admin"}); len(items) != 0 {
		t.Fatalf("跨空间不应看到测试集：%+v", items)
	}
	del := httptest.NewRequest("DELETE", "/api/workflow-trial-sets/"+saved.ID, nil)
	del.SetPathValue("id", saved.ID)
	del = del.WithContext(context.WithValue(del.Context(), userKey{}, user))
	delRec := httptest.NewRecorder()
	app.deleteTrialSet(delRec, del)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", delRec.Code, delRec.Body.String())
	}
	if items := list(user); len(items) != 0 {
		t.Fatalf("删除后应为空：%+v", items)
	}
}
