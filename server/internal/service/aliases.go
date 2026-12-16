package service

import (
	"context"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"

	"openiter/internal/model"
	"openiter/internal/store"
	"openiter/pkg/util"
)

// 类型别名：保持业务代码沿用原有简洁命名，类型定义统一在 internal/model。
type (
	Store            = store.Store
	Config           = model.Config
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
	AssistantSkill   = model.AssistantSkill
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
	ChatScope            = model.ChatScope

	// 账号体系（调用令牌）与用量统计
	AIToken        = model.AIToken
	AITokenDTO     = model.AITokenDTO
	AIUsageLog     = model.AIUsageLog
	AIUsageBucket  = model.AIUsageBucket
	AIUsagePoint   = model.AIUsagePoint
	AIUsageSummary = model.AIUsageSummary

	// 路由组
	AIRouteGroup    = model.AIRouteGroup
	AIRouteSettings = model.AIRouteSettings
	AIRouteTemplate = model.AIRouteTemplate
)

// 路由策略常量，与前端选项、对外文档共用同一套命名。
const (
	RouteStrategySmart    = model.RouteStrategySmart
	RouteStrategyCheap    = model.RouteStrategyCheap
	RouteStrategyFailover = model.RouteStrategyFailover
	RouteStrategyPlan     = model.RouteStrategyPlan
	RouteStrategyFast     = model.RouteStrategyFast
	RouteStrategyEven     = model.RouteStrategyEven
)

// 函数别名：model 层的纯函数保持原名调用。
var (
	ValidID                = model.ValidID
	MakeWorkflow           = model.MakeWorkflow
	ValidateNodes          = model.ValidateNodes
	ResolveNodes           = model.ResolveNodes
	Seed                   = model.Seed
	GatePolicies           = model.GatePolicies
	AllPermissions         = model.AllPermissions
	DefaultRolePermissions = model.DefaultRolePermissions
	PolicyApplies          = model.PolicyApplies
	AIMaskKey              = model.AIMaskKey
	AIDedup                = model.AIDedup
	NormalizeAICatalog     = model.NormalizeAICatalog
	ProviderByCode         = model.ProviderByCode
	AIModelNames           = model.AIModelNames
	AIParseUsage           = model.AIParseUsage
	OrgTypes               = model.OrgTypes
	NormalizeRole          = model.NormalizeRole
	NewLocalUser           = model.NewLocalUser
	NewInvite              = model.NewInvite
	LegacyRoleMap          = model.LegacyRoleMap
	OrgTypeNames           = model.OrgTypeNames
	AIModelByName          = model.AIModelByName
	RouteGroupByName       = model.RouteGroupByName
	RouteModelOrder        = model.RouteModelOrder
	PromptChars            = model.PromptChars
	ModelLatency           = model.ModelLatency
	AIRouteTemplates       = model.AIRouteTemplates
	ValidRouteStrategy     = model.ValidRouteStrategy
	NewAITokenKey          = model.NewAITokenKey
	BuildAITokenDTOs       = model.BuildAITokenDTOs
	BuildAIUsageSummary    = model.BuildAIUsageSummary
	BuildAICatalog         = model.BuildAICatalog
	SplitAccountRef        = model.SplitAccountRef
	AccountRef             = model.AccountRef
	RollbackToVersion      = model.RollbackToVersion
	ItoaLocal              = model.ItoaLocal
	splitAccountRef        = model.SplitAccountRef
	accountRef             = model.AccountRef
	id                     = util.ID

	// 组织（租户）与用户类型
	Roles                  = model.Roles
	UserTypes              = model.UserTypes
	UserTypeNames          = model.UserTypeNames
	OrgRoles               = model.OrgRoles
	OrgRoleNames           = model.OrgRoleNames
	RoleNames              = model.RoleNames
	NewOrganization        = model.NewOrganization
	OrgMemberKey           = model.OrgMemberKey
	NormalizeOrganizations = model.NormalizeOrganizations
	TypePermissions        = model.TypePermissions
)

// 组织模型类型别名（对齐 model，避免 service 内部重复 import）。
type (
	Organization = model.Organization
	OrgMember    = model.OrgMember
	Invite       = model.Invite
)

// 用户类型常量（对齐 model，避免调用方再 import model）。
const (
	UserTypePlatformAdmin    = model.UserTypePlatformAdmin
	UserTypeEnterpriseAdmin  = model.UserTypeEnterpriseAdmin
	UserTypeEnterpriseMember = model.UserTypeEnterpriseMember
	UserTypeConsumer         = model.UserTypeConsumer

	OrgTypePlatform   = model.OrgTypePlatform
	OrgTypeEnterprise = model.OrgTypeEnterprise
	OrgTypePersonal   = model.OrgTypePersonal

	OrgRoleOwner  = model.OrgRoleOwner
	OrgRoleAdmin  = model.OrgRoleAdmin
	OrgRoleMember = model.OrgRoleMember
	OrgRoleViewer = model.OrgRoleViewer
)

// Service 聚合业务依赖，供 Handler 通过嵌入复用全部业务方法。
type Service struct {
	Store                 *store.Store
	Users                 map[string]model.User
	usersMu               sync.RWMutex
	profileCache          sync.Map
	jwtSecret             []byte
	revokedSessions       sync.Map // jti -> 过期时间，仅用于注销黑名单；令牌本身无状态
	loginGuard            sync.Map
	Demo                  bool
	Client                *http.Client
	Shutdown              context.Context
	Permissions           *PermissionService
	approvals             *assistantApprovalBroker
	exportSync            sync.Map
	activePipelines       sync.Map
	chatExecutionMu       sync.Mutex
	chatExecutionCancels  map[string]context.CancelFunc
	chatExecutionProgress sync.Map
	// executionDiffs 保存执行中的工作区基线，前端刷新时按当前状态算一次 diff，执行中也能像 git 一样看改动。
	executionDiffs sync.Map
	// pulse 是工作区级变更广播：每次 Update 成功后推进版本号，
	// 供 /api/work/events 的 SSE 连接唤醒前端刷新角标与指标。
	pulse *pulseHub
}

func New(s *store.Store, users map[string]model.User, demo bool, client *http.Client, shutdown context.Context) *Service {
	svc := &Service{
		Store:       s,
		Users:       users,
		Demo:        demo,
		Client:      client,
		Shutdown:    shutdown,
		Permissions: NewPermissionService(s),
		approvals:   &assistantApprovalBroker{pending: map[uint]*assistantApproval{}},
		pulse:       newPulseHub(),
	}
	svc.jwtSecret = loadJWTSecret(s)
	return svc
}

// loadJWTSecret 优先用部署环境变量，否则复用 SQLite 中持久化的密钥，
// 保证服务重启后已签发的令牌依然有效；两者都没有时生成一次并落库。
func loadJWTSecret(s *store.Store) []byte {
	if raw := strings.TrimSpace(os.Getenv("OPENITER_JWT_SECRET")); raw != "" {
		return []byte(raw)
	}
	if saved, ok := s.Meta("jwt_secret"); ok && saved != "" {
		return []byte(saved)
	}
	secret := randomToken()
	if secret == "" || s.SetMeta("jwt_secret", secret) != nil {
		log.Printf("警告：JWT 密钥持久化失败，本次进程签发的令牌重启后会失效")
	}
	return []byte(secret)
}

func (s *Service) Snapshot() ([]byte, error)         { return s.Store.Snapshot() }
func (s *Service) SnapshotData() (model.Data, error) { return s.Store.SnapshotData() }

// Update 在写入成功后推进工作区版本号：所有实时角标、收件箱与指标刷新
// 都由这一处驱动，避免各业务方法漏发信号。
func (s *Service) Update(fn func(*model.Data) error) error {
	err := s.Store.Update(fn)
	if err == nil {
		s.pulse.Notify()
	}
	return err
}

// SubscribePulse 暴露工作区变更订阅，供 handler 的 SSE 连接使用。
func (s *Service) SubscribePulse() (<-chan uint64, func()) { return s.pulse.Subscribe() }

// PulseVersion 返回当前工作区版本号。
func (s *Service) PulseVersion() uint64 { return s.pulse.Version() }
