package service

import "testing"

func TestWorkIssueSquadBinding(t *testing.T) {
	app := newBlockTestApp(t)
	user := testTriggerUser()

	issue, err := app.SaveWorkIssue(user, "", WorkIssueInput{Title: "小队路由验证", SquadID: "squad-a"})
	if err != nil {
		t.Fatal(err)
	}
	if issue.SquadID != "squad-a" {
		t.Fatalf("建单未写入小队：%q", issue.SquadID)
	}

	// 编辑其它字段不传小队：原绑定必须保留。
	issue, err = app.SaveWorkIssue(user, issue.ID, WorkIssueInput{Title: "小队路由验证（改标题）"})
	if err != nil {
		t.Fatal(err)
	}
	if issue.SquadID != "squad-a" {
		t.Fatalf("编辑丢失小队绑定：%q", issue.SquadID)
	}

	// 换一支小队。
	issue, err = app.SaveWorkIssue(user, issue.ID, WorkIssueInput{Title: "小队路由验证", SquadID: "squad-b"})
	if err != nil {
		t.Fatal(err)
	}
	if issue.SquadID != "squad-b" {
		t.Fatalf("换小队失败：%q", issue.SquadID)
	}

	// 显式清空。
	issue, err = app.SaveWorkIssue(user, issue.ID, WorkIssueInput{Title: "小队路由验证", ClearSquad: true})
	if err != nil {
		t.Fatal(err)
	}
	if issue.SquadID != "" {
		t.Fatalf("清空小队失败：%q", issue.SquadID)
	}
}
