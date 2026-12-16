package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"openiter/internal/model"
)

func TestSQLitePersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(d *Data) error {
		d.Configs["sqlite-marker"] = model.Config{ID: "sqlite-marker", Name: "written"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "state.db")); err != nil {
		t.Fatalf("应生成 SQLite 数据文件：%v", err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := reopened.SnapshotData()
	if err != nil {
		t.Fatal(err)
	}
	if data.Configs["sqlite-marker"].Name != "written" {
		t.Fatalf("重启后写入丢失：%+v", data.Configs["sqlite-marker"])
	}
}

func TestSQLiteCreatesDatabaseAtConfiguredPath(t *testing.T) {
	for _, name := range []string{"state.db", "state.JSON"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if _, err := Open(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(dir, "state.db")); err != nil {
				t.Fatalf("应生成 state.db：%v", err)
			}
		})
	}
}

func TestSQLiteReopensLegacyUppercaseDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.JSON")
	s, err := Open(path + ".db")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetMeta("marker", "legacy-db"); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if value, ok := reopened.Meta("marker"); !ok || value != "legacy-db" {
		t.Fatalf("未读取已有数据库：%q %t", value, ok)
	}
}

func TestSQLiteImportsLegacyJSONOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	legacy := model.Seed()
	legacy.Configs["legacy-marker"] = model.Config{ID: "legacy-marker", Name: "from-json"}
	payload, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, payload, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := s.SnapshotData()
	if data.Configs["legacy-marker"].Name != "from-json" {
		t.Fatal("历史 JSON 快照没有被导入 SQLite")
	}
	// 导入后 SQLite 是唯一数据源：改 SQLite、保留旧 JSON，再打开应看到新值。
	if err := s.Update(func(d *Data) error {
		d.Configs["legacy-marker"] = model.Config{ID: "legacy-marker", Name: "from-sqlite"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	reopened, _ := Open(path)
	data, _ = reopened.SnapshotData()
	if data.Configs["legacy-marker"].Name != "from-sqlite" {
		t.Fatal("老 JSON 覆盖了 SQLite 中的新数据")
	}
}

func TestSQLiteRetiresLegacyStorageLine(t *testing.T) {
	const retired = "ai-storage"
	path := filepath.Join(t.TempDir(), "state.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(d *Data) error {
		d.Configs[retired] = model.Config{ID: retired, Kind: "agent-line"}
		d.Configs["search-agent"] = model.Config{ID: "search-agent", Kind: "agent", Group: retired, Category: "retrieval", OrgID: "org-example"}
		d.WorkIssues["issue"] = model.WorkIssue{ID: "issue", Group: retired, OrgID: "org-example"}
		d.Runs["run"] = model.Run{ID: "run", WorkIssueID: "issue", Group: retired, Steps: []model.Step{{Node: model.Node{Group: retired}}}}
		d.Sessions["chat"] = model.ChatSession{ID: "chat", Group: retired, Pipeline: &model.PipelineState{Stages: []model.PipelineStage{{ID: "retrieval", Output: "saved output"}}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		reopened, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		data, err := reopened.SnapshotData()
		if err != nil {
			t.Fatal(err)
		}
		if _, exists := data.Configs[retired]; exists {
			t.Fatal("旧业务线仍在目录中")
		}
		agent, issue, run, chat := data.Configs["search-agent"], data.WorkIssues["issue"], data.Runs["run"], data.Sessions["chat"]
		if agent.Group != "delivery" || issue.Group != "delivery" || run.Group != "delivery" || chat.Group != "delivery" || len(run.Steps) != 1 || run.Steps[0].Group != "delivery" {
			t.Fatalf("存量记录归属迁移不完整：%+v %+v %+v %+v", agent, issue, run, chat)
		}
		if agent.OrgID != "org-example" || agent.Category != "retrieval" || issue.OrgID != "org-example" || run.WorkIssueID != issue.ID || chat.Pipeline == nil || len(chat.Pipeline.Stages) != 1 || chat.Pipeline.Stages[0].Output != "saved output" {
			t.Fatal("迁移改变了记录范围、关联或历史产出")
		}
	}
}

func TestSQLiteUpdateErrorDoesNotPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	err = s.Update(func(d *Data) error {
		d.Configs["rolled-back"] = model.Config{ID: "rolled-back", Name: "bad"}
		return errors.New("abort")
	})
	if err == nil {
		t.Fatal("回调报错应中断写入")
	}
	reopened, _ := Open(path)
	data, _ := reopened.SnapshotData()
	if _, exists := data.Configs["rolled-back"]; exists {
		t.Fatal("失败的事务污染了持久化数据")
	}
}

func TestMetaRoundTrip(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Meta("missing"); ok {
		t.Fatal("不存在的键不应返回 ok")
	}
	if err := s.SetMeta("jwt_secret", "first"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMeta("jwt_secret", "second"); err != nil {
		t.Fatal(err)
	}
	if value, ok := s.Meta("jwt_secret"); !ok || value != "second" {
		t.Fatalf("Meta 覆盖写失败：%q %t", value, ok)
	}
}
