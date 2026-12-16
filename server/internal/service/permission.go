package service

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

type cachedPermissions struct {
	codes     []string
	expiresAt time.Time
}

type PermissionService struct {
	store *Store
	mu    sync.RWMutex
	cache map[string]cachedPermissions // key = user name
}

func NewPermissionService(store *Store) *PermissionService {
	return &PermissionService{store: store, cache: map[string]cachedPermissions{}}
}

const permissionCacheTTL = 2 * time.Minute

func (p *PermissionService) ClearCache() {
	p.mu.Lock()
	p.cache = map[string]cachedPermissions{}
	p.mu.Unlock()
}

// EffectiveCodes 对齐 k8s：超管直接 *，否则角色打底 + 策略规则 first-match-wins。
// 引入用户类型后：平台管理者 = *；企业管理员/成员/C 端用户先取类型基线，
// 企业管理员再叠加岗位角色（同一人可能既是 lead 又是企业管理员）。
func (p *PermissionService) EffectiveCodes(user User) []string {
	if user.Name == "" {
		return nil
	}
	if user.IsPlatformAdmin() || user.Role == "admin" || user.IsSystemAdmin {
		return []string{"*"}
	}
	cacheKey := user.Name + "|" + user.UserType() + "|" + user.OrgID + "|" + user.Role
	p.mu.RLock()
	cached, ok := p.cache[cacheKey]
	p.mu.RUnlock()
	if ok && time.Now().Before(cached.expiresAt) {
		return cached.codes
	}
	codes := p.ComputeCodes(user)
	p.mu.Lock()
	p.cache[cacheKey] = cachedPermissions{codes, time.Now().Add(permissionCacheTTL)}
	p.mu.Unlock()
	return codes
}

func (p *PermissionService) Has(user User, code string) bool {
	if code == "" {
		return true
	}
	if user.Name == "" {
		return false
	}
	if user.IsPlatformAdmin() || user.Role == "admin" || user.IsSystemAdmin {
		return true
	}
	for _, item := range p.EffectiveCodes(user) {
		if item == "*" || item == code {
			return true
		}
	}
	return false
}

// ComputeCodes 计算生效权限：类型基线 + 角色权限（仅企业管理员）+ 策略覆盖。
func (p *PermissionService) ComputeCodes(user User) []string {
	data, err := p.store.SnapshotData()
	if err != nil {
		return nil
	}
	granted := map[string]bool{}
	kind := user.UserType()
	if kind != "" {
		for _, code := range TypePermissions(kind) {
			if code == "*" {
				granted["*"] = true
				continue
			}
			granted[code] = true
		}
		if kind == UserTypeConsumer {
			// C 端用户的能力完全由类型基线决定，不再叠加岗位角色，避免越权。
			return sortedCodes(granted)
		}
	}
	base := data.RolePerms[user.Role]
	for _, code := range base.Codes {
		if code != "*" {
			granted[code] = true
		} else {
			granted["*"] = true
		}
	}
	policies := applicablePolicies(data, user)
	decided := map[string]bool{}
	for _, policy := range policies {
		rules := append([]PermissionRule(nil), policy.Rules...)
		sort.SliceStable(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })
		for _, rule := range rules {
			if rule.PermissionCode == "" || decided[rule.PermissionCode] {
				continue
			}
			decided[rule.PermissionCode] = true
			if strings.EqualFold(rule.Effect, "allow") {
				granted[rule.PermissionCode] = true
			} else {
				delete(granted, rule.PermissionCode)
			}
		}
	}
	return sortedCodes(granted)
}

func sortedCodes(granted map[string]bool) []string {
	codes := make([]string, 0, len(granted))
	for code := range granted {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return codes
}

func (a *Service) HasPermission(user User, code string) bool {
	if a.Permissions == nil {
		return false
	}
	return a.Permissions.Has(user, code)
}

func (a *Service) RecordUsage(space, runID string, minutes, tokens int) {
	if space == "" {
		return
	}
	_ = a.Update(func(d *Data) error {
		item := UsageRecord{ID: id(), Space: space, RunID: runID, RunnerMinutes: minutes, ModelTokens: tokens, At: time.Now().UTC()}
		d.Usage[item.ID] = item
		quota := d.Quotas[space]
		if quota.Space == "" {
			quota = Quota{Space: space, RunnerMinutes: 600, ModelTokens: 2000000, Concurrency: 3}
		}
		quota.UsedMinutes += minutes
		quota.UsedTokens += tokens
		d.Quotas[space] = quota
		return nil
	})
}

func (a *Service) CheckQuota(space string) error {
	data, err := a.Data()
	if err != nil {
		return err
	}
	quota := data.Quotas[space]
	if quota.Space == "" {
		quota = Quota{Space: space, RunnerMinutes: 600, ModelTokens: 2000000, Concurrency: 3}
	}
	active := 0
	for _, run := range data.Runs {
		if run.Space == space && run.Status == "running" {
			active++
		}
	}
	if active >= quota.Concurrency {
		return errors.New("部门并发额度已满，请稍后重试")
	}
	if quota.UsedMinutes >= quota.RunnerMinutes {
		return errors.New("部门 runner 时长额度已用尽")
	}
	return nil
}

// applicablePolicies 返回按优先级排序、且作用于该用户的策略（first-match-wins 的前提）。
func applicablePolicies(data Data, user User) []PermissionPolicy {
	policies := make([]PermissionPolicy, 0, len(data.Policies))
	for _, policy := range data.Policies {
		if policy.Status != "" && policy.Status != "available" {
			continue
		}
		if !PolicyApplies(policy, user) {
			continue
		}
		policies = append(policies, policy)
	}
	sort.SliceStable(policies, func(i, j int) bool {
		if policies[i].Priority != policies[j].Priority {
			return policies[i].Priority < policies[j].Priority
		}
		return policies[i].ID < policies[j].ID
	})
	return policies
}

// Explain 返回每个权限码的来源：identity（身份基线）/ role（岗位角色）/ policy（策略叠加）。
// 前端用它解释「为什么这个账号有这个权限」，减少权限排障成本。
func (p *PermissionService) Explain(user User) map[string][]string {
	sources := map[string][]string{}
	if user.Name == "" {
		return sources
	}
	if user.IsPlatformAdmin() {
		sources["*"] = []string{"identity"}
		return sources
	}
	kind := user.UserType()
	for _, code := range TypePermissions(kind) {
		sources[code] = append(sources[code], "identity")
	}
	if kind == UserTypeConsumer {
		return sources
	}
	data, err := p.store.SnapshotData()
	if err != nil {
		return sources
	}
	for _, code := range data.RolePerms[user.Role].Codes {
		sources[code] = appendUnique(sources[code], "role")
	}
	decided := map[string]bool{}
	for _, policy := range applicablePolicies(data, user) {
		rules := append([]PermissionRule(nil), policy.Rules...)
		sort.SliceStable(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })
		for _, rule := range rules {
			if rule.PermissionCode == "" || decided[rule.PermissionCode] {
				continue
			}
			decided[rule.PermissionCode] = true
			if strings.EqualFold(rule.Effect, "allow") {
				sources[rule.PermissionCode] = appendUnique(sources[rule.PermissionCode], "policy")
			}
		}
	}
	return sources
}

func appendUnique(items []string, value string) []string {
	for _, item := range items {
		if item == value {
			return items
		}
	}
	return append(items, value)
}
