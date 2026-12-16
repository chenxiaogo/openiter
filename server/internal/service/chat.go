package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

func (a *Service) EnsureSession(sessionID string, user User, title string) (ChatSession, error) {
	var result ChatSession
	err := a.Update(func(d *Data) error {
		if sessionID != "" {
			session := d.Sessions[sessionID]
			if session.ID != "" && session.Space == user.Space && session.OrgID == user.OrgID && (!user.IsConsumer() || session.Owner == user.Name) {
				session.Updated = time.Now().UTC()
				d.Sessions[sessionID] = session
				result = session
				return nil
			}
		}
		chars := []rune(title)
		if len(chars) > 24 {
			title = string(chars[:24])
		}
		result = ChatSession{ID: "chat-" + id(), Owner: user.Name, Space: user.Space, OrgID: user.OrgID, Title: title, Created: time.Now().UTC(), Updated: time.Now().UTC()}
		d.Sessions[result.ID] = result
		return nil
	})
	return result, err
}

func (a *Service) AppendMessage(sessionID string, messages ...ChatMessage) error {
	return a.Update(func(d *Data) error {
		d.Messages[sessionID] = append(d.Messages[sessionID], messages...)
		return nil
	})
}

// DeleteChatMessage 按序号移除会话中的一条消息。
func (a *Service) DeleteChatMessage(sessionID string, index int) error {
	return a.Update(func(d *Data) error {
		messages := d.Messages[sessionID]
		if index < 0 || index >= len(messages) {
			return errors.New("消息不存在")
		}
		d.Messages[sessionID] = append(messages[:index], messages[index+1:]...)
		return nil
	})
}

// SaveChatMessageFeedback 保存用户对一条消息的反馈（like / dislike 或文字）。
func (a *Service) SaveChatMessageFeedback(sessionID string, index int, feedback string) error {
	return a.Update(func(d *Data) error {
		messages := d.Messages[sessionID]
		if index < 0 || index >= len(messages) {
			return errors.New("消息不存在")
		}
		messages[index].Feedback = feedback
		d.Messages[sessionID] = messages
		return nil
	})
}

func (a *Service) ModelTools(ctx context.Context, name, prompt string, messages []map[string]any, tools []MCPTool) (ModelResponse, error) {
	definitions := make([]map[string]any, 0, len(tools))
	// 上游 OpenAI 兼容网关会校验 tools[].function.name 必须唯一，重复会直接 400
	// （报 "Tool names must be unique"）。各调用方拼装来源不同，这里按名字保序去重兜底。
	seen := make(map[string]bool, len(tools))
	for _, tool := range tools {
		toolName := strings.TrimSpace(tool.Name)
		if toolName == "" || seen[toolName] {
			continue
		}
		seen[toolName] = true
		schema := tool.InputSchema
		if schema == nil {
			schema = map[string]any{"type": "object"}
		}
		definitions = append(definitions, map[string]any{"type": "function", "function": map[string]any{"name": toolName, "description": tool.Description, "parameters": schema}})
	}
	payload := map[string]any{"model": name, "temperature": 0.2, "messages": messages}
	if len(definitions) > 0 {
		payload["tools"] = definitions
	}
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	content, err := a.CallChatCompletions(ctx, name, payload)
	if err != nil {
		return ModelResponse{}, err
	}
	var response struct {
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(content, &response); err != nil {
		return ModelResponse{}, errors.New("模型响应格式无效")
	}
	if len(response.Choices) == 0 {
		return ModelResponse{}, errors.New("模型未返回内容")
	}
	result := ModelResponse{Content: response.Choices[0].Message.Content}
	for _, call := range response.Choices[0].Message.ToolCalls {
		args := map[string]any{}
		if call.Function.Arguments != "" {
			_ = json.Unmarshal([]byte(call.Function.Arguments), &args)
		}
		result.ToolCalls = append(result.ToolCalls, ToolCall{ID: call.ID, Name: call.Function.Name, Arguments: args})
	}
	return result, nil
}
