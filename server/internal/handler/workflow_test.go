package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"openiter/internal/service"
	"openiter/internal/store"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWorkflowPersistsImplementationAndDeployment(t *testing.T) {
	app := testApp(t)
	t.Setenv("OPENITER_MODEL_URL", "")
	run := Run{ID: "delivery-run", Space: "test", Mode: "demo", Environment: "dev", Status: "running", Steps: []Step{
		{Node: Node{ID: "apply", Name: "实施", Kind: "agent", Agent: "analyst"}, Status: "pending"},
		{Node: Node{ID: "deploy", Name: "发布", Kind: "deploy", Needs: []string{"apply"}}, Status: "pending"},
		{Node: Node{ID: "archive", Name: "归档", Kind: "archive", Needs: []string{"deploy"}}, Status: "pending"},
	}}
	if err := app.Update(func(d *Data) error { d.Runs[run.ID] = run; return nil }); err != nil {
		t.Fatal(err)
	}
	app.Advance(run.ID)
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	if data.Runs[run.ID].Status != "completed" || data.DraftPRs[run.ID].ID == "" || data.Deployments[run.ID+"|deploy"].Status != "completed" || data.Artifacts[run.ID+"|archive"].ID == "" {
		t.Fatal("run, draft PR, deployment and report should all be persisted")
	}
}

func TestWorkflowRejectsCycles(t *testing.T) {
	configs := seed().Configs
	nodes := []Node{
		{ID: "first", Name: "First", Kind: "agent", Agent: "analyst", Needs: []string{"second"}},
		{ID: "second", Name: "Second", Kind: "archive", Needs: []string{"first"}},
	}
	if err := validateNodes(nodes, configs); err == nil {
		t.Fatal("cycle accepted")
	}
}

func TestProductionDeploymentWaitsForIndependentApproval(t *testing.T) {
	data := seed()
	run := Run{Environment: "prod"}
	for _, node := range data.Workflows["openspec-requirement"].Nodes {
		run.Steps = append(run.Steps, Step{Node: node, Status: "pending"})
	}
	if err := enforceDeployment(&run, data.Configs); err != nil {
		t.Fatal(err)
	}
	for _, step := range run.Steps {
		switch step.ID {
		case "deploy":
			if !slices.Equal(step.Needs, []string{"prod-deploy"}) {
				t.Fatalf("deploy dependencies: %v", step.Needs)
			}
		case "prod-deploy":
			if step.Kind != "approval" {
				t.Fatalf("production step type: %s", step.Kind)
			}
			for _, gate := range []string{"g1", "g2", "cr", "precheck"} {
				if !slices.Contains(step.Needs, gate) {
					t.Fatalf("missing %s", gate)
				}
			}
		}
	}
}

func TestRunPausesThenResumesWithUpstreamEvidence(t *testing.T) {
	store, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/chat/completions" {
			t.Error("unexpected model request")
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Given an order, when CSV is requested, then rows are exported"}}]}`))
	}))
	defer model.Close()
	t.Setenv("OPENITER_MODEL_URL", model.URL)
	t.Setenv("OPENITER_MODEL", "test")
	app := &Handler{Service: service.New(store, map[string]User{}, false, model.Client(), context.Background())}
	run := Run{ID: "test-run", Space: "test", Owner: "author", Status: "running", Intent: Intent{Title: "Export CSV", Acceptance: "Export orders"}, Steps: []Step{
		{Node: Node{ID: "understand", Name: "理解", Kind: "agent", Agent: "analyst"}, Status: "pending"},
		{Node: Node{ID: "g1", Name: "方案评审", Kind: "approval", Needs: []string{"understand"}}, Status: "pending"},
		{Node: Node{ID: "archive", Name: "归档", Kind: "archive", Needs: []string{"g1"}}, Status: "pending"},
	}}
	if err := store.Update(func(data *Data) error { data.Runs[run.ID] = run; return nil }); err != nil {
		t.Fatal(err)
	}
	app.Advance(run.ID)
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	if waiting := data.Runs[run.ID]; waiting.Status != "waiting" || waiting.Steps[2].Status != "pending" {
		t.Fatalf("unexpected state: %+v", waiting)
	}
	decide := func(name string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"node":"g1","reason":"approved"}`))
		req.SetPathValue("id", run.ID)
		req.SetPathValue("action", "approve")
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(context.WithValue(req.Context(), userKey{}, User{Name: name, Space: "test", Role: "admin"}))
		result := httptest.NewRecorder()
		app.runAction(result, req)
		return result
	}
	if response := decide("author"); response.Code != http.StatusConflict {
		t.Fatalf("self approval: %d", response.Code)
	}
	if response := decide("reviewer"); response.Code != http.StatusOK {
		t.Fatalf("approval: %s", response.Body.String())
	}
	request := httptest.NewRequest("GET", "/", nil)
	request.SetPathValue("id", run.ID)
	request = request.WithContext(context.WithValue(request.Context(), userKey{}, User{Space: "test"}))
	events := httptest.NewRecorder()
	app.runEvents(events, request)
	lines := strings.Split(strings.TrimSpace(events.Body.String()), "\n")
	var result Run
	if err := json.Unmarshal([]byte(strings.TrimPrefix(lines[len(lines)-1], "data: ")), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "completed" || !strings.Contains(result.Steps[2].Output, "rows are exported") || !strings.Contains(result.Steps[2].Output, "reviewer") {
		t.Fatalf("report: %+v", result)
	}
}
