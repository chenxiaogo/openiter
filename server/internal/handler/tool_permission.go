package handler

import "openiter/internal/model"

// internalToolPermission 返回内置工具所需的权限码；空表示登录即可用。
//
// 对齐 k8s 运维助手的「工具 → 权限码」口径，把此前只按「是否 C 端用户」放行的
// 运维主机与本机项目工具也纳入 RBAC，避免助手绕过 REST 接口的权限校验：
//   - /api/agent/exec 要求 integration:edit，助手里的 openiter_exec_host 也应一致；
//   - 主机与项目都按「查看 → :view、执行/写入 → :edit/:create」拆分，
//     只读账号能看日志与目录，却不能落命令、改文件。
//
// 权限码与「工具停用」界面共用 model.AssistantToolCatalog 一份数据，避免展示与实际校验漂移。
func internalToolPermission(name string) string {
	return model.AssistantToolPermission(name)
}

// canUseInternalTool 判断当前身份是否可以使用某个内置工具。
// 未登记权限码的工具（如看板、平台工具）由各自的既有校验负责，这里直接放行。
func (a *Handler) canUseInternalTool(user User, name string) bool {
	code := internalToolPermission(name)
	return code == "" || a.HasPermission(user, code)
}
