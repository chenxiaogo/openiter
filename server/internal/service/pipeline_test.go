package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"openiter/internal/model"
	"openiter/internal/store"
)

// 阶段必须按业务线配置的子能力顺序派生，不同业务线阶段不同。
func TestBuildPipelineStagesFollowsCapabilities(t *testing.T) {
	data := Data{Configs: map[string]Config{
		"delivery": {ID: "delivery", Name: "研发交付", Kind: "agent-line", Capabilities: []model.AgentCapability{
			{ID: "requirement", Name: "需求理解"},
			{ID: "coding", Name: "功能开发"},
			{ID: "testing", Name: "自动化测试"},
			{ID: "release", Name: "发布与交付"},
		}},
		"data-analysis": {ID: "data-analysis", Name: "数据分析", Kind: "agent-line", Capabilities: []model.AgentCapability{
			{ID: "retrieval", Name: "语义检索"},
			{ID: "insight", Name: "数据洞察"},
		}},
	}}
	agents := []GroupAgent{
		{ID: "a1", Name: "需求分析", Capability: "requirement"},
		{ID: "a2", Name: "功能开发", Capability: "coding"},
		{ID: "a3", Name: "测试", Capability: "testing"},
	}

	stages := BuildPipelineStages(data, "delivery", agents)
	if len(stages) != 4 {
		t.Fatalf("阶段数 = %d，期望 4：%+v", len(stages), stages)
	}
	wantIDs := []string{"requirement", "coding", "testing", "release"}
	for i, want := range wantIDs {
		if stages[i].ID != want {
			t.Fatalf("第 %d 阶段 = %q，期望 %q", i, stages[i].ID, want)
		}
		if stages[i].Status != "pending" {
			t.Fatalf("新阶段状态应为 pending，实际 %q", stages[i].Status)
		}
		if stages[i].Artifact == "" {
			t.Fatalf("阶段 %s 缺少产出文档名", stages[i].ID)
		}
	}
	// 产出文档名要按能力映射，而不是一律 <id>.md。
	if stages[0].Artifact != "requirements.md" {
		t.Fatalf("requirement 产出文档 = %q", stages[0].Artifact)
	}
	if stages[2].Artifact != "test-report.md" {
		t.Fatalf("testing 产出文档 = %q", stages[2].Artifact)
	}
	// Agent 要归集到对应能力上。
	if len(stages[0].Agents) != 1 || stages[0].Agents[0] != "a1" {
		t.Fatalf("requirement 阶段 Agent = %v", stages[0].Agents)
	}
	// release 阶段没有对应 Agent，仍应保留阶段（只是没人主笔）。
	if len(stages[3].Agents) != 0 {
		t.Fatalf("release 阶段不应有 Agent：%v", stages[3].Agents)
	}

	// 不同业务线阶段不同。
	storage := BuildPipelineStages(data, "data-analysis", nil)
	if len(storage) != 2 || storage[0].ID != "retrieval" {
		t.Fatalf("数据分析阶段 = %+v", storage)
	}
}

// 业务线没配子能力时要能兜底成单阶段，不能让流水线不可用。
func TestBuildPipelineStagesFallback(t *testing.T) {
	stages := BuildPipelineStages(Data{Configs: map[string]Config{}}, "unknown", nil)
	if len(stages) != 1 || stages[0].ID != "requirement" {
		t.Fatalf("兜底阶段 = %+v", stages)
	}
}

// 一次请求要自主跑完全部步骤，不能每步停下来等用户点确认。
// 这里用打桩的模型回复验证：3 个步骤一次调用后应全部 completed。
func TestRunPipelineCompletesAllStagesInOneCall(t *testing.T) {
	// 用正式构造函数，保证 HTTPClient 等依赖就绪（裸 Service 会在模型调用时 nil panic）。
	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	app := New(st, map[string]model.User{}, false, &http.Client{}, context.Background())
	// 用 httptest 模拟模型端点，每次返回一段固定 Markdown。
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"## 结论\n完成"}}]}`))
	}))
	defer server.Close()
	t.Setenv("OPENITER_MODEL_URL", server.URL)
	t.Setenv("OPENITER_MODEL_KEY", "test-key")
	t.Setenv("OPENITER_MODEL", "test-model")

	user := User{Name: "dev", Space: "team-a", OrgID: "org-a", Role: "admin"}
	if err := app.Update(func(d *Data) error {
		d.Configs["team-a-line"] = Config{ID: "team-a-line", Name: "研发交付", Kind: "agent-line",
			Capabilities: []model.AgentCapability{
				{ID: "requirement", Name: "需求理解"},
				{ID: "coding", Name: "功能开发"},
				{ID: "testing", Name: "自动化测试"},
			}}
		d.Configs["agent-req"] = Config{ID: "agent-req", Name: "需求分析", Kind: "agent", Group: "team-a-line", Category: "requirement", Version: 1}
		d.Configs["agent-dev"] = Config{ID: "agent-dev", Name: "开发", Kind: "agent", Group: "team-a-line", Category: "coding", Version: 1}
		d.Configs["agent-qa"] = Config{ID: "agent-qa", Name: "测试", Kind: "agent", Group: "team-a-line", Category: "testing", Version: 1}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	var events []string
	emit := func(event string, payload any) {
		events = append(events, event)
		if event == "session" && !app.PipelineActive(payload.(ChatSession).ID) {
			t.Error("首次推送会话时应标记为正在执行")
		}
	}
	err = app.RunPipeline(context.Background(), PipelineRequest{
		User: user, Question: "给订单列表加筛选", Group: "team-a-line",
	}, emit)
	if err != nil {
		t.Fatal(err)
	}

	// 找到刚创建的会话，确认三步全部完成。
	data, err := app.Data()
	if err != nil {
		t.Fatal(err)
	}
	var found *ChatSession
	for _, session := range data.Sessions {
		if session.Pipeline != nil && session.Owner == user.Name {
			s := session
			found = &s
			break
		}
	}
	if found == nil {
		t.Fatal("未创建流水线会话")
	}
	if found.Pipeline.Status != "completed" {
		t.Fatalf("整体状态 = %q，期望 completed", found.Pipeline.Status)
	}
	if app.PipelineActive(found.ID) {
		t.Fatal("流水线结束后仍被标记为正在执行")
	}
	team := found.Pipeline.Team
	if team == nil || len(team.Events) != 6 {
		t.Fatalf("团队动态应记录三个阶段各自的开始和完成，得到 %+v", team)
	}
	if event := team.Events[1]; event.Target != "brief" || event.Actor != "agent-req" || event.Action != "completed" {
		t.Fatalf("需求简报完成事件错误：%+v", event)
	}
	for _, stage := range found.Pipeline.Stages {
		if stage.Status != "completed" {
			t.Fatalf("步骤 %s 状态 = %q，期望一次跑完", stage.ID, stage.Status)
		}
		if stage.Output == "" {
			t.Fatalf("步骤 %s 没有产出", stage.ID)
		}
	}
	// 三次 stage_done 事件说明是连续执行而不是只跑第一步。
	stageDone := 0
	for _, event := range events {
		if event == "stage_done" {
			stageDone++
		}
	}
	if stageDone != 3 {
		t.Fatalf("stage_done 次数 = %d，期望 3", stageDone)
	}

	var next ChatSession
	stageDone = 0
	err = app.RunPipeline(context.Background(), PipelineRequest{
		SessionID: found.ID, ConversationID: found.ID, InConversation: true,
		User: user, Question: "补一份支付回调测试方案", Group: "team-a-line",
	}, func(event string, payload any) {
		if event == "session" {
			next = payload.(ChatSession)
		}
		if event == "stage_done" {
			stageDone++
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if next.ID == "" || next.ID == found.ID || next.ConversationID != found.ID || stageDone != 3 {
		t.Fatalf("第二条需求未绑定当前会话并独立执行：session=%q, conversation=%q, steps=%d", next.ID, next.ConversationID, stageDone)
	}
	if question := app.firstUserMessage(next.ID); question != "补一份支付回调测试方案" {
		t.Fatalf("新会话的需求 = %q", question)
	}
}

// general（通用协作）是群聊兜底能力，不产出交付文档，不能进交付流水线。
func TestBuildPipelineStagesSkipsGeneral(t *testing.T) {
	data := Data{Configs: map[string]Config{
		"delivery": {ID: "delivery", Name: "研发交付", Kind: "agent-line", Capabilities: []model.AgentCapability{
			{ID: "general", Name: "通用协作"},
			{ID: "requirement", Name: "需求理解"},
			{ID: "release", Name: "发布与交付"},
		}},
	}}
	stages := BuildPipelineStages(data, "delivery", nil)
	if len(stages) != 2 {
		t.Fatalf("阶段数 = %d，期望 2（general 被过滤）：%+v", len(stages), stages)
	}
	for _, stage := range stages {
		if stage.ID == "general" {
			t.Fatalf("general 不应进入交付流水线：%+v", stages)
		}
	}
}

// 业务线只配了 general 时仍要有可用阶段，不能返回空流水线。
func TestBuildPipelineStagesOnlyGeneralFallsBack(t *testing.T) {
	data := Data{Configs: map[string]Config{
		"delivery": {ID: "delivery", Kind: "agent-line", Capabilities: []model.AgentCapability{{ID: "general", Name: "通用协作"}}},
	}}
	stages := BuildPipelineStages(data, "delivery", nil)
	if len(stages) != 1 || stages[0].ID != "requirement" {
		t.Fatalf("只配 general 时应兜底成需求理解：%+v", stages)
	}
}

// 没有负责 Agent 的阶段（如「发布与交付」）必须能安全取主笔，不能越界 panic。
func TestPipelineStageLeadWithoutAgents(t *testing.T) {
	if lead := pipelineStageLead(model.PipelineStage{ID: "release"}); lead != "" {
		t.Fatalf("无 Agent 阶段主笔应为空串，实际 %q", lead)
	}
	if lead := pipelineStageLead(model.PipelineStage{ID: "coding", Agents: []string{"a2"}}); lead != "a2" {
		t.Fatalf("有 Agent 阶段主笔应为 a2，实际 %q", lead)
	}
}

// 上游阶段文档必须进入下游提示词，这是「流水线是一个整体」的核心。
func TestPipelineStagePromptCarriesUpstream(t *testing.T) {
	prior := []model.PipelineStage{
		{ID: "requirement", Name: "需求理解", Artifact: "requirements.md", Status: "completed", Output: "验收标准：Given 登录态 When 打开列表 Then 显示筛选器"},
		{ID: "coding", Name: "功能开发", Artifact: "implementation.md", Status: "pending", Output: ""},
	}
	stage := model.PipelineStage{ID: "testing", Name: "自动化测试", Artifact: "test-report.md", Agents: []string{"a3"}}
	prompt := pipelineStagePrompt(stage, "给订单列表加筛选", prior)

	if !strings.Contains(prompt, "给订单列表加筛选") {
		t.Fatal("提示词缺少原始需求")
	}
	if !strings.Contains(prompt, "验收标准：Given 登录态") {
		t.Fatal("提示词缺少上游阶段产出")
	}
	// 未完成 / 空产出的阶段不应污染上下文。
	if strings.Contains(prompt, "implementation.md）") {
		t.Fatal("未完成阶段不应进入上下文")
	}
	// 必须明确要求输出该阶段文档。
	if !strings.Contains(prompt, "test-report.md") {
		t.Fatal("提示词未要求输出本阶段文档")
	}
	// 必须禁止寒暄与反问，这是群聊提示词的老问题。
	if !strings.Contains(prompt, "不要寒暄") || !strings.Contains(prompt, "不要问用户问题") {
		t.Fatal("提示词未约束寒暄与反问")
	}
}

// 用户编辑阶段文档：只允许改已完成阶段，且归属校验必须生效。
func TestSavePipelineStageOutput(t *testing.T) {
	app := newLocalProjectService(t)
	owner := User{Name: "dev", Space: "team-a", OrgID: "org-a", Role: "admin"}
	other := User{Name: "dev2", Space: "team-b", OrgID: "org-b", Role: "admin"}
	sessionID := "chat-p1"
	if err := app.Update(func(d *Data) error {
		d.Sessions[sessionID] = ChatSession{
			ID: sessionID, Owner: owner.Name, Space: owner.Space, OrgID: owner.OrgID,
			Kind: "group", Mode: "pipeline",
			Pipeline: &model.PipelineState{Stages: []model.PipelineStage{
				{ID: "requirement", Name: "需求理解", Artifact: "requirements.md", Status: "completed", Output: "原始需求文档"},
				{ID: "coding", Name: "功能开发", Artifact: "implementation.md", Status: "pending"},
			}},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 正常保存：已完成阶段可改，内容被替换。
	state, err := app.SavePipelineStageOutput(owner, sessionID, "requirement", "用户手工修正后的需求")
	if err != nil {
		t.Fatal(err)
	}
	if state.Stages[0].Output != "用户手工修正后的需求" {
		t.Fatalf("文档未更新：%q", state.Stages[0].Output)
	}

	// 未完成阶段不允许编辑。
	if _, err := app.SavePipelineStageOutput(owner, sessionID, "coding", "抢跑内容"); err == nil {
		t.Fatal("未完成阶段不应允许编辑")
	}
	// 空内容拒绝。
	if _, err := app.SavePipelineStageOutput(owner, sessionID, "requirement", "   "); err == nil {
		t.Fatal("空文档应被拒绝")
	}
	// 跨租户篡改必须被拦。
	if _, err := app.SavePipelineStageOutput(other, sessionID, "requirement", "越权内容"); err == nil {
		t.Fatal("其他租户不应能修改该会话")
	}
	// 阶段不存在。
	if _, err := app.SavePipelineStageOutput(owner, sessionID, "nope", "x"); err == nil {
		t.Fatal("不存在的阶段应报错")
	}
}

// 编辑后的文档必须真的进入下游提示词，否则「可编辑」没有意义。
func TestEditedOutputFeedsDownstream(t *testing.T) {
	prior := []model.PipelineStage{
		{ID: "requirement", Name: "需求理解", Artifact: "requirements.md", Status: "completed", Output: "人工补充：必须支持多选筛选"},
	}
	stage := model.PipelineStage{ID: "coding", Name: "功能开发", Artifact: "implementation.md"}
	prompt := pipelineStagePrompt(stage, "原始需求", prior)
	if !strings.Contains(prompt, "人工补充：必须支持多选筛选") {
		t.Fatal("编辑后的文档未进入下游提示词")
	}
}

// 每阶段都要有明确的产出要求，避免文档结构随意。
func TestPipelineStageInstructionCoverage(t *testing.T) {
	for _, id := range []string{"requirement", "coding", "testing", "release", "defect"} {
		if strings.TrimSpace(pipelineStageInstruction[id]) == "" {
			t.Fatalf("能力 %s 缺少产出要求", id)
		}
		if strings.TrimSpace(pipelineStageArtifact[id]) == "" {
			t.Fatalf("能力 %s 缺少产出文档名", id)
		}
	}
}
