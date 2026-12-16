package service

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"openiter/internal/model"
)

// ---------------------------------------------------------------------------
// 渠道建单（对齐 Multica channel triggers）：外部系统（IM 机器人、CI、监控告警）
// 通过带密钥的公开 webhook 把事件转成看板 Issue。落到 backlog 并标记 triage，
// 由人确认后派发执行，避免脏输入直接烧执行器。
// ---------------------------------------------------------------------------

// WorkChannelTrigger 引用 model 层定义（Data 存储要求类型在 model 包）。
type WorkChannelTrigger = model.WorkChannelTrigger

// WorkChannelTriggerInput 是保存接入规则的入参。
type WorkChannelTriggerInput struct {
	Name            string   `json:"name"`
	Source          string   `json:"source"`
	DefaultAssignee string   `json:"defaultAssignee"`
	DefaultLabels   []string `json:"defaultLabels"`
	AutoDispatch    bool     `json:"autoDispatch"`
	NotifyChannelID string   `json:"notifyChannelId"`
	Enabled         bool     `json:"enabled"`
}

// normalizeTriggerLabels 去空去重标签。
func normalizeTriggerLabels(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, item := range in {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

// WorkChannelTriggers 返回当前用户可见的渠道接入规则。
func (a *Service) WorkChannelTriggers(user model.User) ([]WorkChannelTrigger, error) {
	data, err := a.Data()
	if err != nil {
		return nil, err
	}
	list := make([]WorkChannelTrigger, 0, len(data.WorkChannelTriggers))
	for _, item := range data.WorkChannelTriggers {
		if item.Space == user.Space && item.OrgID == user.OrgID {
			list = append(list, item)
		}
	}
	return list, nil
}

// SaveWorkChannelTrigger 新建或更新接入规则；重置密钥用显式动作，避免误清。
func (a *Service) SaveWorkChannelTrigger(user model.User, key string, in WorkChannelTriggerInput, resetKey bool) (WorkChannelTrigger, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len([]rune(in.Name)) > 80 {
		return WorkChannelTrigger{}, errors.New("请填写 1-80 字的渠道名称")
	}
	in.Source = strings.TrimSpace(in.Source)
	in.DefaultAssignee = strings.TrimSpace(in.DefaultAssignee)
	in.NotifyChannelID = strings.TrimSpace(in.NotifyChannelID)
	in.DefaultLabels = normalizeTriggerLabels(in.DefaultLabels)
	if in.AutoDispatch && in.DefaultAssignee == "" {
		return WorkChannelTrigger{}, errors.New("自动派发需要先指定默认执行器")
	}
	var result WorkChannelTrigger
	err := a.Update(func(data *Data) error {
		now := time.Now().UTC()
		if data.WorkChannelTriggers == nil {
			data.WorkChannelTriggers = map[string]WorkChannelTrigger{}
		}
		item, exists := data.WorkChannelTriggers[key]
		if key != "" && (!exists || item.Space != user.Space || item.OrgID != user.OrgID) {
			return errors.New("渠道接入不存在")
		}
		if !exists {
			item = WorkChannelTrigger{ID: "trigger-" + id(), Key: newTriggerKey(), Owner: user.Name, Space: user.Space, OrgID: user.OrgID, Created: now}
		}
		item.Name, item.Source, item.DefaultAssignee = in.Name, in.Source, in.DefaultAssignee
		item.DefaultLabels, item.AutoDispatch, item.Enabled = in.DefaultLabels, in.AutoDispatch, in.Enabled
		item.NotifyChannelID = in.NotifyChannelID
		if resetKey {
			item.Key = newTriggerKey()
		}
		item.Updated = now
		data.WorkChannelTriggers[item.ID] = item
		result = item
		return nil
	})
	return result, err
}

// DeleteWorkChannelTrigger 删除接入规则。
func (a *Service) DeleteWorkChannelTrigger(user model.User, key string) error {
	return a.Update(func(data *Data) error {
		item, exists := data.WorkChannelTriggers[key]
		if !exists || item.Space != user.Space || item.OrgID != user.OrgID {
			return errors.New("渠道接入不存在")
		}
		delete(data.WorkChannelTriggers, key)
		return nil
	})
}

// RotateWorkChannelTriggerKey 重置建单密钥：旧 URL 立即失效。
func (a *Service) RotateWorkChannelTriggerKey(user model.User, key string) (WorkChannelTrigger, error) {
	var result WorkChannelTrigger
	err := a.Update(func(data *Data) error {
		item, exists := data.WorkChannelTriggers[key]
		if !exists || item.Space != user.Space || item.OrgID != user.OrgID {
			return errors.New("渠道接入不存在")
		}
		item.Key = newTriggerKey()
		item.Updated = time.Now().UTC()
		data.WorkChannelTriggers[key] = item
		result = item
		return nil
	})
	return result, err
}

// newTriggerKey 生成 128bit 随机密钥，够防猜也够短。
func newTriggerKey() string {
	return "wct-" + id() + id()
}

// TriggerWorkIssuePayload 是外部 webhook 的建单载荷。
type TriggerWorkIssuePayload struct {
	Title       string   `json:"title"`
	Body        string   `json:"body"`
	Priority    string   `json:"priority"`
	Labels      []string `json:"labels"`
	Assignee    string   `json:"assignee"`
	ExternalRef string   `json:"externalRef"`
	// Group 指定建单归属的业务线；留空回落默认业务线。
	Group string `json:"group"`
}

// parseTriggerPayload 兼容两类入口：直接 JSON，或表单/查询串里带 payload=JSON
// （钉钉/飞书机器人常把数据塞在一个字段里转发）。
func parseTriggerPayload(raw []byte) (TriggerWorkIssuePayload, error) {
	var payload TriggerWorkIssuePayload
	if err := json.Unmarshal(raw, &payload); err == nil && strings.TrimSpace(payload.Title) != "" {
		return payload, nil
	}
	var wrapper struct {
		Payload string `json:"payload"`
	}
	if err := json.Unmarshal(raw, &wrapper); err == nil && wrapper.Payload != "" {
		if err := json.Unmarshal([]byte(wrapper.Payload), &payload); err == nil && strings.TrimSpace(payload.Title) != "" {
			return payload, nil
		}
	}
	return payload, errors.New("事件缺少 title，无法建单")
}

// CreateWorkIssueFromTrigger 校验密钥后建单。幂等键 externalRef：同一外部事件重复
// 推送不会重复建单，而是追加一条评论说明重复。
func (a *Service) CreateWorkIssueFromTrigger(ctx context.Context, triggerID, key string, payload TriggerWorkIssuePayload, source string) (model.WorkIssue, error) {
	data, err := a.Data()
	if err != nil {
		return model.WorkIssue{}, err
	}
	trigger, exists := data.WorkChannelTriggers[triggerID]
	if !exists || !trigger.Enabled {
		return model.WorkIssue{}, errors.New("渠道接入不存在或已停用")
	}
	if subtle.ConstantTimeCompare([]byte(trigger.Key), []byte(strings.TrimSpace(key))) != 1 {
		return model.WorkIssue{}, errors.New("建单密钥无效")
	}
	title := strings.TrimSpace(payload.Title)
	if title == "" || len([]rune(title)) > 120 {
		return model.WorkIssue{}, errors.New("请填写 1-120 字的任务标题")
	}
	owner, _ := a.LookupUser(trigger.Owner)
	issueOwner := owner
	issueOwner.Name = trigger.Owner
	// 目录里的用户可能已被删；兜底一个仅带空间信息的影子身份，保证归属与可见性成立。
	if _, ok := a.LookupUser(trigger.Owner); !ok {
		issueOwner = model.User{Name: trigger.Owner, Space: trigger.Space, OrgID: trigger.OrgID, Active: true}
	}
	labels := normalizeTriggerLabels(append(append([]string{}, trigger.DefaultLabels...), payload.Labels...))
	assignee := trigger.DefaultAssignee
	if requested := strings.TrimSpace(payload.Assignee); requested != "" {
		assignee = requested
	}
	var dedupeKey string
	if ref := strings.TrimSpace(payload.ExternalRef); ref != "" {
		dedupeKey = trigger.ID + "|" + ref
	}

	var result model.WorkIssue
	err = a.Update(func(d *Data) error {
		now := time.Now().UTC()
		// 幂等：同一外部引用已建过单则直接复用。
		if dedupeKey != "" && d.WorkIssueDedupe != nil {
			if existing, ok := d.WorkIssueDedupe[dedupeKey]; ok {
				if issue, exists := d.WorkIssues[existing]; exists {
					d.WorkComments["comment-"+id()] = model.WorkComment{ID: "comment-" + id(), IssueID: existing, Author: "系统", Role: "system", Content: "外部事件重复推送（" + source + "），未重复建单。", At: now}
					result = issue
					// 重复推送也计入渠道触发次数：统计口径是「收到的事件数」。
					trigger.LastEvent, trigger.Events, trigger.Updated = now.Format(time.RFC3339), trigger.Events+1, now
					d.WorkChannelTriggers[trigger.ID] = trigger
					return nil
				}
			}
		}
		group := strings.TrimSpace(payload.Group)
		if group == "" {
			group = defaultWorkGroup
		}
		issue := model.WorkIssue{
			ID: "issue-" + id(), Title: title, Body: strings.TrimSpace(payload.Body),
			State: model.IssueBacklog, Priority: strings.TrimSpace(payload.Priority),
			Assignee: assignee, Labels: labels, Group: group,
			Owner: trigger.Owner, Space: trigger.Space, OrgID: trigger.OrgID,
			// 外部输入未经人确认，标 triage 拒绝自动执行；允许派发时才放开。
			Triage:      !trigger.AutoDispatch,
			MaxAttempts: 2, Created: now, Updated: now,
		}
		d.WorkIssues[issue.ID] = issue
		d.WorkComments["comment-"+id()] = model.WorkComment{ID: "comment-" + id(), IssueID: issue.ID, Author: "系统", Role: "system", Content: "来自渠道「" + trigger.Name + "」的建单（" + source + "）。", At: now}
		if dedupeKey != "" {
			if d.WorkIssueDedupe == nil {
				d.WorkIssueDedupe = map[string]string{}
			}
			d.WorkIssueDedupe[dedupeKey] = issue.ID
		}
		if issue.Assignee != "" && issue.State == model.IssueBacklog && !issue.Triage {
			issue.State = model.IssueTodo
			d.WorkIssues[issue.ID] = issue
		}
		if issue.Triage {
			a.pushWorkInbox(d, issue, "mention", "渠道建单待确认："+issue.Title, "来自 "+trigger.Name+"，确认后接受并派发。")
		}
		// 记录渠道触发统计。
		trigger.LastEvent, trigger.Events, trigger.Updated = now.Format(time.RFC3339), trigger.Events+1, now
		d.WorkChannelTriggers[trigger.ID] = trigger
		result = issue
		return nil
	})
	if err != nil {
		return model.WorkIssue{}, err
	}
	// 自动派发：AutoDispatch 且配置了执行器时建单即跑。
	if trigger.AutoDispatch && result.Assignee != "" && !result.Triage {
		go func(issue model.WorkIssue) {
			dispatchCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, _ = a.DispatchWorkIssue(dispatchCtx, issueOwner, issue.ID)
		}(result)
	}
	return result, nil
}

// ---------------------------------------------------------------------------
// Handler 侧的公开 webhook：密钥在路径里，不需要登录会话。
// ---------------------------------------------------------------------------

// TriggerWorkIssueViaWebhook 是 handler 调用的入口：校验 + 建单 + 记录来源。
func (a *Service) TriggerWorkIssueViaWebhook(ctx context.Context, triggerID, key string, body []byte, source string) (model.WorkIssue, error) {
	payload, err := parseTriggerPayload(body)
	if err != nil {
		return model.WorkIssue{}, err
	}
	if source == "" {
		source = "webhook"
	}
	return a.CreateWorkIssueFromTrigger(ctx, triggerID, key, payload, source)
}
