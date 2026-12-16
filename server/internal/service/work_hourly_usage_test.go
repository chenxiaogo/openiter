package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"openiter/internal/model"
	"openiter/internal/store"
)

// 概览页「时段消费」必须按本地小时分桶，并与 WorkCostSummary 一样过滤掉当前空间不可见的用量。
func TestWorkHourlyUsageBucketsAndCompare(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	user := model.User{Name: "alice", Space: "测试空间", Role: "admin", Active: true}
	app := &Service{Store: st, Shutdown: context.Background()}
	now := time.Now()
	hourStart := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, now.Location())

	if err := app.Update(func(data *Data) error {
		data.Sessions["s-visible"] = model.ChatSession{ID: "s-visible", Owner: user.Name, Space: user.Space, OrgID: user.OrgID}
		data.Sessions["s-other"] = model.ChatSession{ID: "s-other", Owner: user.Name, Space: "其它空间", OrgID: user.OrgID}
		data.ChatExecutions["e-visible"] = model.ChatExecution{ID: "e-visible", SessionID: "s-visible"}
		data.ChatExecutions["e-other"] = model.ChatExecution{ID: "e-other", SessionID: "s-other"}
		log := func(id, detail string, at time.Time, tokens int) {
			data.AIUsage = append(data.AIUsage, model.AIUsageLog{
				ID: id, At: at.Local().Format(time.RFC3339), Source: "executor:codebuddy",
				Detail: detail, PromptTokens: tokens, TotalTokens: tokens, Status: "success",
			})
		}
		log("u-current", "e-visible", hourStart.Add(-30*time.Minute), 100)
		log("u-older", "e-visible", hourStart.Add(-3*time.Hour), 200)
		log("u-prev", "e-visible", hourStart.Add(-26*time.Hour), 400)
		log("u-invisible", "e-other", hourStart.Add(-30*time.Minute), 9999)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	hours, compare := app.WorkHourlyUsage(user)
	if len(hours) != 24 {
		t.Fatalf("应按小时补齐 24 个桶，实际 %d", len(hours))
	}
	key := hourStart.Add(-30 * time.Minute).Format("2006-01-02T15")
	found := false
	for _, point := range hours {
		if point.Hour != key {
			continue
		}
		found = true
		if point.Tokens != 100 || point.Requests != 1 {
			t.Fatalf("当前小时桶统计错误：%+v", point)
		}
	}
	if !found {
		t.Fatalf("缺少当前小时桶 %s", key)
	}
	if compare.Current.Tokens != 300 || compare.Current.Requests != 2 {
		t.Fatalf("当前 24h 总量错误：%+v", compare.Current)
	}
	if compare.Previous.Tokens != 400 || compare.Previous.Requests != 1 {
		t.Fatalf("上一 24h 总量错误：%+v", compare.Previous)
	}
}
