package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// OpenAI 兼容网关：外部系统用「调用令牌」直接访问平台模型池。
// 令牌负责鉴权、模型白名单与额度，每次调用自动记入「用量统计」，
// 与 magpie 的「账号体系（令牌）→ 用量」链路保持一致。

// bearerToken 依次从 Authorization: Bearer、X-Api-Key、?api_key 取令牌。
func bearerToken(r *http.Request) string {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(header) > 7 && strings.EqualFold(header[:7], "bearer ") {
		return strings.TrimSpace(header[7:])
	}
	if key := strings.TrimSpace(r.Header.Get("X-Api-Key")); key != "" {
		return key
	}
	return strings.TrimSpace(r.URL.Query().Get("api_key"))
}

// openAIFail 按 OpenAI 的错误结构返回，方便官方 SDK 直接解析。
func openAIFail(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{"message": message, "type": "openiter_error", "code": status},
	})
}

// aiGatewayChat 是对外聊天补全入口：校验令牌 → 模型白名单 → 额度 → 账号池路由。
func (a *Handler) aiGatewayChat(w http.ResponseWriter, r *http.Request) {
	token, data, err := a.ResolveAIToken(bearerToken(r))
	if err != nil {
		openAIFail(w, http.StatusUnauthorized, err.Error())
		return
	}
	var payload map[string]any
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	if err := decoder.Decode(&payload); err != nil {
		openAIFail(w, http.StatusBadRequest, "请求格式错误："+err.Error())
		return
	}
	model, _ := payload["model"].(string)
	model = strings.TrimSpace(model)
	if model == "" {
		openAIFail(w, http.StatusBadRequest, "缺少 model 字段")
		return
	}
	if !token.AllowsModel(model) {
		openAIFail(w, http.StatusForbidden, "该令牌不允许调用模型："+model)
		return
	}
	if _, remaining := a.AITokenQuota(data, token.ID); remaining >= 0 && remaining <= 0 {
		openAIFail(w, http.StatusTooManyRequests, "令牌额度已用尽，请联系管理员调整额度")
		return
	}
	meta := aiUsageMeta{Source: "api", TokenID: token.ID, TokenName: token.Name}
	if stream, _ := payload["stream"].(bool); stream {
		started := false
		writeChunk := func(chunk string) error {
			if !started {
				w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
				w.Header().Set("Cache-Control", "no-cache")
				w.Header().Set("X-Accel-Buffering", "no")
				started = true
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", chunk); err != nil {
				return err
			}
			return http.NewResponseController(w).Flush()
		}
		if err := a.ForwardChatCompletionChunks(r.Context(), model, payload, meta, writeChunk); err != nil {
			if !started {
				openAIFail(w, http.StatusBadGateway, err.Error())
			} else if r.Context().Err() == nil {
				chunk, _ := json.Marshal(map[string]any{"error": map[string]string{"message": err.Error(), "type": "openiter_error"}})
				_ = writeChunk(string(chunk))
			}
			return
		}
		_ = writeChunk("[DONE]")
		return
	}
	content, err := a.CallChatCompletionsTracked(r.Context(), model, payload, meta)
	if err != nil {
		openAIFail(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

// aiGatewayModels 返回该令牌可用的模型列表（OpenAI /v1/models 口径）。
func (a *Handler) aiGatewayModels(w http.ResponseWriter, r *http.Request) {
	token, data, err := a.ResolveAIToken(bearerToken(r))
	if err != nil {
		openAIFail(w, http.StatusUnauthorized, err.Error())
		return
	}
	items := make([]map[string]any, 0, len(data.LLMModels)+len(data.AIRouteGroups))
	for _, model := range data.LLMModels {
		if !token.AllowsModel(model.Name) {
			continue
		}
		items = append(items, map[string]any{"id": model.Name, "object": "model", "owned_by": "openiter"})
	}
	// 路由组也能直接当 model 使用，一并暴露给客户端。
	for _, group := range data.AIRouteGroups {
		if !group.Enabled || !token.AllowsModel(group.Name) {
			continue
		}
		items = append(items, map[string]any{"id": group.Name, "object": "model", "owned_by": "openiter", "route": group.Strategy})
	}
	send(w, http.StatusOK, map[string]any{"object": "list", "data": items})
}
