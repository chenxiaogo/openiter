package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"openiter/internal/model"
)

// ---------------------------------------------------------------------------
// 工作看板事件通知（对齐 Multica：评审/失败/阻塞/提及 → IM 卡片）。
// 复用工作流侧的 Channel 体系（钉钉/飞书/webhook），订阅方式是渠道 Events 里
// 勾选 "work"：只订阅看板事件的渠道不收审批推送，反之亦然。
// ---------------------------------------------------------------------------

// NotifyWorkEvent 把一条看板事件推给所有订阅了 "work" 的渠道。
// 必须在 Update 事务外调用（事务内收集事件，事务后统一发送）。
// 每次投递（成功或失败）落一条 NotifyDelivery 记录，回答「通知发了没有」。
func (a *Service) NotifyWorkEvent(issue model.WorkIssue, event, title, detail string) {
	for _, channel := range a.ChannelList() {
		if !channel.Enabled || !SlicesContains(channel.Events, "work") {
			continue
		}
		message := a.deliverWorkEvent(channel, issue, event, title, detail)
		delivery := NotifyDelivery{
			ID: "delivery-" + id(), RunID: issue.ID, Node: event,
			Channel: channel.Name, DedupKey: issue.ID + "|" + event,
			Status: map[bool]string{true: "delivered", false: "failed"}[message == ""],
			Space:  issue.Space, At: time.Now().UTC(),
		}
		if message != "" {
			delivery.Decision = message
		}
		_ = a.Update(func(data *Data) error {
			if data.Deliveries == nil {
				data.Deliveries = map[string]NotifyDelivery{}
			}
			data.Deliveries[delivery.ID] = delivery
			return nil
		})
	}
}

// deliverWorkEvent 组装卡片并推送单个渠道。载荷与签名格式对齐 PushApproval：
// 钉钉 markdown、飞书 interactive 卡、webhook 原始 JSON。返回空串表示成功，否则为错误说明。
func (a *Service) deliverWorkEvent(channel Channel, issue model.WorkIssue, event, title, detail string) string {
	address := os.Getenv(channel.URLRef)
	if address == "" {
		return "端点环境变量 " + channel.URLRef + " 未配置"
	}
	platformURL := ""
	if base := a.CallbackBase(); base != "" {
		platformURL = base + "/#work"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "### OpenIter 工作看板 · %s\n\n**%s**\n\n事件：%s\n执行器：%s\n", eventLabel(event), issue.Title, eventLabel(event), workAssigneeLabel(issue.Assignee))
	if detail != "" {
		fmt.Fprintf(&b, "\n%s\n", detail)
	}
	if platformURL != "" {
		fmt.Fprintf(&b, "\n[打开工作看板](%s)\n", platformURL)
	}
	text := b.String()
	secret := os.Getenv(channel.SecretRef)
	var payload map[string]any
	switch channel.Type {
	case "dingtalk":
		payload = map[string]any{"msgtype": "markdown", "markdown": map[string]string{"title": "OpenIter 工作看板", "text": text}}
		if secret != "" {
			ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
			if parsed, err := url.Parse(address); err == nil {
				query := parsed.Query()
				query.Set("timestamp", ts)
				query.Set("sign", DingtalkSign(secret, ts))
				parsed.RawQuery = query.Encode()
				address = parsed.String()
			}
		}
	case "feishu":
		elements := []any{map[string]any{"tag": "div", "text": map[string]string{"tag": "lark_md", "content": text}}}
		if platformURL != "" {
			elements = append(elements, map[string]any{"tag": "action", "actions": []any{map[string]any{"tag": "button", "text": map[string]string{"tag": "plain_text", "content": "打开看板"}, "type": "primary", "url": platformURL}}})
		}
		payload = map[string]any{"msg_type": "interactive", "card": map[string]any{"header": map[string]any{"title": map[string]string{"tag": "plain_text", "content": "OpenIter 工作看板"}}, "elements": elements}}
		if secret != "" {
			timestamp := strconv.FormatInt(time.Now().Unix(), 10)
			mac := hmac.New(sha256.New, []byte(timestamp+"\n"+secret))
			payload["timestamp"], payload["sign"] = timestamp, base64.StdEncoding.EncodeToString(mac.Sum(nil))
		}
	default:
		payload = map[string]any{"source": "openiter", "type": "work_event", "event": event, "issueId": issue.ID, "title": issue.Title, "text": text}
	}
	ctx, cancel := context.WithTimeout(a.Shutdown, 8*time.Second)
	defer cancel()
	var receipt struct {
		Code       int `json:"code"`
		StatusCode int `json:"StatusCode"`
		ErrorCode  int `json:"errcode"`
	}
	var err error
	if channel.Type == "dingtalk" || channel.Type == "feishu" {
		err = a.CallURL(ctx, address, "", payload, &receipt)
		if err == nil && (receipt.Code != 0 || receipt.StatusCode != 0 || receipt.ErrorCode != 0) {
			err = fmt.Errorf("通知平台拒收（code=%d, status=%d, errcode=%d）", receipt.Code, receipt.StatusCode, receipt.ErrorCode)
		}
	} else {
		err = a.CallURL(ctx, address, secret, payload, nil)
	}
	if err != nil {
		log.Printf("推送看板通知 %s: %v", channel.ID, err)
		return err.Error()
	}
	return ""
}

// eventLabel 把事件类型翻译成中文标签。
func eventLabel(event string) string {
	switch event {
	case "review":
		return "待评审"
	case "failed":
		return "执行失败"
	case "blocked":
		return "被阻塞"
	case "mention":
		return "需要确认"
	}
	return event
}

// workAssigneeLabel 执行器 ID 翻译成可读名称（未登记的执行器原样返回）。
func workAssigneeLabel(assignee string) string {
	if assignee == "" {
		return "平台助手"
	}
	for _, item := range ChatExecutors(context.Background()) {
		if item.ID == assignee {
			return item.Name
		}
	}
	return assignee
}
