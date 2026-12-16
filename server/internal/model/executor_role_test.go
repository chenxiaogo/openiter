package model

import (
	"encoding/json"
	"testing"
)

// TestConfigEndpointSerializesLowercase 锁定端点字段的 JSON 键名。
// 历史版本写成了 json:"Endpoint"，前端按 item.endpoint 读取会一律显示「未配置端点」，
// 所有执行器卡片都误报「缺端点」。这里防止再被改回大写。
func TestConfigEndpointSerializesLowercase(t *testing.T) {
	payload, err := json.Marshal(Config{ID: "codebuddy", Kind: "executor", Endpoint: "OPENITER_ENDPOINT_CODEBUDDY"})
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}
	if decoded["endpoint"] != "OPENITER_ENDPOINT_CODEBUDDY" {
		t.Fatalf("endpoint 应以小写键下发，实际 JSON: %s", payload)
	}
	if _, exists := decoded["Endpoint"]; exists {
		t.Fatalf("不应再下发大写的 Endpoint 键: %s", payload)
	}
}

// TestNormalizeMigratesLegacyEndpoint 老状态文件里端点存在大写键，
// 反序列化后落进 LegacyEndpoint，Normalize 要把它搬回 Endpoint 并清空兼容字段。
func TestNormalizeMigratesLegacyEndpoint(t *testing.T) {
	var data Data
	raw := `{"configs":{"opencode":{"id":"opencode","kind":"executor","role":"container","Endpoint":"OPENITER_ENDPOINT_OPENCODE","authRef":"OPENITER_SECRET_OPENCODE"}}}`
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		t.Fatalf("unmarshal legacy data: %v", err)
	}
	data.Normalize()
	config := data.Configs["opencode"]
	if config.Endpoint != "OPENITER_ENDPOINT_OPENCODE" {
		t.Fatalf("LegacyEndpoint 未搬回 Endpoint: %+v", config)
	}
	if config.LegacyEndpoint != "" {
		t.Fatalf("兼容字段应被清空: %+v", config)
	}
	if config.Role != "container" {
		t.Fatalf("容器执行器的 role 应保持 container: %+v", config)
	}
}

// TestNormalizeMarksPlaywrightBuiltin Playwright 由平台插件在本机运行，
// 老库里的 container + 空端点会一直提示「缺端点」，Normalize 要改成 builtin 并清掉端点引用。
func TestNormalizeMarksPlaywrightBuiltin(t *testing.T) {
	data := Data{Configs: map[string]Config{
		"playwright": {ID: "playwright", Kind: "executor", Role: "container", Endpoint: "OPENITER_ENDPOINT_PLAYWRIGHT", AuthRef: "OPENITER_SECRET_PLAYWRIGHT"},
	}}
	data.Normalize()
	config := data.Configs["playwright"]
	if !IsBuiltinExecutor(config) {
		t.Fatalf("playwright 应标记为内置执行器: %+v", config)
	}
	if config.Endpoint != "" || config.AuthRef != "" {
		t.Fatalf("内置执行器不应保留端点/凭证: %+v", config)
	}
}

// TestSeedPlaywrightIsBuiltin Seed 生成的内置执行器目录里，Playwright 不带端点。
func TestSeedPlaywrightIsBuiltin(t *testing.T) {
	data := Seed()
	config := data.Configs["playwright"]
	if !IsBuiltinExecutor(config) {
		t.Fatalf("Seed 中 playwright 应为内置执行器: %+v", config)
	}
	if config.Endpoint != "" {
		t.Fatalf("Seed 中 playwright 不应有端点: %+v", config)
	}
	// CodeBuddy 已并入 CLI 目录：新库直接生成本机 CLI 执行器，不再预置远程端点。
	// 老库显式配置过端点的记录由 Normalize 保留为 container，见 executor_role_test 的迁移用例。
	if codebuddy := data.Configs["codebuddy"]; !IsCLIExecutor(codebuddy) || codebuddy.Endpoint != "" {
		t.Fatalf("codebuddy 应 Seed 为本机 CLI 执行器且不带端点: %+v", codebuddy)
	}
	for _, id := range []string{"codex", "claude", "gemini", "copilot", "qwen", "cursor", "droid", "crush", "goose", "aider"} {
		if config, ok := data.Configs[id]; !ok || !IsCLIExecutor(config) {
			t.Fatalf("Seed 缺少本机 CLI 执行器 %s: %+v", id, data.Configs[id])
		}
	}
}
