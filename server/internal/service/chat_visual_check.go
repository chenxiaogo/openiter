package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const chatPreviewPrefix = "OPENITER_PREVIEW_URL="

const chatVisualInstructions = `先查看参考图及相关组件和样式，直接修复指出的问题。局部样式、间距或滚动问题通常无需改前截图。修改后平台统一用 Playwright 打开目标页并截图；只有验收依赖点击、滚动等交互或用户要求逐项比对时，才需要你先在浏览器操作并在修复后复查。
把样式改动写入项目源码。若用户打开的页面由构建产物提供，先用项目现有命令重新构建，再刷新同一个地址核对。浏览器里临时修改 DOM 或独立示例页的截图只能用来排查，不能作为改动已在实际页面生效的依据。
需要从执行器手动检查时，用 playwright-cli open <预览地址> --browser=chromium，使用 Playwright 安装的 Chromium。默认通道报系统 Chrome 缺失时改用 chromium，再判断浏览器是否可用。
优先复用当前项目可用的本机预览，并把真实目标地址在最后单独一行返回：OPENITER_PREVIEW_URL=http://127.0.0.1:端口/实际路由（支持 # 路由）。缺少预览时只尝试一次项目已有的启动方式；遇到登录、配置或启动阻塞，简要说明具体原因，继续完成可做的代码修改。不要为验收反复查找服务或尝试登录。`

func chatVisualRequested(question string, hasImages bool) bool {
	question = strings.ToLower(question)
	for _, term := range []string{"样式", "布局", "配色", "字体", "改界面", "改页面", "页面效果", "视觉", "playwright", "浏览器检查", "浏览器验证", "浏览器验收", "css", "redesign", "visual check", "styling"} {
		if strings.Contains(question, term) {
			return true
		}
	}
	if hasImages {
		for _, term := range []string{"参考", "按图", "截图", "改成", "换成", "格式", "照着", "对齐", "match", "screenshot"} {
			if strings.Contains(question, term) {
				return true
			}
		}
	}
	return false
}

func referencedChatImages(question string, history []ChatMessage) []string {
	question = strings.ToLower(question)
	if !strings.Contains(question, "图") && !strings.Contains(question, "screenshot") && !strings.Contains(question, "image") {
		return nil
	}
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "user" {
			if images := ParseImages(history[i].Images); len(images) > 0 {
				return images
			}
		}
	}
	return nil
}

func chatPreviewFromOutput(output string) (string, string) {
	lines := strings.Split(strings.TrimRight(output, "\n"), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if !strings.HasPrefix(last, chatPreviewPrefix) {
		return output, ""
	}
	return strings.TrimSpace(strings.Join(lines[:len(lines)-1], "\n")), strings.TrimSpace(strings.TrimPrefix(last, chatPreviewPrefix))
}

func validChatPreviewURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return false
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil || port < 1024 || port > 65535 {
		return false
	}
	host := parsed.Hostname()
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

func captureChatPreview(parent context.Context, previewURL string) (string, error) {
	if !validChatPreviewURL(previewURL) {
		return "", errors.New("执行器未提供有效的本机项目预览地址")
	}
	target, _ := url.Parse(previewURL)
	dialer := net.Dialer{Timeout: time.Second}
	connection, err := dialer.DialContext(parent, "tcp", target.Host)
	if err != nil {
		return "", fmt.Errorf("本机项目预览端口无法连接：%w", err)
	}
	_ = connection.Close()
	binary, err := exec.LookPath(pluginBinary("OPENITER_PLAYWRIGHT_CLI_BIN", "playwright-cli"))
	if err != nil {
		return "", errors.New("平台主机未安装 playwright-cli")
	}
	dir, err := os.MkdirTemp("", "openiter-preview-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()

	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	session := "-s=openiter-preview-" + id()
	run := func(ctx context.Context, args ...string) error {
		plugin := pluginSession{ctx: ctx, project: dir}
		output, err := plugin.run(binary, nil, append([]string{session}, args...)...)
		if err != nil || strings.Contains(output, "### Error") {
			return fmt.Errorf("Playwright %s 失败：%s", args[0], truncate(strings.TrimSpace(output), 800))
		}
		return nil
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
		defer stop()
		_ = run(cleanup, "close")
	}()
	if err := run(ctx, "open", "--browser=chromium", "--idle-timeout=60000"); err != nil {
		return "", err
	}
	encodedURL, _ := json.Marshal(previewURL)
	code := fmt.Sprintf(`async page => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const target = new URL(%s);
  const response = await page.goto(target.href, { waitUntil: 'load', timeout: 10000 });
  if (!response || !response.ok()) throw new Error('页面响应异常: ' + (response?.status() ?? '无响应'));
  const current = new URL(page.url());
  if (current.origin !== target.origin) throw new Error('页面跳转到了其他站点');
  const loginRoute = /(?:^|[\/#])(?:login|signin|sign-in)(?:$|[\/?#])/i;
  if (loginRoute.test(current.pathname + current.hash) && !loginRoute.test(target.pathname + target.hash)) {
    throw new Error('目标页面跳转到了登录页，需要可直接打开目标页面的本机预览');
  }
  await page.screenshot({ path: 'preview.jpg', type: 'jpeg', quality: 80, animations: 'disabled', timeout: 8000 });
}`, encodedURL)
	if err := run(ctx, "run-code", code); err != nil {
		return "", err
	}
	data, err := readPluginFile(root, "preview.jpg", 1<<20)
	if err != nil || len(data) < 3 || data[0] != 0xff || data[1] != 0xd8 || data[2] != 0xff {
		return "", errors.New("Playwright 未生成可读取的页面截图")
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data), nil
}
