// Command mock-adapter 为本机演示提供 Git、TB、Jenkins、飞书、钉钉和 Runner 的安全假端点。
// 它只监听环回地址，不保存密钥，返回内容固定的测试响应。
package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

func main() {
	addr := env("OPENITER_MOCK_ADDR", "127.0.0.1:18091")
	log.Printf("OpenIter mock adapter http://%s", addr)
	server := &http.Server{Addr: addr, Handler: routes(), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { send(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("POST /v1/chat/completions", chat)
	mux.HandleFunc("POST /runner", runner)
	mux.HandleFunc("POST /git", git)
	mux.HandleFunc("POST /tb", tb)
	mux.HandleFunc("POST /jenkins", jenkins)
	mux.HandleFunc("POST /dingtalk", notify)
	mux.HandleFunc("POST /feishu", notify)
	return mux
}

func send(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil || json.Unmarshal(body, target) != nil {
		send(w, 400, map[string]string{"error": "invalid mock request"})
		return false
	}
	return true
}

func chat(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if !decode(w, r, &request) {
		return
	}
	user, system := "", ""
	for _, message := range request.Messages {
		if message.Role == "user" {
			user = message.Content
		}
		if message.Role == "system" {
			system = message.Content
		}
	}
	stage := "研发协作"
	var payload struct {
		Stage    string                             `json:"stage"`
		Intent   struct{ Title, Acceptance string } `json:"intent"`
		Upstream map[string]string                  `json:"upstream"`
	}
	_ = json.Unmarshal([]byte(user), &payload)
	if payload.Stage != "" {
		stage = payload.Stage
	}
	content := fmt.Sprintf("## %s\n\n本地 mock 模型已完成分析。\n\n目标：%s\n验收：%s\n上游产物：%d 项。\n", stage, payload.Intent.Title, payload.Intent.Acceptance, len(payload.Upstream))
	if strings.Contains(system, "从用户描述提炼 JSON 对象") {
		title := []rune(strings.SplitN(user, "\n", 2)[0])
		kind := "requirement"
		if strings.Contains(user, "缺陷") || strings.Contains(user, "修复") {
			kind = "bug"
		}
		intent, _ := json.Marshal(map[string]string{
			"title": string(title[:min(len(title), 60)]), "description": user, "type": kind, "priority": "P2",
		})
		content = string(intent)
	}
	send(w, 200, map[string]any{
		"id": "mock-chat", "object": "chat.completion", "model": request.Model, "created": time.Now().Unix(),
		"choices": []any{map[string]any{"index": 0, "message": map[string]string{"role": "assistant", "content": content}, "finish_reason": "stop"}},
	})
}

func runner(w http.ResponseWriter, r *http.Request) {
	var request struct {
		RunID    string                 `json:"runId"`
		NodeID   string                 `json:"nodeId"`
		Command  string                 `json:"command"`
		Kind     string                 `json:"kind"`
		Intent   struct{ Title string } `json:"intent"`
		Settings map[string]any         `json:"settings"`
	}
	if !decode(w, r, &request) {
		return
	}
	required, _ := request.Settings["requiredArtifact"].(string)
	artifacts := map[string]string{}
	switch {
	case request.Command == "/speckit.implement":
		artifacts["tasks.md"] = "- [x] 1.1 本地 mock 实现\n- [x] 1.2 本地 mock 校验\n"
	case request.Command == "/speckit.converge":
		artifacts["report.json"] = artifact("report.json", request.Command, request.Intent.Title)
		artifacts["revision.txt"] = artifact("revision.txt", request.Command, request.Intent.Title)
		artifacts["source.patch"] = artifact("source.patch", request.Command, request.Intent.Title)
	case required != "":
		artifacts[required] = artifact(required, request.Command, request.Intent.Title)
	case request.Command == "grill-me":
		artifacts["retrospective.md"] = artifact("retrospective.md", request.Command, request.Intent.Title)
	}
	output := fmt.Sprintf("本地 mock 执行器已完成 %s（%s）。", request.Command, request.RunID)
	send(w, 200, map[string]any{"ok": true, "output": output, "logs": "mock runner", "durationMs": 12, "artifacts": artifacts})
}

func artifact(name, command, title string) string {
	switch name {
	case "report.json":
		return `{"passed":true,"summary":"本地 mock 验证通过"}`
	case "revision.txt":
		return strings.Repeat("a", 64)
	case "source.patch":
		return "diff --git a/README.md b/README.md\n--- a/README.md\n+++ b/README.md\n@@ -1 +1 @@\n-Mock project\n+Mock project with local change\n"
	case "tasks.md":
		return fmt.Sprintf("- [ ] 1.1 梳理 %s\n- [ ] 1.2 完成实现\n", title)
	case "retrospective.md":
		return fmt.Sprintf("# 复盘\n\n工作项：%s\n\n本地 mock 复盘完成。", title)
	case "constitution.md":
		return "# 项目准则\n\n测试优先、最小变更、可回滚。"
	case "spec.md":
		return fmt.Sprintf("# 需求规格\n\n## 工作项\n\n%s\n\n## 验收\n\n由本地 mock 生成。", title)
	case "plan.md":
		return "# 技术方案\n\n采用最小变更并保留回滚路径。"
	case "analysis.md":
		return "# 一致性分析\n\n规格与计划一致。"
	default:
		return fmt.Sprintf("# %s\n\n由本地 mock 执行 %s 生成。", name, command)
	}
}

func git(w http.ResponseWriter, r *http.Request) {
	var request map[string]any
	if !decode(w, r, &request) {
		return
	}
	if request["action"] != "create_mr" {
		send(w, 400, map[string]string{"error": "unsupported git action"})
		return
	}
	send(w, 200, map[string]string{"id": "mock-mr-1", "url": "http://127.0.0.1:18091/mr/1"})
}

func tb(w http.ResponseWriter, r *http.Request) {
	var request map[string]any
	if !decode(w, r, &request) {
		return
	}
	if request["action"] == "list" {
		send(w, 200, map[string]any{"items": []any{}})
		return
	}
	send(w, 200, map[string]any{"ok": true})
}

func jenkins(w http.ResponseWriter, r *http.Request) {
	var request map[string]any
	if !decode(w, r, &request) {
		return
	}
	if request["action"] == nil || request["action"] == "" {
		send(w, 200, map[string]any{"ok": true, "output": "本地 mock 发布后测试通过", "logs": "mock post-test", "durationMs": 10})
		return
	}
	switch request["action"] {
	case "rollback":
		send(w, 200, map[string]any{"ok": true, "version": "mock-previous-version"})
	case "build", "build_status":
		response := map[string]any{"buildNumber": 1, "url": "http://127.0.0.1:18091/job/1", "result": "SUCCESS"}
		if digest, ok := request["sourceDigest"].(string); ok {
			response["sourceDigest"] = digest
		}
		send(w, 200, response)
	default:
		send(w, 400, map[string]string{"error": "unsupported jenkins action"})
	}
}

func notify(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		send(w, 400, map[string]string{"error": "invalid notification"})
		return
	}
	var request map[string]any
	_ = json.Unmarshal(body, &request)
	secret := env("OPENITER_MOCK_NOTIFY_SECRET", "mock-notify-secret")
	timestamp, _ := request["timestamp"].(string)
	mac := hmac.New(sha256.New, []byte(timestamp+"\n"+secret))
	_, _ = mac.Write(nil)
	if timestamp != "" && request["sign"] == base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
		// 飞书签名解析成功；mock 端不校验具体正文。
	}
	_ = hex.EncodeToString(mac.Sum(nil))
	send(w, 200, map[string]any{"code": 0, "StatusCode": 0, "errcode": 0, "errmsg": "ok"})
}
