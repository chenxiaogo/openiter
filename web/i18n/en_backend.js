// 后端接口返回的文案（权限目录、角色名、菜单名、常见接口提示）英文对照。
// 这些字符串不在前端源码里，但渲染后同样由 applyDOM 逐节点翻译。
export default {
  // permissionCatalog 分组
  '交付流程': 'Delivery Flow', '智能体与框架': 'Agents & Frameworks',
  '集成与环境': 'Integrations & Environments', '评审与观测': 'Review & Observability',
  '安全与权限': 'Security & Permissions', '组织与成员': 'Organization & Members',
  '支付管控': 'Payment Control', '组织与权限': 'Organization & Permissions',

  // permissionCatalog 权限名
  '创建工作项': 'Create Work Item', '查看工作项': 'View Work Item',
  '重试失败节点': 'Retry Failed Node', '审批工作项': 'Approve Work Item',
  '发布与回滚': 'Release & Rollback', '编辑闸门策略': 'Edit Gate Policy',
  '查看智能体': 'View Agent', '使用已发布智能体': 'Use Published Agent',
  '使用 AI 助手对话': 'Use AI Assistant Chat', '编辑智能体与 AI 配置': 'Edit Agent & AI Config',
  '查看框架': 'View Framework', '编辑框架与配置': 'Edit Framework & Config',
  '编辑工作流模板': 'Edit Workflow Template', '查看集成': 'View Integration',
  '编辑集成与通知': 'Edit Integrations & Notifications', '查看环境': 'View Environment',
  '编辑环境': 'Edit Environment', '查看网关': 'View Gateway', '编辑网关': 'Edit Gateway',
  '编辑网关密钥': 'Edit Gateway Secret', '评审草稿 PR / MR': 'Review Draft PR / MR',
  '合并 PR / MR': 'Merge PR / MR', '查看效能看板': 'View Metrics Board',
  '查看归档报告': 'View Archived Report', '查看审计记录': 'View Audit Log',
  '查看用户': 'View Users', '管理用户': 'Manage Users',
  '查看角色与策略': 'View Roles & Policies', '管理角色与策略': 'Manage Roles & Policies',
  '查看组织': 'View Organization', '管理组织': 'Manage Organization',
  '查看成员': 'View Members', '管理成员': 'Manage Members',
  '审批工作流': 'Approve Workflow', '查看看板': 'View Board', '创建知识库': 'Create Knowledge Base',
  '编辑支付配置': 'Edit Payment Config', '查看支付记录': 'View Payment Records',

  // 角色与身份（后端 RoleDef / RoleNames）
  '平台管理员': 'Platform Admin', '负责人': 'Owner', '管理员': 'Admin',
  '成员': 'Member', '只读成员': 'Read-only Member', '自定义': 'Custom',
  '内置角色': 'Built-in Role', '自定义角色': 'Custom Role',

  // 权限页前端遗漏文案
  '身份决定数据范围，角色决定操作能力；策略可按用户或租户再叠加覆盖。': 'Identity determines data scope, role determines actions; policies add per-user or per-tenant allow/deny rules on top.',
  '查看身份差异': 'View Identity Differences',
  '你没有修改角色权限的权限。': 'You do not have permission to change role permissions.',
  '基线': 'Baseline', '撤销': 'Revoke', ' 项权限': ' permissions', ' · 内置角色': ' · Built-in Role',
  ' · 自定义角色': ' · Custom Role', ' 位成员': ' members', ' 项': ' items',
  '该角色拥有通配符 *，默认全部权限；取消勾选后落为显式清单。': 'This role has a wildcard (*) and all permissions by default; uncheck it to use an explicit list.',
  '，默认全部权限；取消勾选后落为显式清单。': ', all permissions by default; uncheck to use an explicit list.',
  '生成一次性链接，被邀请人自己设置密码，7 天内有效；管理员不接触成员密码。': 'Generate a one-time link; the invitee sets their own password. Valid for 7 days; admins never see member passwords.',

  // 常见后端接口提示（toast / 错误）
  '操作成功': 'Done', '操作失败': 'Operation failed',
  '参数错误': 'Invalid parameters', '没有权限': 'Permission denied',
  '对象不存在': 'Not found', '资源不存在': 'Resource not found',
  '服务器内部错误': 'Internal server error', '服务内部错误，请查看后端日志': 'Internal error; check server logs',
  '登录已过期，请重新登录': 'Session expired, please sign in again',
  '请先登录': 'Please sign in first', '请求格式错误': 'Invalid request format',
  '缺少权限': 'Permission denied', '名称不能为空': 'Name cannot be empty',
  '名称已存在': 'Name already exists', 'ID 已存在': 'ID already exists',
  '保存成功': 'Saved successfully', '删除成功': 'Deleted successfully',
  '创建成功': 'Created successfully', '更新成功': 'Updated successfully',
  '确认删除？': 'Delete?', '不可恢复': 'Cannot be undone',

  // token 级兜底：动态数量串按空格拆词后命中
  '位成员使用': 'members using', '项权限': 'permissions', '项': 'items',
  '内置角色': 'Built-in Role', '测试失败节点': 'Test Failed Node',
  '编辑智能体与配置': 'Edit Agent & Config', '使用AI助手对话': 'Use AI Assistant Chat',
  '编辑智能体与AI配置': 'Edit Agent & AI Config',
}
