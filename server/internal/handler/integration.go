package handler

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

func (a *Handler) publicCallback(w http.ResponseWriter, r *http.Request) {
	secret := os.Getenv("OPENITER_CALLBACK_SECRET")
	runID, node, decision, operator, err := VerifyCallback(secret, r)
	if err != nil {
		callbackPage(w, false, "审批链接无效："+err.Error())
		return
	}
	if decision != "approve" && decision != "reject" {
		callbackPage(w, false, "未知审批操作")
		return
	}
	duplicate, err := a.applyExternalDecision(runID, node, decision, operator)
	if err != nil {
		callbackPage(w, false, err.Error())
		return
	}
	if duplicate {
		callbackPage(w, true, "该审批已处理，未重复执行")
		return
	}
	callbackPage(w, true, "审批已记录："+decision)
}

func (a *Handler) applyExternalDecision(runID, node, decision, operator string) (bool, error) {
	user := a.Users[operator]
	if !a.Demo && !a.HasPermission(user, "work:approve") {
		return false, errors.New("审批人未绑定审批权限")
	}
	key := strings.Join([]string{runID, node, decision, operator}, "|")
	var result Run
	err := a.Update(func(d *Data) error {
		if _, exists := d.Callbacks[key]; exists {
			return nil
		}
		run := d.Runs[runID]
		index := slices.IndexFunc(run.Steps, func(s Step) bool { return s.ID == node && s.Status == "waiting" })
		if run.Status != "waiting" || index < 0 {
			return errors.New("运行或节点无需审批")
		}
		if operator == run.Owner || strings.HasPrefix(node, "prod-") {
			return errors.New("请由有权限的独立审批人在工作台处理")
		}
		if !a.Demo && user.Space != run.Space {
			return errors.New("审批人未绑定该空间")
		}
		step := &run.Steps[index]
		step.Status, run.Status = "completed", "running"
		step.Finished = time.Now().UTC()
		approved := decision == "approve"
		if !approved {
			step.Status, run.Status = "rejected", "rejected"
			step.Error = "卡片打回"
		}
		run.Decisions = append(run.Decisions, Decision{Node: node, Actor: operator, Approved: approved, Reason: "审批卡片", At: step.Finished})
		run.Record(node, "审批卡片由 "+operator+" "+decision)
		d.Runs[runID] = run
		d.Callbacks[key] = CallbackRecord{Key: key, Actor: operator, At: step.Finished}
		result = run
		return nil
	})
	if err != nil || result.ID == "" {
		return err == nil, err
	}
	if result.Status == "rejected" {
		go a.FinishRun(result)
	} else {
		go a.Advance(result.ID)
	}
	return false, nil
}

func callbackPage(w http.ResponseWriter, ok bool, message string) {
	status := "失败"
	if ok {
		status = "成功"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, fmt.Sprintf(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>OpenIter 审批%s</title><main><h1>审批%s</h1><p>%s</p><a href="/#approvals">打开审批中心</a></main></html>`, status, status, html.EscapeString(message)))
}

func (a *Handler) saveChannel(w http.ResponseWriter, r *http.Request) {
	if actor(r).Role != "admin" {
		fail(w, 403, "管理员才能配置通知渠道")
		return
	}
	var c Channel
	if !read(w, r, &c) {
		return
	}
	if !ValidID.MatchString(c.ID) || c.ID != r.PathValue("id") || !SlicesContains([]string{"dingtalk", "feishu", "webhook"}, c.Type) {
		fail(w, 400, "渠道信息无效")
		return
	}
	// 事件类型：approval（工作流审批）与 work（看板评审/失败/确认），其余值视为无效。
	for _, event := range c.Events {
		if !SlicesContains([]string{"approval", "work"}, event) {
			fail(w, 400, "事件类型无效："+event)
			return
		}
	}
	if !ValidID.MatchString(c.URLRef) || (c.SecretRef != "" && !ValidID.MatchString(c.SecretRef)) {
		fail(w, 400, "端点或密钥须使用环境变量名引用")
		return
	}
	_ = a.Update(func(d *Data) error { d.Channels[c.ID] = c; return nil })
	send(w, 200, c)
}

func (a *Handler) saveEventRule(w http.ResponseWriter, r *http.Request) {
	if !a.HasPermission(actor(r), "integration:edit") {
		fail(w, 403, "缺少权限：integration:edit")
		return
	}
	var rule EventRule
	if !read(w, r, &rule) {
		return
	}
	if !ValidID.MatchString(rule.ID) || rule.ID != r.PathValue("id") || !SlicesContains([]string{"TB", "jenkins", "webhook"}, rule.Source) || !SlicesContains([]string{"bug", "requirement"}, rule.Type) {
		fail(w, 400, "事件规则无效")
		return
	}
	if rule.SecretRef != "" && !ValidID.MatchString(rule.SecretRef) {
		fail(w, 400, "签名密钥须使用环境变量名引用")
		return
	}
	rule.Space = actor(r).Space
	rule.Owner = actor(r).Name
	if rule.AutoDispatch {
		if rule.Type != "bug" || strings.TrimSpace(rule.WorkspaceID) == "" || strings.TrimSpace(rule.Executor) == "" {
			fail(w, 400, "TB 缺陷自动修复需要选择项目和 CLI 执行器")
			return
		}
		project, projectErr := a.SelectedChatProject(actor(r), rule.WorkspaceID)
		if projectErr != nil || len(project.TestCommand) == 0 {
			fail(w, 400, "自动修复项目必须配置自动化测试命令")
			return
		}
	}
	err := a.Update(func(d *Data) error {
		previous := d.EventRules[rule.ID]
		if previous.Space != "" && previous.Space != rule.Space {
			return errors.New("事件规则 ID 已被其他空间使用")
		}
		if d.Workflows[rule.WorkflowID].Type != rule.Type || d.Configs[rule.Environment].Kind != "environment" {
			return errors.New("请选择与事件类型匹配的工作流及有效环境")
		}
		rule.LastEvent = previous.LastEvent
		d.EventRules[rule.ID] = rule
		return nil
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	send(w, 200, rule)
}

func (a *Handler) publicEvent(w http.ResponseWriter, r *http.Request) {
	ruleID := r.PathValue("id")
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取事件规则失败")
		return
	}
	rule := data.EventRules[ruleID]
	if !rule.Enabled {
		fail(w, 404, "事件规则未启用")
		return
	}
	secret := os.Getenv(rule.SecretRef)
	if secret == "" && (!a.Demo || rule.SecretRef != "") {
		fail(w, 401, "事件规则未配置可用的签名密钥")
		return
	}
	if secret != "" {
		sign := r.Header.Get("X-OpenIter-Signature")
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
		if err != nil {
			fail(w, 400, "读取事件失败")
			return
		}
		h := hmac.New(sha256.New, []byte(secret))
		_, _ = h.Write(body)
		if !hmac.Equal([]byte(hex.EncodeToString(h.Sum(nil))), []byte(sign)) {
			fail(w, 401, "事件签名无效")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	var payload eventPayload
	if !read(w, r, &payload) {
		return
	}
	if payload.EventID == "" || payload.Title == "" || payload.Acceptance == "" {
		fail(w, 400, "事件缺少 event_id、title 或 acceptance")
		return
	}
	status, runID, err := a.IngestEvent(ruleID, payload)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if status == "duplicate" {
		send(w, 200, map[string]string{"status": "duplicate"})
		return
	}
	send(w, 201, map[string]string{"runId": runID, "status": "accepted"})
	go a.Advance(runID)
}

func (a *Handler) feishuCallback(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		fail(w, 400, "读取回调失败")
		return
	}
	secret := os.Getenv("OPENITER_FEISHU_SECRET")
	if secret == "" && !a.Demo {
		fail(w, 401, "飞书回调未配置签名密钥")
		return
	}
	if secret != "" {
		timestamp := r.Header.Get("X-Lark-Request-Timestamp")
		nonce := r.Header.Get("X-Lark-Request-Nonce")
		signature := r.Header.Get("X-Lark-Signature")
		h := hmac.New(sha256.New, []byte(timestamp+"\n"+nonce+"\n"+secret))
		_, _ = h.Write(body)
		if !hmac.Equal([]byte(hex.EncodeToString(h.Sum(nil))), []byte(signature)) {
			fail(w, 401, "飞书回调验签失败")
			return
		}
	}
	var payload struct {
		Action   map[string]string `json:"action"`
		RunID    string            `json:"runId"`
		Node     string            `json:"node"`
		Decision string            `json:"decision"`
		Operator string            `json:"operator"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fail(w, 400, "回调格式无效")
		return
	}
	if payload.RunID == "" || payload.Node == "" || payload.Decision == "" {
		fail(w, 400, "回调参数不完整")
		return
	}
	if payload.Operator == "" {
		payload.Operator = "飞书用户"
	}
	if payload.Decision != "approve" && payload.Decision != "reject" {
		fail(w, 400, "未知审批操作")
		return
	}
	if _, err := a.applyExternalDecision(payload.RunID, payload.Node, payload.Decision, payload.Operator); err != nil {
		fail(w, 409, err.Error())
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}
