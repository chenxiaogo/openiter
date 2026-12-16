package service

import (
	"sync"
	"testing"
	"time"

	"openiter/internal/model"
)

// 并发回归：多个运行同时绑定工作区时，不能在 Store 锁上互相等待。
func TestConcurrentWorkspaceBinding(t *testing.T) {
	app := newLocalProjectService(t)
	dir := gitProject(t, map[string]string{"go.mod": "module demo\n"})
	user := User{Name: "dev", Space: "team-a", OrgID: "org-a", Role: "admin"}
	project, err := app.SaveLocalProject(user, LocalProjectInput{Name: "示例服务", ProjectDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENITER_OPENCODE_BIN", "git")
	t.Setenv("OPENITER_LOCAL_WORKSPACES", "")
	var wg sync.WaitGroup
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			err := app.Update(func(d *Data) error {
				run := Run{Mode: "live", Environment: "dev", Space: user.Space, OrgID: user.OrgID,
					Steps: []Step{{Node: Node{Kind: "agent", Command: model.LocalCodeCommand}}}}
				if err := BindLocalWorkspaceFrom(d.LocalProjects, &run, ""); err != nil {
					return err
				}
				if run.LocalWorkspace == nil || run.LocalWorkspace.ID != project.ID {
					t.Errorf("run %d bound workspace = %+v", index, run.LocalWorkspace)
				}
				return nil
			})
			if err != nil {
				t.Errorf("run %d: %v", index, err)
			}
		}(i)
	}
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("concurrent binding timed out")
	}
}
