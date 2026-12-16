package handler

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"time"

	"openiter/internal/service"
)

// auditRequestTrace 捕获 API 请求的来源 IP、请求参数与响应内容。
// 业务代码调用 Audit(..., r.Context()) 时只是暂存，待响应写完由这里统一落库，
// 否则审计记录会比 HTTP 响应先生成，永远拿不到返回内容。
func (a *Handler) auditRequestTrace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || strings.HasSuffix(r.URL.Path, "/events") {
			next.ServeHTTP(w, r)
			return
		}
		started := time.Now()
		trace := &service.RequestTrace{
			IP:     service.ClientIPFrom(r),
			Method: r.Method,
			Path:   r.URL.Path,
			Query:  service.RedactAuditText(r.URL.RawQuery),
		}
		const requestCaptureLimit = 8192
		requestCapture := service.NewLimitedCapture(requestCaptureLimit)
		if r.Body != nil && r.Body != http.NoBody {
			prefix := make([]byte, requestCaptureLimit)
			n, _ := io.ReadFull(r.Body, prefix)
			prefix = prefix[:n]
			_, _ = requestCapture.Write(prefix)
			r.Body = &traceReadCloser{Reader: io.MultiReader(bytes.NewReader(prefix), r.Body), Closer: r.Body}
		}
		writer := &traceResponseWriter{ResponseWriter: w, capture: service.NewLimitedCapture(8192)}
		r = r.WithContext(service.WithRequestTrace(r.Context(), trace))
		defer func() {
			trace.Request = service.RedactAuditText(requestCapture.String())
			trace.Response = service.RedactAuditText(writer.capture.String())
			trace.Status = writer.status
			trace.Duration = service.CaptureDuration(started)
			a.Service.FlushRequestTrace(trace)
		}()
		next.ServeHTTP(writer, r)
	})
}

// traceReadCloser 在业务读取 body 的同时复制一份用于审计，不改变原始读取语义。
type traceReadCloser struct {
	io.Reader
	io.Closer
}

type traceResponseWriter struct {
	http.ResponseWriter
	capture *service.LimitedCapture
	status  int
}

func (w *traceResponseWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *traceResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.capturable() {
		_, _ = w.capture.Write(p)
	}
	return w.ResponseWriter.Write(p)
}

func (w *traceResponseWriter) capturable() bool {
	contentType := strings.ToLower(w.Header().Get("Content-Type"))
	if contentType == "" {
		return true
	}
	for _, skipped := range []string{"event-stream", "javascript", "text/css", "text/html", "image/", "octet-stream", "zip", "pdf", "font/"} {
		if strings.Contains(contentType, skipped) {
			return false
		}
	}
	return true
}

// Flush 保留 SSE 等流式接口的刷新能力。
func (w *traceResponseWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Unwrap 让 http.ResponseController 能穿透到原始 ResponseWriter。
func (w *traceResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
