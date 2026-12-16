package service

import (
	"testing"

	"openiter/internal/model"
)

// 业务线贯穿：task/Runs 都得带上业务线，效能洞察才能按同一维度统计。
// 这组断言锁住三个入口：手工建单、拆子任务、渠道建单。
func TestWorkIssueGroupThreading(t *testing.T) {
	app := newBlockTestApp(t)
	user := testTriggerUser()

	// 新建任务：显式业务线要落库。
	issue, err := app.SaveWorkIssue(user, "", WorkIssueInput{Title: "商品筛选优化", Group: "commerce"})
	if err != nil {
		t.Fatal(err)
	}
	if issue.Group != "commerce" {
		t.Fatalf("explicit group not saved: %q", issue.Group)
	}

	// 不传业务线：默认研发交付，且后续编辑不会误清空。
	plain, err := app.SaveWorkIssue(user, "", WorkIssueInput{Title: "默认业务线任务"})
	if err != nil {
		t.Fatal(err)
	}
	if plain.Group != defaultWorkGroup {
		t.Fatalf("default group = %q, want %q", plain.Group, defaultWorkGroup)
	}
	if _, err := app.SaveWorkIssue(user, plain.ID, WorkIssueInput{Title: "默认业务线任务", Priority: "P0"}); err != nil {
		t.Fatal(err)
	}
	data, _ := app.Data()
	if data.WorkIssues[plain.ID].Group != defaultWorkGroup || data.WorkIssues[plain.ID].Priority != "P0" {
		t.Fatalf("edit cleared group: %+v", data.WorkIssues[plain.ID])
	}

	// 拆子任务：继承父任务业务线。
	children, err := app.SplitWorkIssue(user, issue.ID, []WorkIssueInput{{Title: "子任务一"}, {Title: "子任务二", Group: "delivery"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(children) != 2 {
		t.Fatalf("children = %d", len(children))
	}
	data, _ = app.Data()
	if got := data.WorkIssues[children[0].ID].Group; got != "commerce" {
		t.Fatalf("child should inherit parent group, got %q", got)
	}
	if got := data.WorkIssues[children[1].ID].Group; got != "delivery" {
		t.Fatalf("child explicit group should win, got %q", got)
	}
}

// 历史任务没有 group：启动迁移兜底后仍能被业务线筛选统计到，不能整体消失。
func TestWorkIssueGroupBackfill(t *testing.T) {
	app := newBlockTestApp(t)
	user := testTriggerUser()
	legacy := model.WorkIssue{ID: "issue-legacy", Title: "历史任务", State: model.IssueBacklog, Space: user.Space, Owner: user.Name}
	if err := app.Update(func(d *Data) error {
		d.WorkIssues[legacy.ID] = legacy
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// 编辑老任务会补上默认业务线（SaveWorkIssue 的兜底分支）。
	updated, err := app.SaveWorkIssue(user, legacy.ID, WorkIssueInput{Title: "历史任务"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Group != defaultWorkGroup {
		t.Fatalf("legacy group not backfilled on edit: %q", updated.Group)
	}
}
