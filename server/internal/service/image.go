package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// 对话图片能力（迁移自 k8s 平台 ops_assistant_image.go，口径保持一致）：
//   - 对话模型本身支持视觉：图片以 image_url 多模态内容直接进上下文；
//   - 对话模型是纯文本模型：先用平台里的视觉模型读图（逐字 OCR + 画面描述），
//     把转写文字并入用户消息内容。
//
// 为什么必须分流：直接把 image_url 发给文本模型，上游要么 400（not a VLM），
// 要么模型只会回答「我看不到图片」，因此「先转文字」是图片上下文生效的唯一可靠路径。
//
// 降级链：平台视觉模型 → 本机 tesseract（只抠文字，零成本离线）→ 报错并带上两路原因。

// 图片输入约束：与前端保持一致（单张原始文件 ≤5MB，最多 6 张）。
// 前端按原始字节限制 5MB，base64 编码后膨胀约 4/3（≈6.7MB），因此 dataURL
// 上限必须留足余量，否则 4.6~5MB 的图片会被后端静默丢弃、前端却仍显示缩略图。
const (
	imageMaxCount = 6
	imageMaxSize  = 8 << 20 // dataURL 字符串长度上限，覆盖 5MB 原图 base64 后的体积
)

// imageReadPrompt 视觉模型读图提示词。
// 关键点是「逐字提取、不要翻译」：用户经常让模型翻译截图里的文字，
// 提前做摘要或翻译会丢信息。
const imageReadPrompt = "请仔细阅读用户发送的图片，输出两部分内容：\n" +
	"1.【图中文字】逐字提取图片里出现的全部文字，保留原有换行、排版、表格与顺序；中英文都保留原文，不要翻译、不要改写、不要省略、不要总结；\n" +
	"2.【画面描述】用一到两句话说明这是什么（报错界面 / 命令行输出 / 图表 / 照片 / 表格等），并点出关键信息（如表头、命令、数值、状态码）。\n" +
	"只输出这两部分，不要其他解释。"

// ModelSupportsVision 按模型名判断是否支持图片输入。
// 命中已知多模态家族前缀 / 名字里带 vision、vl 才算视觉模型；
// deepseek 等纯文本家族不命中，避免把 image_url 发给不支持的上游。
// 执行器模型名常带 provider 前缀（opencode/hy4-flash-free、openai/gpt-5.4），
// 先取最后一段再判定，否则带前缀的名字会被误判成纯文本。
func ModelSupportsVision(model string) bool {
	lower := strings.ToLower(strings.TrimSpace(model))
	if lower == "" {
		return false
	}
	if index := strings.LastIndex(lower, "/"); index >= 0 && index < len(lower)-1 {
		lower = lower[index+1:]
	}
	return strings.HasPrefix(lower, "kimi") ||
		strings.HasPrefix(lower, "hy") ||
		strings.HasPrefix(lower, "glm") ||
		strings.HasPrefix(lower, "qwen") ||
		strings.HasPrefix(lower, "minimax") ||
		strings.HasPrefix(lower, "mimo") ||
		strings.HasPrefix(lower, "hunyuan") ||
		strings.HasPrefix(lower, "claude") ||
		strings.HasPrefix(lower, "gemini") ||
		strings.HasPrefix(lower, "gpt") ||
		strings.HasPrefix(lower, "grok") ||
		strings.HasPrefix(lower, "o1") ||
		strings.HasPrefix(lower, "o3") ||
		strings.HasPrefix(lower, "o4") ||
		strings.Contains(lower, "vision") ||
		strings.Contains(lower, "vl")
}

// SanitizeImages 清洗前端发来的图片列表：只留 data:image/ 前缀的 dataURL，
// 限数量与单张大小，防止把接口当图床打爆。
func SanitizeImages(images []string) []string {
	out := make([]string, 0, len(images))
	for _, item := range images {
		item = strings.TrimSpace(item)
		if !strings.HasPrefix(item, "data:image/") || len(item) > imageMaxSize {
			continue
		}
		out = append(out, item)
		if len(out) >= imageMaxCount {
			break
		}
	}
	return out
}

// MarshalImages 图片列表转 JSON 字符串（落库）；空列表返回空串（老消息口径）。
func MarshalImages(images []string) string {
	if len(images) == 0 {
		return ""
	}
	payload, err := json.Marshal(images)
	if err != nil {
		return ""
	}
	return string(payload)
}

// ParseImages 把消息里存的图片 JSON 字符串解析回列表；空串 / 损坏数据返回 nil。
func ParseImages(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var images []string
	if err := json.Unmarshal([]byte(raw), &images); err != nil {
		return nil
	}
	return images
}

// SplitDataURL 把 data:image/png;base64,xxx 拆成 MIME 与 base64 数据。
func SplitDataURL(dataURL string) (string, string, bool) {
	head, data, ok := strings.Cut(dataURL, ",")
	if !ok || !strings.HasPrefix(head, "data:") || !strings.HasSuffix(head, ";base64") || data == "" {
		return "", "", false
	}
	return strings.TrimPrefix(strings.TrimSuffix(head, ";base64"), "data:"), data, true
}

// ChatContent 组装 OpenAI 兼容的 message.content：
// 带图片且模型支持视觉时用多模态数组（文本 + image_url），否则退回纯文本。
// 返回值可直接塞进 map[string]any{"content": ...}。
func ChatContent(text string, images []string, withImages bool) any {
	text = strings.TrimSpace(text)
	if !withImages || len(images) == 0 {
		return text
	}
	parts := make([]map[string]any, 0, len(images)+1)
	if text != "" {
		parts = append(parts, map[string]any{"type": "text", "text": text})
	}
	for _, dataURL := range images {
		if strings.TrimSpace(dataURL) == "" {
			continue
		}
		parts = append(parts, map[string]any{
			"type":      "image_url",
			"image_url": map[string]any{"url": dataURL},
		})
	}
	if len(parts) == 0 {
		return text
	}
	return parts
}

// ImageContext 是一次对话的图片上下文准备结果。
type ImageContext struct {
	// Images 清洗后的图片（dataURL），用于多模态消息。
	Images []string
	// Text 纯文本模型场景下的读图结果；视觉模型直接看图时为空。
	Text string
	// Bridged 表示走了「图片转文字」路径（前端据此提示用户）。
	Bridged bool
}

// PrepareImages 决定这次对话怎么处理图片：
//   - 模型支持视觉 → 原样保留 dataURL，走多模态消息；
//   - 纯文本模型 → 先转成文字（视觉模型 → 本地 OCR），只把文字喂给模型。
//
// 返回的 Text 需要由调用方拼进用户消息；Bridged=true 时前端应提示「已转写为文字」。
// 读图失败不阻断对话：把原因作为文字带给模型，让用户知道图片没被读进来。
func (a *Service) PrepareImages(ctx context.Context, data Data, model string, images []string) ImageContext {
	cleaned := SanitizeImages(images)
	if len(cleaned) == 0 {
		return ImageContext{}
	}
	if ModelSupportsVision(model) {
		return ImageContext{Images: cleaned}
	}
	text, err := a.BridgeImages(ctx, data, cleaned)
	if err != nil {
		// 读图失败仍继续对话，但把原因写进上下文，避免用户以为图片被看见了。
		return ImageContext{
			Bridged: true,
			Text:    "（用户发送了 " + fmt.Sprint(len(cleaned)) + " 张图片，但平台无法读取图片内容：" + err.Error() + "。请告知用户图片未能识别，建议改用文字描述或配置视觉模型。）",
		}
	}
	return ImageContext{Bridged: true, Text: text}
}

// UserContent 把文本与图片上下文合成一条用户消息内容：
// 视觉模型走多模态数组，纯文本模型把读图结果拼进正文。
func (ic ImageContext) UserContent(text string) any {
	body := strings.TrimSpace(text)
	if ic.Text != "" {
		if body != "" {
			body += "\n\n"
		}
		body += "【用户发送的图片内容】\n" + ic.Text
	}
	return ChatContent(body, ic.Images, len(ic.Images) > 0)
}

// findVisionAccount 从平台模型清单里挑一个可用的视觉模型账号。
// 按模型顺序扫描，名字命中视觉启发式且能取到可用账号的第一个即用。
func (a *Service) findVisionAccount(data Data) (UsableModel, bool) {
	for _, model := range data.LLMModels {
		if !ModelSupportsVision(model.Name) {
			continue
		}
		if accounts := a.UsableModels(model.Name, data); len(accounts) > 0 {
			return accounts[0], true
		}
	}
	return UsableModel{}, false
}

// describeImages 用视觉模型把图片读成文字（逐字 OCR + 画面描述），一次调用带全部图片。
func (a *Service) describeImages(ctx context.Context, account UsableModel, images []string) (string, error) {
	payload := map[string]any{
		"model":       account.Upstream,
		"temperature": 0.1,
		"max_tokens":  2048,
		"messages": []map[string]any{
			{"role": "user", "content": ChatContent(imageReadPrompt, images, true)},
		},
	}
	content, err := a.AICallAccount(ctx, account, payload, 0)
	if err != nil {
		return "", err
	}
	var response struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(content, &response); err != nil {
		return "", errors.New("视觉模型响应格式无效")
	}
	if len(response.Choices) == 0 || strings.TrimSpace(response.Choices[0].Message.Content) == "" {
		return "", errors.New("视觉模型未返回内容")
	}
	return strings.TrimSpace(response.Choices[0].Message.Content), nil
}

// BridgeImages 把用户发来的图片转成文字，供纯文本对话模型使用。
// 先试平台视觉模型（能理解画面），失败/不可用时降级到本机 tesseract（只抠文字，零成本）。
// 两条路都不可用时才报错，且错误里带上各自原因（视觉欠费 402 / 未安装 tesseract），
// 避免只给一句「不可用」让人无从下手。
func (a *Service) BridgeImages(ctx context.Context, data Data, images []string) (string, error) {
	images = SanitizeImages(images)
	if len(images) == 0 {
		return "", errors.New("没有可用的图片")
	}
	reasons := make([]string, 0, 2)
	if account, ok := a.findVisionAccount(data); ok {
		visionCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		text, err := a.describeImages(visionCtx, account, images)
		cancel()
		if err == nil {
			return text, nil
		}
		reasons = append(reasons, fmt.Sprintf("视觉模型 %s 调用失败：%v", account.Public, err))
	} else {
		reasons = append(reasons, "平台未配置可用的视觉模型")
	}
	if text, err := ocrImages(ctx, images); err == nil {
		return text, nil
	} else {
		reasons = append(reasons, fmt.Sprintf("本地 OCR 不可用：%v", err))
	}
	return "", fmt.Errorf("%s。请在「AI 管理」配置视觉模型账号，或在运行本服务的机器安装 tesseract（含 chi_sim 语言包）以启用本地 OCR；容器部署时须装进容器内，仅装宿主机不生效",
		strings.Join(reasons, "；"))
}

// ---------- 本地 OCR 兜底 ----------

// ocrImages 本地 OCR 兜底：把图片里的文字抠出来，不调用任何外部模型。
//
// 什么时候用：用户要的是「截图里的文字」（命令行输出 / 表格 / 报错 / 中英对照），
// 这种需求根本不需要视觉模型——抠字就够。而视觉模型可能欠费（402）、限流、未配置，
// 视觉通路失败时自动降级到本机 tesseract：零成本、离线、不计费。
//
// 前置条件：机器上装了 tesseract（含中文包）。没装时返回错误，由调用方决定是否报给用户。
//
//	Debian/Ubuntu: sudo apt install -y tesseract-ocr tesseract-ocr-chi-sim
//	Alpine（容器）: apk add --no-cache tesseract-ocr tesseract-ocr-data-eng tesseract-ocr-data-chi_sim
func ocrImages(ctx context.Context, images []string) (string, error) {
	bin, lookErr := exec.LookPath("tesseract")
	if lookErr != nil {
		return "", errors.New("本地 OCR 未安装（tesseract）")
	}
	parts := make([]string, 0, len(images))
	for i, dataURL := range images {
		mime, data, ok := SplitDataURL(dataURL)
		if !ok {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(data)
		if err != nil || len(raw) == 0 {
			continue
		}
		text, err := ocrOneImage(ctx, bin, mime, raw)
		if err != nil {
			return "", err
		}
		if text == "" {
			continue
		}
		if len(images) > 1 {
			text = fmt.Sprintf("【图片 %d】\n%s", i+1, text)
		}
		parts = append(parts, text)
	}
	if len(parts) == 0 {
		return "", errors.New("本地 OCR 未识别到文字")
	}
	return strings.Join(parts, "\n\n"), nil
}

// ocrAttempt 一次识别尝试：语言 + 页面分段模式。
type ocrAttempt struct {
	lang string // 空 = 引擎默认（eng）
	psm  string // 空 = 引擎默认（3，自动版面分析）
}

// ocrOneImage 识别单张图片，按 attempt 顺序降级重试。
// 为什么写临时文件而不是走 stdin：tesseract 对 stdin 的格式探测不稳，带上正确后缀最保险。
// 为什么降级：部署环境可能只装了部分语言包（缺 chi_sim 时 `-l chi_sim+eng` 会直接报
// "Error opening data file"），也可能遇到非整块文本的版面，换一档参数往往就能出结果。
func ocrOneImage(ctx context.Context, bin, mime string, raw []byte) (string, error) {
	tmp, err := os.CreateTemp("", "openiter-ocr-*"+imageExt(mime))
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %v", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return "", fmt.Errorf("写入临时文件失败: %v", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("关闭临时文件失败: %v", err)
	}
	attempts := []ocrAttempt{
		{"chi_sim+eng", "6"}, // 中英混排 + 单一文本块：命令行 / 表格截图的最佳组合
		{"chi_sim+eng", ""},
		{"eng", "6"}, // 没装中文包时退化为纯英文
		{"eng", ""},
		{"", ""},
	}
	var lastErr error
	for _, attempt := range attempts {
		args := []string{tmp.Name(), "stdout"}
		if attempt.psm != "" {
			args = append(args, "--psm", attempt.psm)
		}
		if attempt.lang != "" {
			args = append(args, "-l", attempt.lang)
		}
		cmd := exec.CommandContext(ctx, bin, args...)
		// 必须清理环境：IDE/运行时自带的 libstdc++ 会经 LD_LIBRARY_PATH 传进来，
		// 导致 tesseract 报 GLIBCXX_3.4.xx not found 起不来（k8s 平台本机实测踩到）。
		cmd.Env = sanitizeEnv()
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(errOut.String())
			if len(msg) > 200 {
				msg = msg[:200]
			}
			lastErr = fmt.Errorf("本地 OCR 失败: %v %s", err, msg)
			continue
		}
		if text := strings.TrimSpace(out.String()); text != "" {
			return text, nil
		}
		lastErr = fmt.Errorf("未识别到文字（lang=%q psm=%q）", attempt.lang, attempt.psm)
	}
	return "", lastErr
}

// imageExt 按 MIME 类型给落盘临时文件一个扩展名（tesseract 靠后缀探测格式）。
func imageExt(mime string) string {
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "image/png":
		return ".png"
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "image/bmp":
		return ".bmp"
	default:
		return ".png"
	}
}

// PrepareExecutorImages 把图片附件落盘到项目目录下的临时目录，并把文件路径拼进 CLI 提示词。
// CLI 执行器只能接收文字，图片需以本地文件方式交给它（Read 工具按路径查看）；
// cleanup 由调用方在执行结束后调用，避免临时附件长期污染用户项目。
func PrepareExecutorImages(projectDir, prompt string, images []string, model string) (string, func(), error) {
	cleaned := SanitizeImages(images)
	if len(cleaned) == 0 {
		return prompt, func() {}, nil
	}
	dir, err := os.MkdirTemp(projectDir, ".openiter-attachments-")
	if err != nil {
		return prompt, func() {}, fmt.Errorf("创建图片附件目录失败：%w", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	paths := make([]string, 0, len(cleaned))
	for i, dataURL := range cleaned {
		mime, data, ok := SplitDataURL(dataURL)
		if !ok {
			cleanup()
			return prompt, func() {}, fmt.Errorf("第 %d 张图片格式无效", i+1)
		}
		raw, err := base64.StdEncoding.DecodeString(data)
		if err != nil || len(raw) == 0 {
			cleanup()
			return prompt, func() {}, fmt.Errorf("第 %d 张图片数据无效", i+1)
		}
		path := filepath.Join(dir, fmt.Sprintf("image-%d%s", i+1, imageExt(mime)))
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			cleanup()
			return prompt, func() {}, fmt.Errorf("保存第 %d 张图片失败：%w", i+1, err)
		}
		paths = append(paths, path)
	}
	var hint strings.Builder
	hint.WriteString("\n\n【用户发送的图片附件】\n")
	if ModelSupportsVision(model) {
		fmt.Fprintf(&hint, "本次任务附带 %d 张图片。你当前使用的模型支持看图：请务必用 Read 工具逐张打开下列原图，按图完成任务（布局、间距、颜色、图标等细节以原图为准）。平台未对图片做文字转写，避免丢失视觉细节。\n", len(paths))
	} else {
		fmt.Fprintf(&hint, "本次对话附带 %d 张图片。若上方已给出图片的文字描述，请以文字描述为准完成任务；原图也已临时保存到以下路径，仅在你需要直接看图（如识别布局、颜色）时用 Read 工具打开：\n", len(paths))
	}
	for i, path := range paths {
		fmt.Fprintf(&hint, "%d. %s\n", i+1, path)
	}
	hint.WriteString("这些附件会在任务结束后清理，如需保留请复制到项目内。")
	return prompt + hint.String(), cleanup, nil
}

// PrepareExecutorImageBrief 把用户图片经「视觉模型 → 本地 OCR」转成文字，供 CLI 执行器使用。
// CLI 执行器（codebuddy / claude / codex / opencode 等）非交互模式只接收文字 prompt，
// 单纯落盘路径并不可靠：本地模型或纯文本模型往往没有读图能力，据此无法完成「按图改格式」
// 这类需求。因此先用与内置对话相同的降级链把图片读成文字，拼进 prompt 后再交给 CLI。
//
// 关键：model 是本次给执行器的模型（req.Model）。若它是视觉模型，直接返回空串——
// 原图已落盘，CLI 会用自己的 Read 工具看图；此时平台再去 OCR 并把失败原因写进
// prompt，反而会误导执行器「模型不支持看图」而放弃原图，正是截图里那句话的来源。
// 读图失败不阻断执行：把原因写进文字，让执行器与用户都清楚图片未被识别。
func (a *Service) PrepareExecutorImageBrief(ctx context.Context, images []string, model string) string {
	cleaned := SanitizeImages(images)
	if len(cleaned) == 0 || ModelSupportsVision(model) {
		return ""
	}
	data, err := a.Data()
	if err != nil {
		return "（用户发送了 " + fmt.Sprint(len(cleaned)) + " 张图片，但平台读取模型配置失败：" + err.Error() + "。请提示用户改用文字描述。）"
	}
	text, err := a.BridgeImages(ctx, data, cleaned)
	if err != nil {
		return "（用户发送了 " + fmt.Sprint(len(cleaned)) + " 张图片，但平台无法读取图片内容：" + err.Error() + "。请提示用户改用文字描述，或配置视觉模型后重试。）"
	}
	return "【用户发送的图片内容】\n" + text
}

// sanitizeEnv 过滤 LD_LIBRARY_PATH 中指向 IDE/运行时自带库目录（路径含 .codebuddy）的项。
// 与 k8s service.SanitizeEnv 同口径，避免 fork tesseract 时加载到旧版 libstdc++。
func sanitizeEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env))
	for _, kv := range env {
		key, val, ok := strings.Cut(kv, "=")
		if ok && strings.EqualFold(key, "LD_LIBRARY_PATH") {
			filtered := make([]string, 0, 4)
			for _, dir := range strings.Split(val, string(os.PathListSeparator)) {
				if dir != "" && !strings.Contains(dir, ".codebuddy") {
					filtered = append(filtered, dir)
				}
			}
			if len(filtered) == 0 {
				continue
			}
			kv = key + "=" + strings.Join(filtered, string(os.PathListSeparator))
		}
		out = append(out, kv)
	}
	return out
}
