package handler

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"openiter/internal/model"
)

// audits 返回当前空间的审计记录，按时间倒序。
// 只有 audit:view 权限（管理员/超管）能查看；空 space 的平台级记录与当前空间记录可见，
// 其余租户的记录一律过滤，避免跨租户泄露操作历史。
func (a *Handler) audits(w http.ResponseWriter, r *http.Request) {
	if !a.requirePermission(w, r, "audit:view") {
		return
	}
	data, err := a.Data()
	if err != nil {
		fail(w, 500, "读取审计记录失败")
		return
	}
	user := actor(r)
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	action := strings.TrimSpace(r.URL.Query().Get("action"))
	limit := 1000
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, parseErr := strconv.Atoi(raw); parseErr == nil && parsed > 0 && parsed <= 10000 {
			limit = parsed
		}
	}
	items := make([]model.Audit, 0, len(data.Audits))
	for _, item := range data.Audits {
		if item.Space != "" && item.Space != user.Space {
			continue
		}
		// 同 Space 也可能有不同租户；有 orgId 的记录必须属于当前组织。
		// 空 orgId 是历史记录或平台级操作，保留可见，避免旧数据突然消失。
		if item.OrgID != "" && item.OrgID != user.OrgID {
			continue
		}
		if action != "" && !strings.HasPrefix(item.Action, action) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(item.Actor+" "+item.Action+" "+item.Target+" "+item.Detail+" "+item.IP+" "+item.Path+" "+item.Query+" "+item.Request+" "+item.Response), query) {
			continue
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].At.Equal(items[j].At) {
			return items[i].ID > items[j].ID
		}
		return items[i].At.After(items[j].At)
	})
	total := len(items)
	if len(items) > limit {
		items = items[:limit]
	}
	send(w, 200, map[string]any{"audits": items, "total": total, "truncated": total > len(items)})
}
