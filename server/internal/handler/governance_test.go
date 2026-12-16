package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDraftPRCannotBeSelfApproved(t *testing.T) {
	app := testApp(t)
	pr := DraftPR{ID: "run-1", RunID: "run-1", Branch: "work/run-1", Status: "draft", Space: "test"}
	run := Run{ID: "run-1", Owner: "author", Space: "test"}
	_ = app.Update(func(d *Data) error { d.DraftPRs[pr.ID] = pr; d.Runs[run.ID] = run; return nil })
	request := func(user string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"decision":"reviewed"}`))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("id", "run-1")
		req = req.WithContext(context.WithValue(req.Context(), userKey{}, User{Name: user, Space: "test", Role: "admin"}))
		result := httptest.NewRecorder()
		app.manageDraft(result, req)
		return result
	}
	if response := request("author"); response.Code != http.StatusConflict {
		t.Fatalf("self approve: %d", response.Code)
	}
	if response := request("reviewer"); response.Code != http.StatusOK {
		t.Fatalf("review: %d %s", response.Code, response.Body.String())
	}
	data, _ := app.Data()
	if data.DraftPRs["run-1"].Status != "reviewed" || data.DraftPRs["run-1"].Approver != "reviewer" {
		t.Fatalf("draft: %+v", data.DraftPRs["run-1"])
	}
	if len(data.Audits) == 0 {
		t.Fatal("audit missing")
	}
}

func TestGatePolicyP0ForcesManualReview(t *testing.T) {
	app := testApp(t)
	run := Run{Intent: Intent{Priority: "P2"}}
	if app.GateAllowed(run, Step{Node: Node{ID: "g1"}}) {
		t.Fatal("P2 should skip G1")
	}
	run.Intent.Priority = "P0"
	if !app.GateAllowed(run, Step{Node: Node{ID: "g1"}}) {
		t.Fatal("P0 should require G1")
	}
}

func TestArtifactsAndDeploymentsDerived(t *testing.T) {
	app := testApp(t)
	run := Run{ID: "run-1", Space: "test", Environment: "dev", Steps: []Step{
		{Node: Node{ID: "apply", Kind: "agent"}, Status: "completed", Output: "diff"},
		{Node: Node{ID: "deploy", Kind: "deploy"}, Status: "completed", Output: "v1", Started: time.Now(), Finished: time.Now()},
	}}
	if err := app.EnsureArtifacts(run); err != nil {
		t.Fatal(err)
	}
	if err := app.EnsureDraftPR(run); err != nil {
		t.Fatal(err)
	}
	if err := app.RecordDeployment(run, run.Steps[1], "completed"); err != nil {
		t.Fatal(err)
	}
	data, _ := app.Data()
	if len(data.Artifacts) != 2 || len(data.DraftPRs) != 1 || len(data.Deployments) != 1 {
		t.Fatalf("artifacts=%d drafts=%d deployments=%d", len(data.Artifacts), len(data.DraftPRs), len(data.Deployments))
	}
	for _, artifact := range data.Artifacts {
		if artifact.Checksum == "" || artifact.Space != "test" {
			t.Fatalf("artifact: %+v", artifact)
		}
	}
}
