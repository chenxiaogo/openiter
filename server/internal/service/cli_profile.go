package service

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"openiter/internal/model"
)

// InstallCLIProfileCapabilities installs a CLI profile's selected MCP and Skills into a project.
func (a *Service) InstallCLIProfileCapabilities(user model.User, profileID, targetID, projectDir string) error {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return nil
	}
	data, err := a.Data()
	if err != nil {
		return err
	}
	profile, exists := data.Configs[profileID]
	if !exists || profile.Kind != "framework" || !profile.CLIProfile {
		return errors.New("CLI 能力模板不存在")
	}
	if profile.OrgID != "" && profile.OrgID != user.OrgID {
		return errors.New("无权使用其他组织的 CLI 能力模板")
	}
	return a.installSelectedCLICapabilities(&data, profile.MCPServerIDs, profile.SkillIDs, targetID, projectDir, "模板")
}

// InstallAgentCapabilities installs the bound MCP and Skills from one or more Agents.
func (a *Service) InstallAgentCapabilities(user model.User, agentID, targetID, projectDir string) error {
	return a.InstallAgentCapabilitiesForIssue(user, []string{agentID}, targetID, projectDir)
}

// agentToolMCPIDs 从 Agent 的「工具白名单」里提取引用的 MCP 服务 ID。
//
// 普通 Agent 的内部工具配在 tools 字段（形如 `mcpId.toolName` / `mcpId/toolName`），
// 而 mcpServerIds 只用于 CLI 能力模板；前端 agentResourceLinks / mcpLinks 也按 tools
// 判断 Agent 用到了哪些 MCP。任务执行下发能力时必须把白名单里引用的 MCP 服务一并带上，
// 否则用户在智能体里配好的工具根本到不了执行器。
func agentToolMCPIDs(agent model.Config, servers map[string]model.MCPServer) []string {
	seen := map[string]bool{}
	ids := make([]string, 0, len(agent.Tools))
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		if _, ok := servers[id]; !ok {
			return
		}
		seen[id] = true
		ids = append(ids, id)
	}
	for _, tool := range agent.Tools {
		tool = strings.TrimSpace(tool)
		if tool == "" {
			continue
		}
		// 直接写 MCP 服务 ID（整服务放行）。
		add(tool)
		// mcpId.toolName / mcpId/toolName：按前缀取 MCP 服务。
		if i := strings.IndexAny(tool, "./"); i > 0 {
			add(tool[:i])
		}
	}
	return ids
}

func (a *Service) InstallAgentCapabilitiesForIssue(user model.User, agentIDs []string, targetID, projectDir string) error {
	data, err := a.Data()
	if err != nil {
		return err
	}
	mcpSet, skillSet := map[string]bool{}, map[string]bool{}
	for _, rawID := range agentIDs {
		agentID := strings.TrimSpace(rawID)
		if agentID == "" {
			continue
		}
		agent, exists := data.Configs[agentID]
		if !exists || agent.Kind != "agent" {
			return fmt.Errorf("Agent 配置「%s」不存在", agentID)
		}
		if agent.OrgID != "" && agent.OrgID != user.OrgID {
			return errors.New("无权使用其他组织的 Agent")
		}
		for _, id := range agent.MCPServerIDs {
			mcpSet[id] = true
		}
		// 普通 Agent 配在工具白名单里的内部工具也要传递。
		for _, id := range agentToolMCPIDs(agent, data.MCPServers) {
			mcpSet[id] = true
		}
		for _, id := range agent.SkillIDs {
			skillSet[id] = true
		}
	}
	mcpIDs, skillIDs := make([]string, 0, len(mcpSet)), make([]string, 0, len(skillSet))
	for id := range mcpSet {
		mcpIDs = append(mcpIDs, id)
	}
	for id := range skillSet {
		skillIDs = append(skillIDs, id)
	}
	return a.installSelectedCLICapabilities(&data, mcpIDs, skillIDs, targetID, projectDir, "所选 Agent")
}

func (a *Service) installSelectedCLICapabilities(data *Data, mcpIDs, skillIDs []string, targetID, projectDir, source string) error {
	if len(mcpIDs) == 0 && len(skillIDs) == 0 {
		return nil
	}
	targetID = normalizeChatExecutorID(targetID)
	if exportTarget(targetID).ID == "" {
		return fmt.Errorf("当前 CLI（%s）不支持 MCP / Skills 能力下发", targetID)
	}
	selectedMCP := make(map[string]bool, len(mcpIDs))
	for _, id := range mcpIDs {
		server, ok := data.MCPServers[id]
		if !ok || !server.Enabled {
			return fmt.Errorf("%s 绑定的 MCP「%s」不存在或未启用", source, id)
		}
		selectedMCP[id] = true
	}
	selectedSkills := make(map[string]bool, len(skillIDs))
	for _, id := range skillIDs {
		found := false
		for _, skill := range data.Assistant.Skills {
			if skill.ID == id && skill.Enabled && strings.TrimSpace(skill.Content) != "" {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%s 绑定的 Skill「%s」不存在或未启用", source, id)
		}
		selectedSkills[id] = true
	}

	servers, skills, _, _ := a.exportSources(data)
	servers = slices.DeleteFunc(servers, func(item exportMCP) bool { return !selectedMCP[item.ID] })
	skills = slices.DeleteFunc(skills, func(item exportSkill) bool { return !selectedSkills[item.ID] })
	if len(servers) == 0 && len(skills) == 0 {
		return nil
	}
	var files []model.ExportFile
	if targetID == "codex" {
		files = renderCodexFiles(servers, skills, nil)
	} else {
		files = renderJSONFiles(targetID, servers, skills)
	}
	if len(servers) == 0 && len(files) > 0 {
		files = files[1:]
	}
	files = slices.DeleteFunc(files, func(file model.ExportFile) bool { return file.Path == "OPENITER-README.md" })
	if len(files) == 0 {
		return nil
	}
	_, err := InstallFiles(targetID, "project", projectDir, files)
	return err
}
