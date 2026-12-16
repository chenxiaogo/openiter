package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openiter/internal/model"
	"openiter/internal/store"
)

func TestAdvanceRunsIndependentNodesTogether(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-release:
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"branch evidence"}}]}`))
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	t.Setenv("OPENITER_MODEL_URL", server.URL)
	t.Setenv("OPENITER_GIT_ENABLED", "")
	t.Setenv("OPENITER_TB_ENABLED", "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := New(state, nil, false, server.Client(), ctx)
	run := Run{ID: "run-parallel", Status: "running", Mode: "live", Steps: []Step{
		{Node: Node{ID: "a", Kind: "agent", Agent: "analyst"}, Status: "pending"},
		{Node: Node{ID: "b", Kind: "agent", Agent: "analyst"}, Status: "pending"},
		{Node: Node{ID: "optional", Kind: "agent", Needs: []string{"a"}}, Status: "skipped"},
		{Node: Node{ID: "review", Kind: "approval", Needs: []string{"optional", "b"}}, Status: "pending"},
	}}
	if err := app.Update(func(d *Data) error { d.Runs[run.ID] = run; return nil }); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { app.Advance(run.ID); close(done) }()
	defer func() {
		cancel()
		<-done
	}()
	deadline := time.After(3 * time.Second)
	for range 2 {
		select {
		case <-started:
		case <-deadline:
			t.Fatal("two independent model calls did not start together")
		}
	}
	data, _ := app.Data()
	if got := data.Runs[run.ID]; got.Steps[2].Status != "skipped" || got.Steps[3].Status != "pending" {
		t.Fatalf("approval released before evidence: %+v", got.Steps)
	}
	close(release)
	<-done
	data, _ = app.Data()
	if got := data.Runs[run.ID]; got.Status != "waiting" || got.Steps[0].Status != "completed" || got.Steps[1].Status != "completed" {
		t.Fatalf("approval did not follow both branches: %+v", got)
	}
}

func TestFrameworkRunnerRequiresNamedArtifact(t *testing.T) {
	t.Chdir(t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request RunnerRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		artifacts := map[string]string{}
		switch request.Command {
		case "/speckit.specify":
			artifacts["spec.md"] = "# Feature specification"
		case "/speckit.implement":
			artifacts["tasks.md"] = "- [ ] Remaining task"
		case "grill-me":
			artifacts["retrospective.md"] = "# Retrospective"
		}
		_ = json.NewEncoder(w).Encode(RunnerResponse{OK: true, Output: "runner finished", Artifacts: artifacts})
	}))
	defer server.Close()
	t.Setenv("OPENITER_ENDPOINT_SPECKIT", server.URL)
	t.Setenv("OPENITER_ENDPOINT_GRILL_ME", server.URL)
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := New(state, nil, false, server.Client(), context.Background())
	data, _ := app.Data()
	run := Run{ID: "run-framework", Mode: "live"}
	for _, tc := range []struct{ command, want string }{{"/speckit.specify", "# Feature specification"}, {"grill-me", "# Retrospective"}} {
		step := Step{Node: Node{ID: "stage", Kind: "agent", Agent: "analyst", Command: tc.command}}
		output, err := app.Execute(run, step, data.Configs)
		if err != nil || !strings.Contains(output, tc.want) {
			t.Fatalf("%s: %s %v", tc.command, output, err)
		}
	}
	step := Step{Node: Node{ID: "implement", Kind: "agent", Agent: "coder", Command: "/speckit.implement"}}
	if _, err := app.Execute(run, step, data.Configs); err == nil || !strings.Contains(err.Error(), "未完成") {
		t.Fatalf("unfinished implementation was accepted: %v", err)
	}
}

func TestExecutePassesOnlyEnabledBoundSkillsToHTTPRunner(t *testing.T) {
	t.Chdir(t.TempDir())
	runner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Settings struct{ Agent Config }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		const expected = "Base prompt\n\n## 技能：Review\nReview the code"
		if request.Settings.Agent.Prompt != expected {
			t.Errorf("runner prompt = %q", request.Settings.Agent.Prompt)
		}
		_, _ = w.Write([]byte(`{"ok":true,"output":"review complete"}`))
	}))
	defer runner.Close()
	t.Setenv("OPENITER_ENDPOINT_SKILL_TEST", runner.URL)
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(state, map[string]User{}, false, runner.Client(), context.Background())
	if err := svc.Update(func(data *Data) error {
		data.Assistant.Skills = []model.AssistantSkill{
			{ID: "review", Name: "Review", Content: "Review the code", Enabled: true},
			{ID: "disabled", Name: "Disabled", Content: "Disabled content"},
			{ID: "unbound", Name: "Unbound", Content: "Unbound content", Enabled: true},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	configs := map[string]Config{
		"reviewer": {Kind: "agent", Prompt: "Base prompt", Executor: "remote", SkillIDs: []string{"review", "disabled"}},
		"remote":   {Kind: "executor", Role: "container", Endpoint: "OPENITER_ENDPOINT_SKILL_TEST"},
	}
	step := Step{Node: Node{ID: "review", Kind: "agent", Agent: "reviewer"}}
	output, err := svc.Execute(Run{ID: "review-run", Mode: "live"}, step, configs)
	if err != nil || output != "review complete" {
		t.Fatalf("output = %q, error = %v", output, err)
	}
}
