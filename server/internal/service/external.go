package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"openiter/internal/model"
)

func (a *Service) ExternalEndpoint(kind string) (string, string, error) {
	configName := os.Getenv("OPENITER_" + strings.ToUpper(kind) + "_INTEGRATION")
	if configName == "" {
		return "", "", errors.New(kind + " 集成未配置")
	}
	data, err := a.Data()
	if err != nil {
		return "", "", err
	}
	config := data.Configs[configName]
	if config.Kind != "integration" || config.Endpoint == "" || os.Getenv(config.Endpoint) == "" {
		return "", "", errors.New(kind + " 集成端点未配置")
	}
	return os.Getenv(config.Endpoint), os.Getenv(config.AuthRef), nil
}

func (a *Service) CreateMergeRequest(run Run) (MergeRequest, error) {
	var result MergeRequest
	if os.Getenv("OPENITER_GIT_ENABLED") == "" {
		return result, errors.New("Git 集成未启用")
	}
	address, token, err := a.ExternalEndpoint("GIT")
	if err != nil {
		return result, err
	}
	evidence := []string{}
	for _, item := range run.Steps {
		if item.Status == "completed" && item.Output != "" {
			evidence = append(evidence, "## "+item.Name+"\n\n"+item.Output)
		}
	}
	payload := map[string]any{"action": "create_mr", "draft": true, "runId": run.ID, "title": run.Intent.Title, "sourceBranch": "work/" + run.ID, "targetBranch": "main", "evidence": strings.Join(evidence, "\n\n"), "acceptance": run.Intent.Acceptance}
	revision, patch, err := verifiedPluginSource(run)
	if err != nil {
		return result, err
	}
	if revision != "" {
		payload["sourceRevision"], payload["sourcePatch"] = revision, patch
	}
	var response struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	ctx, cancel := context.WithTimeout(a.Shutdown, 15*time.Second)
	defer cancel()
	if err := a.CallURL(ctx, address, token, payload, &response); err != nil {
		return result, err
	}
	if _, err := Endpoint(response.URL); err != nil || strings.TrimSpace(response.ID) == "" {
		return result, errors.New("Git 适配器没有返回有效的 MR ID 和地址")
	}
	result = MergeRequest{ID: run.ID, RunID: run.ID, PRID: response.ID, Title: run.Intent.Title, SourceBranch: "work/" + run.ID, TargetBranch: "main", Status: "draft", URL: response.URL, Space: run.Space, Created: time.Now().UTC(), Updated: time.Now().UTC()}
	if err := a.Update(func(d *Data) error { d.MergeRequests[result.ID] = result; return nil }); err != nil {
		return result, err
	}
	a.RecordToolCall(run.ID, "apply", "git.create_mr", map[string]any{"branch": result.SourceBranch}, result.URL, 0)
	return result, nil
}

func (a *Service) JenkinsTrigger(ctx context.Context, run Run, step Step, job string) (string, error) {
	if job == "" {
		return "", errors.New("未绑定 Jenkins job")
	}
	if os.Getenv("OPENITER_JENKINS_ENABLED") == "" {
		return "", errors.New("Jenkins 集成未启用")
	}
	address, token, err := a.ExternalEndpoint("JENKINS")
	if err != nil {
		return "", err
	}
	payload := map[string]any{"action": "build", "job": job, "runId": run.ID, "environment": run.Environment, "version": run.ID}
	revision, patch, err := verifiedPluginSource(run)
	if err != nil {
		return "", err
	}
	var sourceDigest string
	if revision != "" {
		sourceDigest = fmt.Sprintf("%x", sha256.Sum256([]byte(patch)))
		payload["sourceRevision"], payload["sourcePatch"], payload["sourceDigest"] = revision, patch, sourceDigest
	}
	type buildResponse struct {
		BuildNumber  int    `json:"buildNumber"`
		URL          string `json:"url"`
		Result       string `json:"result"`
		SourceDigest string `json:"sourceDigest"`
	}
	var response buildResponse
	if err := a.CallURL(ctx, address, token, payload, &response); err != nil {
		return "", err
	}
	output := fmt.Sprintf("Jenkins job %s 构建 #%d\n%s", job, response.BuildNumber, response.URL)
	a.RecordToolCall(run.ID, step.ID, "jenkins.build", map[string]any{"job": job}, output, 0)
	poll := map[string]any{"action": "build_status", "job": job, "runId": run.ID, "buildNumber": response.BuildNumber}
	for {
		switch result := strings.ToUpper(strings.TrimSpace(response.Result)); result {
		case "SUCCESS":
			if sourceDigest != "" && response.SourceDigest != sourceDigest {
				return output, errors.New("Jenkins 未确认构建使用了已验证的 OpenSpec 补丁")
			}
			return output, nil
		case "", "QUEUED", "PENDING", "RUNNING", "BUILDING":
		default:
			return output, fmt.Errorf("Jenkins 构建结束，结果为 %s", result)
		}
		select {
		case <-ctx.Done():
			return output, fmt.Errorf("等待 Jenkins 构建结果超时或已取消：%w", ctx.Err())
		case <-time.After(2 * time.Second):
		}
		response = buildResponse{}
		if err := a.CallURL(ctx, address, token, poll, &response); err != nil {
			return output, fmt.Errorf("查询 Jenkins 构建结果失败：%w", err)
		}
		if response.BuildNumber > 0 {
			poll["buildNumber"] = response.BuildNumber
			if response.URL != "" {
				output = fmt.Sprintf("Jenkins job %s 构建 #%d\n%s", job, response.BuildNumber, response.URL)
			}
		}
	}
}

func (a *Service) RollbackExecute(run Run) (string, error) {
	data, err := a.Data()
	if err != nil {
		return "", err
	}
	env := data.Configs[run.Environment]
	if env.RollbackJob == "" {
		return "", errors.New("环境未配置回滚任务")
	}
	if os.Getenv("OPENITER_JENKINS_ENABLED") == "" {
		return "", errors.New("Jenkins 集成未启用")
	}
	address, token, err := a.ExternalEndpoint("JENKINS")
	if err != nil {
		return "", err
	}
	payload := map[string]any{"action": "rollback", "job": env.RollbackJob, "runId": run.ID, "environment": run.Environment}
	var response struct {
		Version string `json:"version"`
		OK      bool   `json:"ok"`
	}
	ctx, cancel := context.WithTimeout(a.Shutdown, 30*time.Second)
	defer cancel()
	if err := a.CallURL(ctx, address, token, payload, &response); err != nil {
		return "", err
	}
	if !response.OK {
		return "", errors.New("回滚任务执行失败")
	}
	a.RecordToolCall(run.ID, "post-test", "jenkins.rollback", map[string]any{"job": env.RollbackJob}, response.Version, 0)
	return response.Version, nil
}

func (a *Service) TBFetch(rule EventRule) ([]map[string]any, error) {
	if os.Getenv("OPENITER_TB_ENABLED") == "" {
		return nil, errors.New("TB 集成未启用")
	}
	address, token, err := a.ExternalEndpoint("TB")
	if err != nil {
		return nil, err
	}
	payload := map[string]any{"action": "list", "source": rule.Source, "workflowId": rule.WorkflowID}
	var response struct {
		Items []map[string]any `json:"items"`
	}
	ctx, cancel := context.WithTimeout(a.Shutdown, 15*time.Second)
	defer cancel()
	if err := a.CallURL(ctx, address, token, payload, &response); err != nil {
		return nil, err
	}
	return response.Items, nil
}

func (a *Service) TBWriteBack(run Run, target string, dryRun bool) error {
	data, err := a.Data()
	if err != nil {
		return err
	}
	var sourceID string
	for _, event := range data.Events {
		if event.RunID == run.ID && event.Source == "TB" {
			sourceID = event.ID
			break
		}
	}
	if sourceID == "" {
		return nil
	}
	address, token, err := a.ExternalEndpoint("TB")
	if err != nil {
		return err
	}
	payload := map[string]any{"action": "write_back", "dryRun": dryRun, "source": sourceID, "title": run.Intent.Title, "target": target, "runId": run.ID, "environment": run.Environment, "report": run.ID}
	ctx, cancel := context.WithTimeout(a.Shutdown, 12*time.Second)
	defer cancel()
	if err := a.CallURL(ctx, address, token, payload, nil); err != nil {
		return err
	}
	a.RecordToolCall(run.ID, "archive", "tb.write_back", map[string]any{"dryRun": dryRun, "target": target}, "ok", 0)
	return nil
}

func externalValue(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case nil:
		return ""
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

// ingestTBWorkIssue 把 TB 缺陷幂等落到工作看板，保留原始字段供 AI 分析与修复。
func (a *Service) ingestTBWorkIssue(rule EventRule, eventID string, item map[string]any) (model.WorkIssue, bool, error) {
	ownerName := strings.TrimSpace(rule.Owner)
	owner, ok := a.LookupUser(ownerName)
	if !ok {
		owner = model.User{Name: ownerName, Space: rule.Space, Role: "member", Active: true}
	}
	if ownerName == "" {
		return model.WorkIssue{}, false, errors.New("TB 事件规则缺少负责人，请重新保存规则")
	}
	title := strings.TrimSpace(externalValue(item["title"]))
	body := strings.TrimSpace(externalValue(item["description"]))
	if body == "" {
		body = strings.TrimSpace(externalValue(item["body"]))
	}
	acceptance := strings.TrimSpace(externalValue(item["acceptance"]))
	reproduction := strings.TrimSpace(externalValue(item["reproduction"]))
	if reproduction != "" {
		body += "\n\n复现步骤：\n" + reproduction
	}
	if acceptance == "" {
		acceptance = "修复该缺陷，并运行项目配置的自动化测试；测试通过后提交评审。"
	}
	body += "\n\n验收标准：\n" + acceptance
	priority := strings.TrimSpace(externalValue(item["priority"]))
	if priority == "" {
		priority = rule.Priority
	}
	ref := "TB|" + rule.ID + "|" + eventID
	var result model.WorkIssue
	created := false
	err := a.Update(func(data *Data) error {
		if data.WorkIssueDedupe == nil {
			data.WorkIssueDedupe = map[string]string{}
		}
		if existingID := data.WorkIssueDedupe[ref]; existingID != "" {
			if existing, exists := data.WorkIssues[existingID]; exists {
				result = existing
				return nil
			}
		}
		now := time.Now().UTC()
		labels := []string{"TB", "defect", "tb:" + eventID}
		for _, key := range []string{"labels", "tags"} {
			if values, ok := item[key].([]any); ok {
				for _, value := range values {
					if label := externalValue(value); label != "" {
						labels = append(labels, label)
					}
				}
			}
		}
		result = model.WorkIssue{ID: "issue-" + id(), Title: title, Body: body, State: model.IssueBacklog, Priority: priority,
			Assignee: rule.Executor, WorkspaceID: rule.WorkspaceID, Labels: normalizeTriggerLabels(labels), Owner: owner.Name,
			Space: rule.Space, OrgID: owner.OrgID, Triage: !rule.AutoDispatch, MaxAttempts: 2, Created: now, Updated: now}
		if rule.AutoDispatch && result.Assignee != "" {
			result.State = model.IssueTodo
		}
		data.WorkIssues[result.ID] = result
		data.WorkIssueDedupe[ref] = result.ID
		commentID := "comment-" + id()
		data.WorkComments[commentID] = model.WorkComment{ID: commentID, IssueID: result.ID, Author: "TB 同步", Role: "system", Content: "已从 TB 缺陷 " + eventID + " 拉取。执行器需先分析根因、实施修复，再运行项目测试命令。", At: now}
		if result.Triage {
			a.pushWorkInbox(data, result, "mention", "TB 缺陷待分诊："+title, "确认缺陷内容、执行器和项目后再派发。")
		}
		created = true
		return nil
	})
	return result, created, err
}

func (a *Service) TBPoll() {
	data, err := a.Data()
	if err != nil {
		return
	}
	for _, rule := range data.EventRules {
		if !rule.Enabled || rule.Source != "TB" {
			continue
		}
		items, err := a.TBFetch(rule)
		if err != nil {
			a.AppendLog("", "", "tb-poll", err.Error())
			continue
		}
		for _, item := range items {
			eventID := externalValue(item["id"])
			title := strings.TrimSpace(externalValue(item["title"]))
			if eventID == "" || title == "" {
				continue
			}
			if rule.Type == "bug" {
				issue, created, err := a.ingestTBWorkIssue(rule, eventID, item)
				if err != nil {
					a.AppendLog("", "", "tb-poll", err.Error())
					continue
				}
				if created && rule.AutoDispatch && issue.Assignee != "" {
					owner, ok := a.LookupUser(rule.Owner)
					if !ok {
						owner = model.User{Name: rule.Owner, Space: rule.Space, Role: "member", Active: true}
					}
					go func(owner model.User, issueID string) {
						ctx, cancel := context.WithTimeout(a.Shutdown, 45*time.Minute)
						defer cancel()
						if _, err := a.DispatchWorkIssue(ctx, owner, issueID); err != nil {
							_, _ = a.AddWorkComment(owner, issueID, "系统", "system", "自动修复派发失败："+err.Error())
						}
					}(owner, issue.ID)
				}
				continue
			}
			acceptance := externalValue(item["acceptance"])
			if acceptance == "" {
				acceptance = "修复缺陷并通过项目自动化测试。"
			}
			status, runID, err := a.IngestEvent(rule.ID, EventPayload{EventID: eventID, Title: title, Acceptance: acceptance, Description: externalValue(item["description"]), Source: "TB"})
			if err != nil {
				a.AppendLog("", "", "tb-poll", err.Error())
			} else if status == "accepted" {
				go a.Advance(runID)
			}
		}
	}
}

type captureWriter struct {
	header http.Header
	body   strings.Builder
	status int
}

func (c *captureWriter) Header() http.Header {
	if c.header == nil {
		c.header = http.Header{}
	}
	return c.header
}

func (c *captureWriter) Write(p []byte) (int, error) { return c.body.Write(p) }
func (c *captureWriter) WriteHeader(code int)        { c.status = code }
