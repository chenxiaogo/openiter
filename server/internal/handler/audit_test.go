package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAuditListScopeAndFilter(t *testing.T) {
	app := testApp(t)
	now := time.Now().UTC()
	if err := app.Update(func(d *Data) error {
		d.Audits = map[string]Audit{
			"a1": {ID: "a1", Actor: "alice", Action: "work.issue.save", Target: "issue-1", Detail: "first", Space: "space-a", At: now.Add(-2 * time.Hour)},
			"a2": {ID: "a2", Actor: "bob", Action: "auth.login", Target: "bob", Space: "space-a", At: now.Add(-time.Hour)},
			"a3": {ID: "a3", Actor: "carol", Action: "work.issue.delete", Target: "issue-2", Space: "space-b", At: now},
			"a4": {ID: "a4", Actor: "dave", Action: "ai.model.save", Target: "model", Space: "", At: now.Add(-3 * time.Hour)},
			"a5": {ID: "a5", Actor: "erin", Action: "work.issue.save", Target: "issue-3", Space: "space-a", OrgID: "org-b", At: now.Add(-30 * time.Minute)},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	call := func(user User, query string, status int) struct {
		Audits    []Audit `json:"audits"`
		Total     int     `json:"total"`
		Truncated bool    `json:"truncated"`
	} {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/audits"+query, nil)
		req = req.WithContext(context.WithValue(req.Context(), userKey{}, user))
		res := httptest.NewRecorder()
		app.audits(res, req)
		if res.Code != status {
			t.Fatalf("状态 %d，期望 %d: %s", res.Code, status, res.Body.String())
		}
		var out struct {
			Audits    []Audit `json:"audits"`
			Total     int     `json:"total"`
			Truncated bool    `json:"truncated"`
		}
		if status == 200 {
			if err := json.Unmarshal(res.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	member := User{Name: "member", Space: "space-a", Role: "member"}
	call(member, "", 403)

	admin := User{Name: "admin", Space: "space-a", OrgID: "org-a", Role: "admin"}
	out := call(admin, "", 200)
	if out.Total != 3 || len(out.Audits) != 3 {
		t.Fatalf("可见记录数 %d/%d，期望 3（含平台级记录、排除异租户）", len(out.Audits), out.Total)
	}
	if out.Audits[0].ID != "a2" || out.Audits[1].ID != "a1" || out.Audits[2].ID != "a4" {
		t.Fatalf("未按时间倒序或跨租户泄露：%s %s %s", out.Audits[0].ID, out.Audits[1].ID, out.Audits[2].ID)
	}
	out = call(admin, "?q=erin", 200)
	if out.Total != 0 {
		t.Fatalf("同空间异租户记录应不可见：%+v", out.Audits)
	}

	out = call(admin, "?action=work.", 200)
	if out.Total != 1 || out.Audits[0].ID != "a1" {
		t.Fatalf("动作前缀筛选结果错误：%+v", out.Audits)
	}
	out = call(admin, "?q=login", 200)
	if out.Total != 1 || out.Audits[0].ID != "a2" {
		t.Fatalf("关键词筛选结果错误：%+v", out.Audits)
	}
	out = call(admin, "?limit=1", 200)
	if len(out.Audits) != 1 || out.Total != 3 || !out.Truncated {
		t.Fatalf("截断标记错误：%+v", out)
	}
}

func TestAuditRecordsOrgID(t *testing.T) {
	app := testApp(t)
	if err := app.Update(func(d *Data) error {
		d.UserProfiles = map[string]User{"alice": {Name: "alice", OrgID: "org-a", Space: "space-a"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.Audit("alice", "test.action", "target", "detail", "space-a")
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range data.Audits {
		if item.Actor == "alice" {
			if item.OrgID != "org-a" {
				t.Fatalf("审计记录未写入组织 ID：%+v", item)
			}
			return
		}
	}
	t.Fatal("未找到审计记录")
}
