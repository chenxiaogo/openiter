package handler

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// rebuildFrameworkWorkflows 用框架的阶段定义重新生成需求/缺陷工作流。
// 这是「框架注册 → 工作流 → 画布 → 运行」链路的同步入口：
// 改完阶段不用手工重建，一键把生成结果写回工作流库（同名覆盖）。
func (a *Handler) rebuildFrameworkWorkflows(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind      string `json:"kind"`
		Overwrite *bool  `json:"overwrite"`
	}
	if !read(w, r, &req) {
		return
	}
	frameworkID := r.PathValue("id")
	overwrite := true
	if req.Overwrite != nil {
		overwrite = *req.Overwrite
	}
	kinds := []string{"requirement", "bug"}
	if kind := strings.TrimSpace(req.Kind); kind != "" {
		if !slices.Contains(kinds, kind) {
			fail(w, 400, "工作项类型无效")
			return
		}
		kinds = []string{kind}
	}
	created, updated := 0, 0
	skipped := []string{}
	flows := []Workflow{}
	err := a.Update(func(data *Data) error {
		framework, exists := data.Configs[frameworkID]
		if !exists || framework.Kind != "framework" || framework.CLIProfile {
			return errors.New("该条目是 CLI 能力模板，不能生成需求/缺陷工作流")
		}
		for _, kind := range kinds {
			flow := MakeWorkflow(framework, kind)
			if err := ValidateNodes(flow.Nodes, data.Configs); err != nil {
				return fmt.Errorf("%s 流程生成失败：%v", kind, err)
			}
			_, exists := data.Workflows[flow.ID]
			if exists && !overwrite {
				skipped = append(skipped, flow.ID)
				continue
			}
			data.Workflows[flow.ID] = flow
			if exists {
				updated++
			} else {
				created++
			}
			flows = append(flows, flow)
		}
		return nil
	})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	a.Audit(actor(r).Name, "framework.workflows.rebuild", frameworkID, "", "", r.Context())
	send(w, 200, map[string]any{
		"created": created, "updated": updated, "skipped": skipped, "workflows": flows,
	})
}
