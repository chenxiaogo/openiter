package service

import (
	"context"
	"encoding/base64"
	"image"
	_ "image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestChatVisualContext(t *testing.T) {
	first := "data:image/png;base64,AAAA"
	second := "data:image/png;base64,BBBB"
	history := []ChatMessage{
		{Role: "user", Images: MarshalImages([]string{first, second})},
		{Role: "assistant", Images: MarshalImages([]string{second})},
	}
	question := "换成第二张图的格式"
	images := referencedChatImages(question, history)
	if len(images) != 2 || images[0] != first || images[1] != second || !chatVisualRequested(question, true) {
		t.Fatal("按原顺序使用同一会话上一组参考图")
	}
	if referencedChatImages("修复后端计算错误", history) != nil || chatVisualRequested("修复后端计算错误", false) {
		t.Fatal("其他任务不应继承图片或启动视觉检查")
	}
	output, preview := chatPreviewFromOutput("样式已修改\nOPENITER_PREVIEW_URL=http://127.0.0.1:5173/#/page\n")
	if output != "样式已修改" || !validChatPreviewURL(preview) {
		t.Fatalf("未识别本机预览：%q %q", output, preview)
	}
	for _, invalid := range []string{"https://example.com:5173", "http://localhost@192.0.2.1:5173", "http://localhost:80", "file:///index.html"} {
		if validChatPreviewURL(invalid) {
			t.Fatalf("不应允许该预览地址：%s", invalid)
		}
	}
}

func TestChatPreviewChromium(t *testing.T) {
	if os.Getenv("OPENITER_TEST_CHROMIUM") != "1" {
		t.Skip("需要本机 playwright-cli 和 Chromium")
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/protected":
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		case "/preview", "/login":
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><title>预览</title><main style="background:#ddd;padding:48px">实际页面</main>`))
	}))
	defer page.Close()

	preview, err := captureChatPreview(context.Background(), page.URL+"/preview#target")
	if err != nil {
		t.Fatal(err)
	}
	encoded, ok := strings.CutPrefix(preview, "data:image/jpeg;base64,")
	if !ok {
		t.Fatal("未返回 JPEG 截图")
	}
	config, _, err := image.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)))
	if err != nil || config.Width != 1440 || config.Height != 900 {
		t.Fatalf("截图尺寸或格式异常：%+v %v", config, err)
	}
	if _, err := captureChatPreview(context.Background(), page.URL+"/missing"); err == nil {
		t.Fatal("404 页面不应显示为截图成功")
	}
	if _, err := captureChatPreview(context.Background(), page.URL+"/protected"); err == nil || !strings.Contains(err.Error(), "跳转到了登录页") {
		t.Fatalf("应明确报告目标页需要登录：%v", err)
	}
	page.Close()
	if _, err := captureChatPreview(context.Background(), page.URL+"/preview"); err == nil || !strings.Contains(err.Error(), "预览端口无法连接") {
		t.Fatalf("未启动预览时应在打开浏览器前失败：%v", err)
	}
}
