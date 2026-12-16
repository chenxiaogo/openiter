package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 卡死的 CLI 应该被标记为冷却，后续候选不再优先选它。
func TestExecutorHealthCooldown(t *testing.T) {
	chatExecutorHealth = &executorHealth{until: map[string]time.Time{}}
	chatExecutorHealth.markUnhealthy("codebuddy")
	if !chatExecutorHealth.cooling("codebuddy") {
		t.Fatal("标记不可用后应处于冷却期")
	}
	chatExecutorHealth.markHealthy("codebuddy")
	if chatExecutorHealth.cooling("codebuddy") {
		t.Fatal("标记恢复后不应再冷却")
	}
}

// 卡死错误可被识别，普通执行失败不能被当成卡死。
func TestExecutorStalledErrorDetection(t *testing.T) {
	stalled := error(&executorStalledError{executor: "CodeBuddy", reason: "启动后无输出"})
	var target *executorStalledError
	if !errors.As(stalled, &target) {
		t.Fatal("卡死错误应可识别")
	}
	if errors.As(errors.New("编译失败"), &target) {
		t.Fatal("普通错误不应被识别为卡死")
	}
}

// 卡死的 CLI 会自动切换到下一个可用 CLI，并返回实际使用的执行器。
func TestRunChatExecutorAutoFallsBack(t *testing.T) {
	chatExecutorHealth = &executorHealth{until: map[string]time.Time{}}
	dir := t.TempDir()
	// 第一个 CLI 永不输出，第二个正常返回。
	stalledBin := filepath.Join(dir, "stalled")
	if err := os.WriteFile(stalledBin, []byte("#!/bin/sh\nsleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	okBin := filepath.Join(dir, "ok")
	if err := os.WriteFile(okBin, []byte("#!/bin/sh\necho fallback-ok\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENITER_EXECUTOR_CMD_CODEBUDDY", `["`+stalledBin+`"]`)
	t.Setenv("OPENITER_EXECUTOR_CMD_CODEX", `["`+okBin+`"]`)
	t.Setenv("OPENITER_EXECUTOR_FIRST_OUTPUT_TIMEOUT", "1s")
	t.Setenv("OPENITER_EXECUTOR_TIMEOUT", "30s")
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	progress := &chatProgressBuffer{}
	output, used, err := runChatExecutorAuto(ctx, "codebuddy", dir, "demo", "sandbox", progress, "")
	if err != nil {
		t.Fatalf("应自动切换到可用 CLI：%v", err)
	}
	if used == "codebuddy" {
		t.Fatalf("卡死的 CLI 不应被继续使用，实际使用 %q", used)
	}
	if output != "fallback-ok" {
		t.Fatalf("应返回备用 CLI 的输出，got %q", output)
	}
	if !chatExecutorHealth.cooling("codebuddy") {
		t.Fatal("卡死的 CLI 应进入冷却期")
	}
}
