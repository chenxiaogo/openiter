package handler

import (
	"openiter/internal/model"
	"openiter/internal/service"
	"openiter/pkg/httpctx"
	"openiter/pkg/util"
)

// Handler 是 HTTP 层入口，嵌入业务服务以复用全部业务方法。
type Handler struct {
	*service.Service
}

func New(svc *service.Service) *Handler { return &Handler{Service: svc} }

type userKey = httpctx.UserKey

type eventPayload = service.EventPayload

type UsableModel = service.UsableModel

type aiProviderTestResult = model.AIProviderTestResult

type (
	RunnerRequest  = service.RunnerRequest
	RunnerResponse = service.RunnerResponse
	LocalExecutor  = service.LocalExecutor
)

var (
	mcpSessions       = &service.MCPSessions
	EnforceDeployment = service.EnforceDeployment
	AgentHub          = service.AgentHub
	BuildChatScopes   = model.BuildChatScopes
	ResolveChatScope  = model.ResolveChatScope
	ChatApprovalMode  = model.ChatApprovalMode
	RunApprovalMode   = model.RunApprovalMode
)

type (
	aiProviderRequest   = model.AIProviderRequest
	aiCodeRequest       = model.AICodeRequest
	aiModelRequest      = model.AIModelRequest
	aiNameRequest       = model.AINameRequest
	aiTokenRequest      = model.AITokenRequest
	aiTokenIDRequest    = model.AITokenIDRequest
	aiRouteGroupRequest = model.AIRouteGroupRequest
	aiUsageMeta         = service.AIUsageMeta
)

type ChatScope = model.ChatScope

func SlicesIndex[T any](items []T, pred func(T) bool) int {
	return service.SlicesIndex(items, pred)
}

var actor = httpctx.Actor

var id = util.ID

var Env = util.Env

// 用户类型与组织角色常量（handler 层直接用，避免散落字符串）。
const (
	UserTypePlatformAdmin    = model.UserTypePlatformAdmin
	UserTypeEnterpriseAdmin  = model.UserTypeEnterpriseAdmin
	UserTypeEnterpriseMember = model.UserTypeEnterpriseMember
	UserTypeConsumer         = model.UserTypeConsumer

	OrgTypePlatform   = model.OrgTypePlatform
	OrgTypeEnterprise = model.OrgTypeEnterprise
	OrgTypePersonal   = model.OrgTypePersonal

	SessionTTL = service.SessionTTL

	OrgRoleOwner  = model.OrgRoleOwner
	OrgRoleAdmin  = model.OrgRoleAdmin
	OrgRoleMember = model.OrgRoleMember
	OrgRoleViewer = model.OrgRoleViewer
)

type (
	Config           = model.Config
	AgentSkill       = model.AgentSkill
	AgentCapability  = model.AgentCapability
	AgentPreset      = model.AgentPreset
	AgentMemory      = model.AgentMemory
	Node             = model.Node
	Workflow         = model.Workflow
	Intent           = model.Intent
	Step             = model.Step
	Event            = model.Event
	Decision         = model.Decision
	Run              = model.Run
	TrialResult      = model.TrialResult
	TrialStep        = model.TrialStep
	TrialTestSet     = model.TrialTestSet
	TrialRequest     = model.TrialRequest
	Data             = model.Data
	Template         = model.Template
	Channel          = model.Channel
	EventRule        = model.EventRule
	EventRecord      = model.EventRecord
	CallbackRecord   = model.CallbackRecord
	ChatSession      = model.ChatSession
	ChatMessage      = model.ChatMessage
	ChatApproval     = model.ChatApproval
	MCPTool          = model.MCPTool
	LocalProject     = model.LocalProject
	MCPRequest       = model.MCPRequest
	MCPResponse      = model.MCPResponse
	ToolCall         = model.ToolCall
	ModelResponse    = model.ModelResponse
	ChatEvent        = model.ChatEvent
	ExecutionLog     = model.ExecutionLog
	ToolCallRecord   = model.ToolCallRecord
	Evidence         = model.Evidence
	MergeRequest     = model.MergeRequest
	MCPServer        = model.MCPServer
	Permission       = model.Permission
	RolePermission   = model.RolePermission
	UsageRecord      = model.UsageRecord
	Rerun            = model.Rerun
	Space            = model.Space
	NotifyDelivery   = model.NotifyDelivery
	LLMProvider      = model.LLMProvider
	LLMAccount       = model.LLMAccount
	LLMBinding       = model.LLMBinding
	LLMModel         = model.LLMModel
	AssistantConfig  = model.AssistantConfig
	GatePolicy       = model.GatePolicy
	Artifact         = model.Artifact
	DraftPR          = model.DraftPR
	Deployment       = model.Deployment
	Audit            = model.Audit
	Quota            = model.Quota
	Workspace        = model.Workspace
	Start            = model.Start
	User             = model.User
	PermissionRule   = model.PermissionRule
	PermissionPolicy = model.PermissionPolicy
	Organization     = model.Organization
	RoleDef          = model.RoleDef
	Invite           = model.Invite
	LocalUser        = model.LocalUser
	NewUserRequest   = service.NewUserRequest
	InvitePreview    = service.InvitePreview
	OrgMember        = model.OrgMember

	AIAccountDTO         = model.AIAccountDTO
	AIProviderDTO        = model.AIProviderDTO
	AIModelAccountDTO    = model.AIModelAccountDTO
	AIModelDTO           = model.AIModelDTO
	AICatalogResponse    = model.AICatalogResponse
	AIProviderRequest    = model.AIProviderRequest
	AICodeRequest        = model.AICodeRequest
	AIBindingRequest     = model.AIBindingRequest
	AIModelRequest       = model.AIModelRequest
	AINameRequest        = model.AINameRequest
	AIProviderTestResult = model.AIProviderTestResult
	AIToken              = model.AIToken
	AITokenDTO           = model.AITokenDTO
	AIUsageLog           = model.AIUsageLog
	AIUsageSummary       = model.AIUsageSummary
	AIRouteGroup         = model.AIRouteGroup
	AIRouteSettings      = model.AIRouteSettings
	AIRouteTemplate      = model.AIRouteTemplate
)

// 路由策略常量（对外文档与前端选项共用同一套命名）。
const (
	RouteStrategySmart    = model.RouteStrategySmart
	RouteStrategyCheap    = model.RouteStrategyCheap
	RouteStrategyFailover = model.RouteStrategyFailover
	RouteStrategyPlan     = model.RouteStrategyPlan
	RouteStrategyFast     = model.RouteStrategyFast
	RouteStrategyEven     = model.RouteStrategyEven
)

var (
	ValidID                = model.ValidID
	OrgTypes               = model.OrgTypes
	RoleNames              = model.RoleNames
	SortedRoles            = model.SortedRoles
	OrgTypeNames           = model.OrgTypeNames
	EnvName                = model.EnvName
	AgentSlug              = model.AgentSlug
	AgentCategories        = model.AgentCategories
	AgentVisibilities      = model.AgentVisibilities
	AgentRuntimes          = model.AgentRuntimes
	SkillTypes             = model.SkillTypes
	Roles                  = model.Roles
	BuildAICatalog         = model.BuildAICatalog
	ProviderByCode         = model.ProviderByCode
	AccountRef             = model.AccountRef
	SplitAccountRef        = model.SplitAccountRef
	AIMaskKey              = model.AIMaskKey
	AIDedup                = model.AIDedup
	NormalizeAICatalog     = model.NormalizeAICatalog
	AIModelNames           = model.AIModelNames
	AIModelByName          = model.AIModelByName
	NewAITokenKey          = model.NewAITokenKey
	BuildAITokenDTOs       = model.BuildAITokenDTOs
	BuildAIUsageSummary    = model.BuildAIUsageSummary
	AIUsageSince           = model.AIUsageSince
	ValidRouteStrategy     = model.ValidRouteStrategy
	ValidateNodes          = model.ValidateNodes
	ResolveNodes           = model.ResolveNodes
	MakeWorkflow           = model.MakeWorkflow
	GatePolicies           = model.GatePolicies
	AllPermissions         = model.AllPermissions
	DefaultRolePermissions = model.DefaultRolePermissions
	NormalizeRoles         = model.NormalizeRoles
	PolicyApplies          = model.PolicyApplies
	ItoaLocal              = model.ItoaLocal
	UserTypes              = model.UserTypes
	UserTypeNames          = model.UserTypeNames
	OrgRoles               = model.OrgRoles
	OrgRoleNames           = model.OrgRoleNames
	TypePermissions        = model.TypePermissions
	OrgMemberKey           = model.OrgMemberKey

	seed              = model.Seed
	validateNodes     = model.ValidateNodes
	makeWorkflow      = model.MakeWorkflow
	allPermissions    = model.AllPermissions
	gatePolicies      = model.GatePolicies
	splitAccountRef   = model.SplitAccountRef
	accountRef        = model.AccountRef
	callbackSign      = service.CallbackSign
	enforceDeployment = service.EnforceDeployment

	CallbackSign   = service.CallbackSign
	VerifyCallback = service.VerifyCallback
	SlicesContains = service.SlicesContains
	DingtalkSign   = service.DingtalkSign
	Endpoint       = service.Endpoint
)
