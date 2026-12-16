package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"openiter/internal/store"
)

func TestDeliveryAdapterContracts(t *testing.T) {
	const testSecret = "fixture-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		switch r.URL.Path {
		case "/git":
			if payload["action"] != "create_mr" || payload["draft"] != true || payload["sourceBranch"] != "work/run-delivery" {
				t.Errorf("git payload: %+v", payload)
			}
			_, _ = w.Write([]byte(`{"id":"1","url":"https://git.example.test/mr/1"}`))
		case "/tb":
			if payload["action"] != "write_back" || payload["dryRun"] != true || payload["source"] != "TB-88" {
				t.Errorf("TB payload: %+v", payload)
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/jenkins":
			if payload["action"] != "rollback" || payload["job"] != "rollback-test" {
				t.Errorf("Jenkins payload: %+v", payload)
			}
			_, _ = w.Write([]byte(`{"ok":true,"version":"previous"}`))
		case "/dingtalk":
			query := r.URL.Query()
			if query.Get("sign") != DingtalkSign(testSecret, query.Get("timestamp")) || r.Header.Get("Authorization") != "" {
				t.Error("DingTalk signing or headers invalid")
			}
			_, _ = w.Write([]byte(`{"errcode":310000}`))
		case "/feishu":
			timestamp, _ := payload["timestamp"].(string)
			mac := hmac.New(sha256.New, []byte(timestamp+"\n"+testSecret))
			card, _ := json.Marshal(payload["card"])
			if timestamp == "" || payload["sign"] != base64.StdEncoding.EncodeToString(mac.Sum(nil)) || r.Header.Get("Authorization") != "" || !strings.Contains(string(card), "?run=run-delivery#approvals") {
				t.Error("Feishu signing, headers or approval link invalid")
			}
			_, _ = w.Write([]byte(`{"code":0}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	for _, kind := range []string{"GIT", "TB", "JENKINS"} {
		t.Setenv("OPENITER_"+kind+"_ENABLED", "1")
		t.Setenv("OPENITER_"+kind+"_INTEGRATION", strings.ToLower(kind))
		t.Setenv("OPENITER_ENDPOINT_"+kind, server.URL+"/"+strings.ToLower(kind))
	}
	t.Setenv("OPENITER_TEST_FEISHU", server.URL+"/feishu")
	t.Setenv("OPENITER_TEST_DINGTALK", server.URL+"/dingtalk")
	t.Setenv("OPENITER_TEST_CHANNEL_SECRET", testSecret)
	t.Setenv("OPENITER_PUBLIC_URL", "https://openiter.example.test")
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := New(state, nil, false, server.Client(), context.Background())
	run := Run{ID: "run-delivery", Environment: "test", Space: "test", Intent: Intent{Title: "delivery fixture"}}
	if err := app.Update(func(d *Data) error {
		d.Runs[run.ID] = run
		d.Configs["git"] = Config{ID: "git", Kind: "integration", Endpoint: "OPENITER_ENDPOINT_GIT"}
		d.Configs["tb"] = Config{ID: "tb", Kind: "integration", Endpoint: "OPENITER_ENDPOINT_TB"}
		env := d.Configs["test"]
		env.RollbackJob = "rollback-test"
		d.Configs["test"] = env
		d.Events["fixture"] = EventRecord{ID: "TB-88", RunID: run.ID, Source: "TB"}
		d.Channels = map[string]Channel{
			"dingtalk": {ID: "dingtalk", Name: "DingTalk", Type: "dingtalk", URLRef: "OPENITER_TEST_DINGTALK", SecretRef: "OPENITER_TEST_CHANNEL_SECRET", Enabled: true, Events: []string{"approval"}},
			"feishu":   {ID: "feishu", Name: "Feishu", Type: "feishu", URLRef: "OPENITER_TEST_FEISHU", SecretRef: "OPENITER_TEST_CHANNEL_SECRET", Enabled: true, Events: []string{"approval"}},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if mr, err := app.CreateMergeRequest(run); err != nil || mr.Status != "draft" {
		t.Fatalf("create draft MR: %+v %v", mr, err)
	}
	if err := app.TBWriteBack(run, "归档", true); err != nil {
		t.Fatal(err)
	}
	if version, err := app.RollbackExecute(run); err != nil || version != "previous" {
		t.Fatalf("rollback: %s %v", version, err)
	}
	app.PushApproval(run, Step{Node: Node{ID: "g1"}})
	data, _ := app.Data()
	for _, item := range data.Logs {
		if item.Source == "notification" && strings.Contains(item.Message, "310000") {
			return
		}
	}
	t.Fatal("DingTalk rejection in a 200 response was not recorded")
}
