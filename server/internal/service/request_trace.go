package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// RequestTrace 是一次 HTTP 请求的可审计上下文。
// 审计记录由业务代码在 handler 内产生，但响应内容要等 handler 返回后才知道，
// 所以这里先暂存待写审计项，由中间件在响应捕获完成后统一落库。
type RequestTrace struct {
	IP       string
	Method   string
	Path     string
	Query    string
	Request  string
	Response string
	Status   int
	Duration int64 // 毫秒

	mu      sync.Mutex
	pending []PendingAudit
}

// PendingAudit 是业务代码在请求期间登记、等待中间件补齐 HTTP 上下文的审计项。
type PendingAudit struct {
	Actor  string
	Action string
	Target string
	Detail string
	Space  string
}

type requestTraceKey struct{}

// WithRequestTrace 把请求追踪器挂到 context 上。
func WithRequestTrace(ctx context.Context, trace *RequestTrace) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, requestTraceKey{}, trace)
}

// RequestTraceFrom 读取 context 上的请求追踪器；没有时返回 nil。
func RequestTraceFrom(ctx context.Context) *RequestTrace {
	if ctx == nil {
		return nil
	}
	trace, _ := ctx.Value(requestTraceKey{}).(*RequestTrace)
	return trace
}

// AddPendingAudit 暂存一条审计记录，等待响应写入后统一落库。
func (t *RequestTrace) AddPendingAudit(item PendingAudit) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pending = append(t.pending, item)
}

func (t *RequestTrace) takePending() []PendingAudit {
	t.mu.Lock()
	defer t.mu.Unlock()
	items := t.pending
	t.pending = nil
	return items
}

var auditSecretKey = regexp.MustCompile(`(?i)(pass(word|wd)?|secret|token|api[_-]?key|authorization|credential|private[_-]?key|cookie|session)`)

// RedactAuditText 对请求/响应文本脱敏并截断，避免审计日志本身成为凭据泄露点。
func RedactAuditText(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	var parsed any
	if err := json.Unmarshal([]byte(value), &parsed); err == nil {
		parsed = redactAuditValue(parsed)
		if encoded, err := json.Marshal(parsed); err == nil {
			value = string(encoded)
		}
	} else {
		// query string / form 形式：key=value&key2=value2。
		parts := strings.Split(value, "&")
		for i, part := range parts {
			pair := strings.SplitN(part, "=", 2)
			if len(pair) == 2 && auditSecretKey.MatchString(pair[0]) {
				parts[i] = pair[0] + "=***"
			}
		}
		value = strings.Join(parts, "&")
	}
	const maxAuditText = 8192
	if len(value) > maxAuditText {
		return value[:maxAuditText] + "…（已截断）"
	}
	return value
}

func redactAuditValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if auditSecretKey.MatchString(key) {
				typed[key] = "***"
			} else {
				typed[key] = redactAuditValue(child)
			}
		}
	case []any:
		for i, child := range typed {
			typed[i] = redactAuditValue(child)
		}
	}
	return value
}

// ClientIPFrom 按代理链优先级取真实来源 IP，兼容直连场景。
func ClientIPFrom(r *http.Request) string {
	for _, header := range []string{"X-Forwarded-For", "X-Real-IP", "CF-Connecting-IP"} {
		if raw := r.Header.Get(header); raw != "" {
			if index := strings.IndexByte(raw, ','); index > 0 {
				raw = raw[:index]
			}
			if ip := strings.TrimSpace(raw); ip != "" {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

// CaptureDuration 供中间件统一计算耗时。
func CaptureDuration(started time.Time) int64 {
	return time.Since(started).Milliseconds()
}

// LimitedCapture 只保留前 max 字节，避免大响应体把内存撑爆。
type LimitedCapture struct {
	buf bytes.Buffer
	max int
}

func NewLimitedCapture(max int) *LimitedCapture {
	if max <= 0 {
		max = 8192
	}
	return &LimitedCapture{max: max}
}

func (c *LimitedCapture) Write(p []byte) (int, error) {
	original := len(p)
	remaining := c.max - c.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
		}
		_, _ = c.buf.Write(p)
	}
	return original, nil
}

func (c *LimitedCapture) String() string { return c.buf.String() }
