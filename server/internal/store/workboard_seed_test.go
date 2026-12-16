package store

import (
	"path/filepath"
	"strings"
	"testing"

	"openiter/internal/model"
)

// 工作台示例种子的三条硬约束，每条都要锁住：
//  1. 新库注入示例（否则用户第一次进来还是空的，不知道怎么用）
//  2. 用户删掉后不复活（否则「删除」按钮形同虚设）
//  3. 用户已有数据时不混入（否则自己的经验库里突然冒出「平台预置」）
func TestWorkboardSeedInjectsOnEmptyStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := s.SnapshotData()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.WorkSkills) == 0 {
		t.Fatal("新库应注入示例 Playbook")
	}
	if len(data.WorkAutopilots) == 0 {
		t.Fatal("新库应注入示例定时任务")
	}
	if len(data.WorkSquads) == 0 {
		t.Fatal("新库应注入示例小队")
	}
	if len(data.WorkAutomations) == 0 {
		t.Fatal("新库应注入示例自动化")
	}
	if data.WorkboardSeedVersion == 0 {
		t.Fatal("注入后应记录 WorkboardSeedVersion")
	}

	// 示例定时任务必须默认暂停：示例是拿来照着改的，不该真的每天跑起来烧额度。
	for id, job := range data.WorkAutopilots {
		if job.Enabled {
			t.Fatalf("示例定时任务 %s 应默认暂停，got Enabled=true", id)
		}
	}
	// 示例 cron 必须是 5 段，否则用户启用后永远不触发。
	for id, job := range data.WorkAutopilots {
		if len(strings.Fields(job.Schedule)) != 5 {
			t.Fatalf("示例定时任务 %s 的 cron %q 不是 5 段", id, job.Schedule)
		}
	}
	// 示例 Playbook 必须有正文：空内容注入进执行器提示词等于没注入。
	for id, skill := range data.WorkSkills {
		if strings.TrimSpace(skill.Content) == "" {
			t.Fatalf("示例 Playbook %s 内容为空", id)
		}
	}
	// 示例小队必须有可派发的 Agent 成员与 leader（人不能执行，只有执行器 ID 可以）。
	for id, squad := range data.WorkSquads {
		if len(squad.Members) == 0 {
			t.Fatalf("示例小队 %s 没有成员", id)
		}
		if squad.Leader == "" {
			t.Fatalf("示例小队 %s 没有 leader", id)
		}
	}
	// 示例自动化必须默认暂停、指令非空，且四种触发方式都有代表。
	triggers := map[string]bool{}
	for id, item := range data.WorkAutomations {
		if item.Enabled {
			t.Fatalf("示例自动化 %s 应默认暂停，got Enabled=true", id)
		}
		if strings.TrimSpace(item.Prompt) == "" {
			t.Fatalf("示例自动化 %s 指令为空", id)
		}
		if item.Space != "" {
			t.Fatalf("示例自动化 %s 的 Space 应留空（全局可见），got %q", id, item.Space)
		}
		triggers[item.Trigger] = true
		switch item.Trigger {
		case "schedule":
			if len(strings.Fields(item.RRule)) != 5 {
				t.Fatalf("示例自动化 %s 的 cron %q 不是 5 段", id, item.RRule)
			}
		case "event":
			if len(item.Events) == 0 {
				t.Fatalf("示例自动化 %s 没有订阅事件", id)
			}
		case "webhook":
			if item.WebhookKey == "" {
				t.Fatalf("示例自动化 %s 没有 webhook 密钥", id)
			}
		case "once":
			// OnceBy 留空表示用户填写，由 SaveWorkAutomation 兜底 7 天。
		default:
			t.Fatalf("示例自动化 %s 的触发方式 %q 无效", id, item.Trigger)
		}
	}
	for _, trigger := range []string{"schedule", "event", "webhook", "once"} {
		if !triggers[trigger] {
			t.Fatalf("示例自动化缺少 %s 触发方式", trigger)
		}
	}
}

// 用户删光示例后重启，不能复活——这是版本号机制存在的唯一理由。
// 如果只用「集合是否为空」判断，这里必然失败。
func TestWorkboardSeedDoesNotReviveAfterDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟用户删光所有示例。
	if err := s.Update(func(d *Data) error {
		d.WorkSkills = map[string]model.WorkSkill{}
		d.WorkAutopilots = map[string]model.WorkAutopilot{}
		d.WorkSquads = map[string]model.WorkSquad{}
		d.WorkAutomations = map[string]model.WorkAutomation{}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := s2.SnapshotData()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.WorkSkills) != 0 {
		t.Fatalf("用户删空后不应复活示例 Playbook，got %d", len(data.WorkSkills))
	}
	if len(data.WorkAutopilots) != 0 {
		t.Fatalf("用户删空后不应复活示例定时任务，got %d", len(data.WorkAutopilots))
	}
	if len(data.WorkSquads) != 0 {
		t.Fatalf("用户删空后不应复活示例小队，got %d", len(data.WorkSquads))
	}
	if len(data.WorkAutomations) != 0 {
		t.Fatalf("用户删空后不应复活示例自动化，got %d", len(data.WorkAutomations))
	}
}

// 用户自己先建了数据时，示例不能混进去。
func TestWorkboardSeedSkipsWhenUserHasData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// 用户清空后自己建了一条，模拟「删光示例 → 自己建 → 重启」。
	if err := s.Update(func(d *Data) error {
		d.WorkSkills = map[string]model.WorkSkill{
			"mine": {ID: "mine", Name: "我自己的经验", Content: "内容", Owner: "me", Space: "研发体验空间"},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := s2.SnapshotData()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.WorkSkills) != 1 || data.WorkSkills["mine"].Name != "我自己的经验" {
		t.Fatalf("用户已有数据时不应混入示例，got %+v", data.WorkSkills)
	}
}

// 只用了其中一块（比如只建了 Playbook）时，另外三块空的仍应拿到示例。
// 这要求四个集合各自独立判空，而不是「有任意数据就整体跳过」。
func TestWorkboardSeedFillsEmptyCollectionsIndependently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// 清空全部，然后只放一条 Playbook，并把版本号归零模拟老库。
	if err := s.Update(func(d *Data) error {
		d.WorkSkills = map[string]model.WorkSkill{
			"mine": {ID: "mine", Name: "我自己的经验", Content: "内容", Owner: "me", Space: "研发体验空间"},
		}
		d.WorkAutopilots = map[string]model.WorkAutopilot{}
		d.WorkSquads = map[string]model.WorkSquad{}
		d.WorkAutomations = map[string]model.WorkAutomation{}
		d.WorkboardSeedVersion = 0
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := s2.SnapshotData()
	if err != nil {
		t.Fatal(err)
	}
	if len(data.WorkSkills) != 1 {
		t.Fatalf("已有 Playbook 时不应混入示例，got %d", len(data.WorkSkills))
	}
	if len(data.WorkAutopilots) == 0 {
		t.Fatal("空的定时任务集合应补上示例")
	}
	if len(data.WorkSquads) == 0 {
		t.Fatal("空的小队集合应补上示例")
	}
	if len(data.WorkAutomations) == 0 {
		t.Fatal("空的自动化集合应补上示例")
	}
}

// v1 老库升级到 v2：用户已有自己的 Playbook，应增量补上 8 条大厂实践，
// 但不覆盖用户已有条目，也不复活用户在 v1 主动删掉的旧示例。
func TestWorkboardSeedUpgradeAddsBigtechSkillsWithoutRevivingDeleted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟 v1 老库：版本号=1，用户删光了旧示例，只留了自己沉淀的一条。
	if err := s.Update(func(d *Data) error {
		d.WorkSkills = map[string]model.WorkSkill{
			"mine": {ID: "mine", Name: "我的经验", Content: "内容", Owner: "me", Space: "研发体验空间"},
		}
		d.WorkboardSeedVersion = 1
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := s2.SnapshotData()
	if err != nil {
		t.Fatal(err)
	}
	// 用户自己的条目必须保留。
	if got := data.WorkSkills["mine"].Name; got != "我的经验" {
		t.Fatalf("用户已有 Playbook 被覆盖，got %q", got)
	}
	// 8 条大厂实践必须补上。
	if got := len(data.WorkSkills); got != 9 {
		t.Fatalf("v1→v2 应补 8 条大厂实践 + 1 条用户自有，got %d", got)
	}
	if _, ok := data.WorkSkills["skill-bigtech-working-backwards"]; !ok {
		t.Fatal("缺少逆向工作法示例")
	}
	if _, ok := data.WorkSkills["skill-bigtech-incident-response"]; !ok {
		t.Fatal("缺少事故响应流程示例")
	}
	// 用户删掉的 v1 旧示例不能复活。
	if _, ok := data.WorkSkills["skill-example-bugfix"]; ok {
		t.Fatal("用户删掉的 v1 旧示例不应在升级后复活")
	}
	if data.WorkboardSeedVersion != 5 {
		t.Fatalf("升级后版本号应为 5，got %d", data.WorkboardSeedVersion)
	}
	// 升级幂等：再开一次不应新增任何条目。
	s3, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	data3, err := s3.SnapshotData()
	if err != nil {
		t.Fatal(err)
	}
	if len(data3.WorkSkills) != 9 {
		t.Fatalf("重复启动不应新增示例，got %d", len(data3.WorkSkills))
	}
}

// v2 老库升级到 v3：用户已有自己的定时调度，应增量补上 8 条大厂节奏调度，
// 且不覆盖用户已有条目、不复活用户删掉的旧示例。默认全部暂停。
func TestWorkboardSeedUpgradeAddsBigtechAutopilots(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟 v2 老库：版本号=2，用户改过示例，保留一条自己的调度。
	if err := s.Update(func(d *Data) error {
		mine := d.WorkAutopilots["auto-example-standup"]
		mine.Name = "我改过的站会"
		mine.Enabled = true
		d.WorkAutopilots = map[string]model.WorkAutopilot{"mine": mine}
		d.WorkboardSeedVersion = 2
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := s2.SnapshotData()
	if err != nil {
		t.Fatal(err)
	}
	// 用户已有条目不能被覆盖（包括改名和启用状态）。
	if got := data.WorkAutopilots["mine"].Name; got != "我改过的站会" {
		t.Fatalf("用户已有调度被覆盖，got %q", got)
	}
	if !data.WorkAutopilots["mine"].Enabled {
		t.Fatal("用户启用的调度不应被重置")
	}
	// 8 条大厂节奏调度必须补上，且默认暂停、cron 5 段。
	if got := len(data.WorkAutopilots); got != 9 {
		t.Fatalf("v2→v3 应补 8 条 + 1 条用户自有，got %d", got)
	}
	bigtech := []string{
		"auto-bigtech-ci-health", "auto-bigtech-error-budget", "auto-bigtech-review-sla",
		"auto-bigtech-dora", "auto-bigtech-oncall-handoff", "auto-bigtech-tech-debt",
		"auto-bigtech-squad-load", "auto-bigtech-alert-noise",
	}
	for _, id := range bigtech {
		job, ok := data.WorkAutopilots[id]
		if !ok {
			t.Fatalf("缺少大厂节奏调度 %s", id)
		}
		if job.Enabled {
			t.Fatalf("大厂节奏调度 %s 应默认暂停", id)
		}
		if len(strings.Fields(job.Schedule)) != 5 {
			t.Fatalf("大厂节奏调度 %s 的 cron %q 不是 5 段", id, job.Schedule)
		}
	}
	// 用户删掉的 v2 旧示例不能复活。
	if _, ok := data.WorkAutopilots["auto-example-standup"]; ok {
		t.Fatal("用户删掉的 v2 旧示例不应在升级后复活")
	}
}

// v3 老库升级到 v4：用户已有自己的小队，应增量补上 6 支大厂工程小队，
// 且不覆盖用户已有小队、不复活用户删掉的旧示例。leader 必须是成员之一。
func TestWorkboardSeedUpgradeAddsBigtechSquads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟 v3 老库：版本号=3，用户只有一个自建小队（对应截图里的「理解与取证」）。
	if err := s.Update(func(d *Data) error {
		d.WorkSquads = map[string]model.WorkSquad{
			"mine": {ID: "mine", Name: "理解与取证", Leader: "opencode", Members: []string{"opencode"}, Owner: "me", Space: "研发体验空间"},
		}
		d.WorkboardSeedVersion = 3
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := s2.SnapshotData()
	if err != nil {
		t.Fatal(err)
	}
	// 用户已有小队不能被覆盖。
	if got := data.WorkSquads["mine"].Name; got != "理解与取证" {
		t.Fatalf("用户已有小队被覆盖，got %q", got)
	}
	// 6 支大厂工程小队必须补上，且 leader 是成员之一。
	bigtech := []string{
		"squad-bigtech-discovery", "squad-bigtech-quality", "squad-bigtech-sre",
		"squad-bigtech-security", "squad-bigtech-data", "squad-bigtech-platform",
	}
	if got := len(data.WorkSquads); got != len(bigtech)+1 {
		t.Fatalf("v3→v4 应补 6 支 + 1 支用户自有，got %d", got)
	}
	for _, id := range bigtech {
		squad, ok := data.WorkSquads[id]
		if !ok {
			t.Fatalf("缺少大厂工程小队 %s", id)
		}
		found := false
		for _, member := range squad.Members {
			if member == squad.Leader {
				found = true
			}
		}
		if !found {
			t.Fatalf("大厂工程小队 %s 的 leader %q 不在成员里", id, squad.Leader)
		}
	}
	// 用户删掉的 v1 旧示例不能复活。
	if _, ok := data.WorkSquads["squad-example-delivery"]; ok {
		t.Fatal("用户删掉的 v1 旧示例小队不应在升级后复活")
	}
	if data.WorkboardSeedVersion != 5 {
		t.Fatalf("升级后版本号应为 5，got %d", data.WorkboardSeedVersion)
	}
	// 升级幂等：再开一次不应新增任何条目。
	s3, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	data3, err := s3.SnapshotData()
	if err != nil {
		t.Fatal(err)
	}
	if len(data3.WorkSquads) != len(bigtech)+1 {
		t.Fatalf("重复启动不应新增小队，got %d", len(data3.WorkSquads))
	}
}

// v4 老库升级到 v5：用户已有自己的自动化，应增量补上 6 条大厂工程自动化，
// 不覆盖用户已有条目、不复活用户删掉的旧示例，且四种触发方式都覆盖到。
func TestWorkboardSeedUpgradeAddsBigtechAutomations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(d *Data) error {
		d.WorkAutomations = map[string]model.WorkAutomation{
			"mine": {
				ID: "mine", Name: "我自己的自动化", Prompt: "做点事", Trigger: "schedule",
				RRule: "0 8 * * *", Enabled: true, Owner: "me", Space: "研发体验空间",
			},
		}
		d.WorkboardSeedVersion = 4
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := s2.SnapshotData()
	if err != nil {
		t.Fatal(err)
	}
	// 用户已有条目不能被覆盖（包括改名和启用状态）。
	if got := data.WorkAutomations["mine"].Name; got != "我自己的自动化" {
		t.Fatalf("用户已有自动化被覆盖，got %q", got)
	}
	if !data.WorkAutomations["mine"].Enabled {
		t.Fatal("用户启用的自动化不应被重置")
	}
	bigtech := []string{
		"automation-bigtech-ci-health", "automation-bigtech-weekly-dora",
		"automation-bigtech-pr-opened", "automation-bigtech-run-failed",
		"automation-bigtech-release-hook", "automation-bigtech-once-review",
	}
	if got := len(data.WorkAutomations); got != len(bigtech)+1 {
		t.Fatalf("v4→v5 应补 6 条 + 1 条用户自有，got %d", got)
	}
	triggers := map[string]bool{}
	for _, id := range bigtech {
		item, ok := data.WorkAutomations[id]
		if !ok {
			t.Fatalf("缺少大厂工程自动化 %s", id)
		}
		if item.Enabled || item.Space != "" {
			t.Fatalf("示例自动化 %s 应默认暂停且全局可见，got %+v", id, item)
		}
		triggers[item.Trigger] = true
	}
	for _, trigger := range []string{"schedule", "event", "webhook", "once"} {
		if !triggers[trigger] {
			t.Fatalf("大厂工程自动化缺少 %s 触发方式", trigger)
		}
	}
	if data.WorkboardSeedVersion != 5 {
		t.Fatalf("升级后版本号应为 5，got %d", data.WorkboardSeedVersion)
	}
	// 升级幂等：再开一次不应新增任何条目。
	s3, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	data3, err := s3.SnapshotData()
	if err != nil {
		t.Fatal(err)
	}
	if len(data3.WorkAutomations) != len(bigtech)+1 {
		t.Fatalf("重复启动不应新增自动化，got %d", len(data3.WorkAutomations))
	}
}
