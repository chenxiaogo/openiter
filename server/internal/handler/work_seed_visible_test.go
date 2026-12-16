package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"openiter/internal/service"
	"openiter/internal/store"
)

// TestSeedExamplesVisibleToAnySpace 验证示例种子对**任意空间**的用户都可见。
//
// 背景：示例种子的 Space 留空表示「全局可见」，三个查询方法都要按这个口径放行。
// 如果只写 `Space == user.Space` 严格相等，示例只有创建它的那个空间能看到，
// 真实用户登录后 Playbook / 定时任务 / 小队 依旧是空的——种子等于白注入。
func TestSeedExamplesVisibleToAnySpace(t *testing.T) {
	state, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(state, map[string]User{}, true, &http.Client{}, context.Background())
	app := &Handler{Service: svc}
	router := app.Routes()

	// 换一个和示例种子不同的空间，模拟真实客户租户。
	req := httptest.NewRequest(http.MethodGet, "/api/work/bootstrap", nil)
	req.Header.Set("X-Demo-Role", "enterprise_admin")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code >= 300 {
		t.Fatalf("bootstrap = %d %s", rec.Code, rec.Body.String())
	}
	var board struct {
		Skills     []map[string]any `json:"skills"`
		Autopilots []map[string]any `json:"autopilots"`
		Squads     []map[string]any `json:"squads"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &board); err != nil {
		t.Fatal(err)
	}
	if len(board.Skills) == 0 {
		t.Fatal("示例 Playbook 应对任意空间用户可见（Space 为空 = 全局）")
	}
	if len(board.Autopilots) == 0 {
		t.Fatal("示例定时任务应对任意空间用户可见")
	}
	if len(board.Squads) == 0 {
		t.Fatal("示例小队应对任意空间用户可见")
	}

	// 示例定时任务默认暂停：不该因为注入就真的跑起来。
	for _, job := range board.Autopilots {
		if enabled, ok := job["enabled"].(bool); ok && enabled {
			t.Fatalf("示例定时任务 %v 应默认暂停", job["name"])
		}
	}

	// Orca 自动化也按同一口径：列表接口独立于 bootstrap，Space 为空应对任意空间可见。
	req = httptest.NewRequest(http.MethodGet, "/api/work/automations", nil)
	req.Header.Set("X-Demo-Role", "enterprise_admin")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code >= 300 {
		t.Fatalf("automations = %d %s", rec.Code, rec.Body.String())
	}
	var automations []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &automations); err != nil {
		t.Fatal(err)
	}
	if len(automations) == 0 {
		t.Fatal("示例自动化应对任意空间用户可见（Space 为空 = 全局）")
	}
	triggers := map[string]bool{}
	var sampleID string
	for _, item := range automations {
		if enabled, ok := item["enabled"].(bool); ok && enabled {
			t.Fatalf("示例自动化 %v 应默认暂停", item["name"])
		}
		if trigger, ok := item["trigger"].(string); ok {
			triggers[trigger] = true
		}
		if sampleID == "" {
			sampleID, _ = item["id"].(string)
		}
	}
	for _, trigger := range []string{"schedule", "event", "webhook", "once"} {
		if !triggers[trigger] {
			t.Fatalf("示例自动化缺少 %s 触发方式", trigger)
		}
	}

	// 看得到也要删得掉：示例的 Space 为空，删除校验必须同样放行。
	req = httptest.NewRequest(http.MethodDelete, "/api/work/automations/"+sampleID, nil)
	req.Header.Set("X-Demo-Role", "enterprise_admin")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code >= 300 {
		t.Fatalf("删除示例自动化 = %d %s", rec.Code, rec.Body.String())
	}
}
