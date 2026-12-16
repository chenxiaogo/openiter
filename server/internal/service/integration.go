package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

const callbackWindow = 10 * time.Minute

func DingtalkSign(secret, timestamp string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(timestamp + "\n" + secret))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func CallbackSign(secret, timestamp, runID, node, decision, operator string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(strings.Join([]string{timestamp, runID, node, decision, operator}, "|")))
	return hex.EncodeToString(h.Sum(nil))
}

func (a *Service) CallbackBase() string {
	return strings.TrimRight(os.Getenv("OPENITER_PUBLIC_URL"), "/")
}

func (a *Service) BuildCallbackURL(runID, node, decision, operator string) (string, error) {
	base := a.CallbackBase()
	secret := os.Getenv("OPENITER_CALLBACK_SECRET")
	if base == "" || secret == "" {
		return "", errors.New("未配置 OPENITER_PUBLIC_URL 或 OPENITER_CALLBACK_SECRET")
	}
	timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	query := url.Values{}
	query.Set("run_id", runID)
	query.Set("node", node)
	query.Set("decision", decision)
	query.Set("operator", operator)
	query.Set("timestamp", timestamp)
	query.Set("sign", CallbackSign(secret, timestamp, runID, node, decision, operator))
	return base + "/public/callbacks/decision?" + query.Encode(), nil
}

func VerifyCallback(secret string, r *http.Request) (runID, node, decision, operator string, err error) {
	q := r.URL.Query()
	runID, node, decision, operator = q.Get("run_id"), q.Get("node"), q.Get("decision"), q.Get("operator")
	timestamp, sign := q.Get("timestamp"), q.Get("sign")
	if secret == "" || runID == "" || node == "" || decision == "" || operator == "" || timestamp == "" || sign == "" {
		return "", "", "", "", errors.New("回调参数不完整")
	}
	ts, parseErr := strconv.ParseInt(timestamp, 10, 64)
	if parseErr == nil && len(timestamp) >= 13 {
		if time.Since(time.UnixMilli(ts)) > callbackWindow || time.Until(time.UnixMilli(ts)) > time.Minute {
			return "", "", "", "", errors.New("回调已过期")
		}
	} else {
		seconds, secondsErr := strconv.ParseInt(timestamp, 10, 64)
		if secondsErr != nil || time.Since(time.Unix(seconds, 0)) > callbackWindow || time.Until(time.Unix(seconds, 0)) > time.Minute {
			return "", "", "", "", errors.New("回调已过期")
		}
	}
	expected := CallbackSign(secret, timestamp, runID, node, decision, operator)
	if !hmac.Equal([]byte(strings.ToLower(expected)), []byte(strings.ToLower(sign))) {
		return "", "", "", "", errors.New("回调签名无效")
	}
	return
}

func (a *Service) CallURL(ctx context.Context, address, token string, payload any, output any) error {
	address, err := Endpoint(address)
	if err != nil {
		return err
	}
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, body)
	if err != nil {
		return errors.New("无法构造请求")
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := a.Client.Do(req)
	if err != nil {
		return errors.New("请求失败或超时")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if output == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(output)
}

func (a *Service) PushApproval(run Run, step Step) {
	for _, channel := range a.ChannelList() {
		if !channel.Enabled || !SlicesContains(channel.Events, "approval") {
			continue
		}
		address := os.Getenv(channel.URLRef)
		if address == "" {
			continue
		}
		summary := step.Name
		switch step.ID {
		case "g1":
			summary = "方案/根因产物待确认"
		case "g2":
			summary = "测试报告与验收结果待确认"
		case "cr":
			summary = "代码 diff 待评审"
		}
		platformURL := a.CallbackBase()
		if platformURL != "" {
			platformURL += "/?run=" + url.QueryEscape(run.ID) + "#approvals"
		}
		text := fmt.Sprintf("### OpenIter 待审批 · %s\n\n%s\n\n环境：%s\n节点：%s\n操作人：%s\n验收：%s\n%s", summary, run.Intent.Title, run.Environment, step.Name, run.Owner, run.Intent.Acceptance, platformURL)
		secret := os.Getenv(channel.SecretRef)
		var payload map[string]any
		switch channel.Type {
		case "dingtalk":
			payload = map[string]any{"msgtype": "markdown", "markdown": map[string]string{"title": "OpenIter 待审批", "text": text}}
			if approve, err1 := a.BuildCallbackURL(run.ID, step.ID, "approve", "审批人"); err1 == nil && a.Demo && !strings.HasPrefix(step.ID, "prod-") {
				if reject, err2 := a.BuildCallbackURL(run.ID, step.ID, "reject", "审批人"); err2 == nil {
					payload = map[string]any{"msgtype": "actionCard", "actionCard": map[string]any{"title": "OpenIter 待审批", "text": text, "btnOrientation": "1", "btns": []any{
						map[string]string{"title": "通过", "actionURL": approve}, map[string]string{"title": "打回", "actionURL": reject},
					}}}
				}
			}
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
				elements = append(elements, map[string]any{"tag": "action", "actions": []any{map[string]any{"tag": "button", "text": map[string]string{"tag": "plain_text", "content": "打开审批"}, "type": "primary", "url": platformURL}}})
			}
			payload = map[string]any{"msg_type": "interactive", "card": map[string]any{"header": map[string]any{"title": map[string]string{"tag": "plain_text", "content": "OpenIter 待审批"}}, "elements": elements}}
			if secret != "" {
				timestamp := strconv.FormatInt(time.Now().Unix(), 10)
				mac := hmac.New(sha256.New, []byte(timestamp+"\n"+secret))
				payload["timestamp"], payload["sign"] = timestamp, base64.StdEncoding.EncodeToString(mac.Sum(nil))
			}
		default:
			payload = map[string]any{"source": "openiter", "type": "approval_requested", "runId": run.ID, "node": step.ID, "title": run.Intent.Title, "text": text}
		}
		ctx, cancel := context.WithTimeout(a.Shutdown, 8*time.Second)
		var err error
		if channel.Type == "dingtalk" || channel.Type == "feishu" {
			var receipt struct {
				Code       int `json:"code"`
				StatusCode int `json:"StatusCode"`
				ErrorCode  int `json:"errcode"`
			}
			err = a.CallURL(ctx, address, "", payload, &receipt)
			if err == nil && (receipt.Code != 0 || receipt.StatusCode != 0 || receipt.ErrorCode != 0) {
				err = fmt.Errorf("通知平台拒收（code=%d, status=%d, errcode=%d）", receipt.Code, receipt.StatusCode, receipt.ErrorCode)
			}
		} else {
			err = a.CallURL(ctx, address, secret, payload, nil)
		}
		cancel()
		if err != nil {
			log.Printf("推送审批通知 %s: %v", channel.ID, err)
			a.AppendLog(run.ID, step.ID, "notification", channel.Name+"："+err.Error())
		}
	}
}

func (a *Service) ChannelList() []Channel {
	data, err := a.Data()
	if err != nil {
		return nil
	}
	result := make([]Channel, 0, len(data.Channels))
	for _, channel := range data.Channels {
		result = append(result, channel)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func SlicesContains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func SlicesIndex[T any](items []T, pred func(T) bool) int {
	for i, item := range items {
		if pred(item) {
			return i
		}
	}
	return -1
}
