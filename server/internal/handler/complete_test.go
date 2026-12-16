package handler

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHealthzWithoutSession(t *testing.T) {
	app := testApp(t)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	result := httptest.NewRecorder()
	app.Routes().ServeHTTP(result, req)

	if result.Code != http.StatusOK {
		t.Fatalf("GET /healthz returned %d: %s", result.Code, result.Body.String())
	}
	if got := result.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want JSON", got)
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(result.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "ok" {
		t.Fatalf("status = %q, want ok", body.Status)
	}
}

func TestLocalExecutorRunsCommand(t *testing.T) {
	executor := &LocalExecutor{WorkDir: t.TempDir(), MaxDuration: 5 * time.Second}
	result := executor.Execute(context.Background(), RunnerRequest{Command: "echo hello-openiter"})
	if !result.OK || !strings.Contains(result.Output, "hello-openiter") {
		t.Fatalf("result: %+v", result)
	}
	bad := executor.Execute(context.Background(), RunnerRequest{Command: "rm -rf /"})
	if bad.OK {
		t.Fatal("unsafe command allowed")
	}
}

func TestMCPStreamAndMessages(t *testing.T) {
	app := testApp(t)
	payload := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	req := httptest.NewRequest("POST", "/", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), userKey{}, User{Name: "u", Space: "test", Role: "member"}))
	result := httptest.NewRecorder()
	app.mcpStream(result, req)
	if result.Code != http.StatusOK || !strings.Contains(result.Body.String(), "tools") {
		t.Fatalf("stream: %d %s", result.Code, result.Body.String())
	}
}

func TestFeishuCallbackIdempotent(t *testing.T) {
	app := testApp(t)
	app.Users["feishu-user"] = User{Name: "feishu-user", Password: "test-password", Role: "admin", Space: "test"}
	t.Setenv("OPENITER_FEISHU_SECRET", "feishu-test-secret")
	run := Run{ID: "run-1", Space: "test", Owner: "author", Status: "waiting", Steps: []Step{
		{Node: Node{ID: "g1", Name: "方案评审", Kind: "approval"}, Status: "waiting"},
		{Node: Node{ID: "archive", Kind: "archive", Needs: []string{"g1"}}, Status: "pending"},
	}}
	if err := app.Update(func(d *Data) error { d.Runs[run.ID] = run; return nil }); err != nil {
		t.Fatal(err)
	}
	body := `{"runId":"run-1","node":"g1","decision":"reject","operator":"feishu-user"}`
	const timestamp = "1234"
	const nonce = "test-nonce"
	mac := hmac.New(sha256.New, []byte(timestamp+"\n"+nonce+"\nfeishu-test-secret"))
	_, _ = mac.Write([]byte(body))
	signature := hex.EncodeToString(mac.Sum(nil))
	call := func(sign string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/public/feishu/callback", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Lark-Request-Timestamp", timestamp)
		req.Header.Set("X-Lark-Request-Nonce", nonce)
		req.Header.Set("X-Lark-Signature", sign)
		result := httptest.NewRecorder()
		app.Routes().ServeHTTP(result, req)
		return result
	}
	if result := call(""); result.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned callback: %s", result.Body.String())
	}
	for range 2 {
		if result := call(signature); result.Code != http.StatusOK {
			t.Fatalf("signed callback: %s", result.Body.String())
		}
	}
	data, _ := app.Data()
	if got := data.Runs[run.ID]; got.Status != "rejected" || len(got.Decisions) != 1 {
		t.Fatalf("unexpected decision state: %+v", got)
	}
	req := httptest.NewRequest("GET", "/api/runs/"+run.ID+"/report", nil)
	req.SetBasicAuth("feishu-user", "test-password")
	report := httptest.NewRecorder()
	app.Routes().ServeHTTP(report, req)
	if report.Code != http.StatusOK || !strings.Contains(report.Body.String(), "卡片打回") {
		t.Fatalf("rejection report: %d %s", report.Code, report.Body.String())
	}
}

func TestRerunFromNodeResetsDownstream(t *testing.T) {
	app := testApp(t)
	run := Run{ID: "run-1", Space: "test", Owner: "author", Status: "failed", Steps: []Step{
		{Node: Node{ID: "first", Kind: "agent"}, Status: "completed", Output: "done"},
		{Node: Node{ID: "third", Kind: "archive", Needs: []string{"second"}}, Status: "completed", Output: "stale"},
		{Node: Node{ID: "second", Kind: "agent", Needs: []string{"first"}}, Status: "failed", Attempts: 2, Error: "bad"},
		{Node: Node{ID: "independent", Kind: "agent"}, Status: "completed", Output: "preserved"},
	}}
	_ = app.Update(func(d *Data) error { d.Runs[run.ID] = run; return nil })
	req := httptest.NewRequest("POST", "/", strings.NewReader(`{"node":"second","reason":"baseline_change"}`))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("id", "run-1")
	req = req.WithContext(context.WithValue(req.Context(), userKey{}, User{Name: "author", Space: "test", Role: "member"}))
	result := httptest.NewRecorder()
	app.rerunFromNode(result, req)
	if result.Code != http.StatusOK {
		t.Fatalf("rerun: %s", result.Body.String())
	}
	var updated Run
	if err := json.Unmarshal(result.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Steps[0].Output != "done" || updated.Steps[3].Output != "preserved" {
		t.Fatal("upstream or independent branch reset")
	}
	if updated.Steps[1].Status != "pending" || updated.Steps[1].Output != "" || updated.Steps[2].Attempts != 0 {
		t.Fatalf("unexpected reset: %+v", updated.Steps)
	}
	data, _ := app.Data()
	if len(data.Reruns) == 0 {
		t.Fatal("rerun record missing")
	}
}

func TestRolePermissions(t *testing.T) {
	app := testApp(t)
	user := User{Name: "dev", Space: "test", Role: "member"}
	if !app.HasPermission(user, "work:create") {
		t.Fatal("developer cannot create")
	}
	if app.HasPermission(user, "environment:edit") {
		t.Fatal("developer can edit environment")
	}
	admin := User{Name: "admin", Space: "test", Role: "admin"}
	if !app.HasPermission(admin, "environment:edit") {
		t.Fatal("admin cannot edit environment")
	}
}

func TestEvidenceAndUsage(t *testing.T) {
	app := testApp(t)
	run := Run{ID: "run-1", Space: "test", Steps: []Step{{Node: Node{ID: "a", Kind: "agent"}, Status: "completed", Output: "spec content"}}}
	app.CollectEvidences(run)
	app.RecordUsage("test", "run-1", 10, 100)
	data, _ := app.Data()
	if len(data.Evidences) == 0 || !strings.Contains(data.Evidences["run-1|evidence"].Content, "spec content") {
		t.Fatal("evidence missing")
	}
	if len(data.Usage) == 0 || data.Quotas["test"].UsedMinutes != 10 {
		t.Fatalf("usage: %+v", data.Quotas["test"])
	}
}

func TestLocalRunnerEndpoint(t *testing.T) {
	t.Setenv("OPENITER_RUNNER_WORKDIR", filepath.Join(t.TempDir(), "runner"))
	t.Setenv("OPENITER_RUNNER_ALLOWLIST", "echo")
	app := testApp(t)
	payload := `{"runId":"r1","nodeId":"n1","command":"echo endpoint-ok","workspace":""}`
	req := httptest.NewRequest("POST", "/", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	result := httptest.NewRecorder()
	app.localRunnerHandler(result, req)
	if result.Code != http.StatusOK {
		t.Fatalf("status: %d %s", result.Code, result.Body.String())
	}
	var response RunnerResponse
	_ = json.Unmarshal(result.Body.Bytes(), &response)
	if !response.OK || !strings.Contains(response.Output, "endpoint-ok") {
		t.Fatalf("response: %+v", response)
	}
}

func init() { _ = os.Getenv }
