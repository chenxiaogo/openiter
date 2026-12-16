package service

import (
	"testing"

	"openiter/internal/model"
)

func groupTestData() Data {
	return Data{
		Configs: map[string]Config{
			"delivery": {
				ID: "delivery", Name: "研发交付", Kind: "agent-line",
				Capabilities: []model.AgentCapability{
					{ID: "requirement", Name: "需求理解"},
					{ID: "coding", Name: "功能开发"},
					{ID: "testing", Name: "自动化测试"},
				},
			},
			"data-analysis": {
				ID: "data-analysis", Name: "数据分析", Kind: "agent-line",
				Capabilities: []model.AgentCapability{{ID: "retrieval", Name: "语义检索"}},
			},
			"analyst": {ID: "analyst", Name: "需求理解", Kind: "agent", Group: "delivery", Category: "requirement", Version: 2, Visibility: "public"},
			"coder":   {ID: "coder", Name: "功能开发", Kind: "agent", Group: "delivery", Category: "coding"},
			"legacy":  {ID: "legacy", Name: "历史测试", Kind: "agent", Role: "tester"},
			"search":  {ID: "search", Name: "语义检索", Kind: "agent", Group: "data-analysis", Category: "retrieval"},
			"hidden":  {ID: "hidden", Name: "其它组织", Kind: "agent", Group: "delivery", Category: "coding", OrgID: "org-other"},
		},
	}
}

// 群成员必须按业务线收敛、按子能力顺序发言，并过滤掉当前用户不可见的组织资源。
func TestGroupAgentsFiltersAndOrdersByCapability(t *testing.T) {
	a := &Service{}
	user := model.User{Name: "member", Type: model.UserTypeEnterpriseMember, OrgID: "org-openiter"}
	agents := a.GroupAgents(groupTestData(), "delivery", user)
	got := make([]string, 0, len(agents))
	for _, agent := range agents {
		got = append(got, agent.ID)
	}
	want := []string{"analyst", "coder", "legacy"}
	if len(got) != len(want) {
		t.Fatalf("研发交付成员数量异常：%v", got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("发言顺序异常：%v，期望 %v", got, want)
		}
	}
	for _, agent := range agents {
		if agent.Group != "delivery" {
			t.Fatalf("混入了其它业务线成员：%+v", agent)
		}
	}
	if agents[2].Capability != "testing" {
		t.Fatalf("历史 Agent 的子能力兜底异常：%+v", agents[2])
	}
	storage := a.GroupAgents(groupTestData(), "data-analysis", user)
	if len(storage) != 1 || storage[0].ID != "search" {
		t.Fatalf("数据分析成员异常：%+v", storage)
	}
}

// 平台管理者可跨组织查看；C 端用户只看到已发布公开 Agent。
func TestGroupAgentsRespectsVisibility(t *testing.T) {
	a := &Service{}
	data := groupTestData()
	admin := model.User{Name: "admin", Type: model.UserTypePlatformAdmin}
	if agents := a.GroupAgents(data, "delivery", admin); len(agents) != 4 {
		t.Fatalf("平台管理者应看到全部成员：%+v", agents)
	}
	consumer := model.User{Name: "consumer", Type: model.UserTypeConsumer}
	agents := a.GroupAgents(data, "delivery", consumer)
	for _, agent := range agents {
		if agent.ID != "analyst" {
			t.Fatalf("C 端不应看到未发布 Agent：%+v", agents)
		}
	}
	if len(agents) != 1 {
		t.Fatalf("C 端成员数量异常：%+v", agents)
	}
}

// all / 空业务线保持历史行为：返回当前用户可见的全部 Agent。
func TestGroupAgentsAllGroups(t *testing.T) {
	a := &Service{}
	user := model.User{Name: "admin", Type: model.UserTypePlatformAdmin}
	all := a.GroupAgents(groupTestData(), "all", user)
	if len(all) != 5 {
		t.Fatalf("全部业务线成员数量异常：%+v", all)
	}
	blank := a.GroupAgents(groupTestData(), "", user)
	if len(blank) != len(all) {
		t.Fatalf("空业务线应与 all 一致：%d/%d", len(blank), len(all))
	}
}
