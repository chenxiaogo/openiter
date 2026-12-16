package service

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 视觉能力判断：多模态家族命中，纯文本家族不命中。
func TestModelSupportsVision(t *testing.T) {
	vision := []string{"gpt-4o", "qwen-vl-max", "claude-3-5-sonnet", "gemini-pro", "glm-4v", "kimi-vl", "mimo-vl", "hy4-flash-free", "opencode/hy4-flash-free", "openai/gpt-5.4"}
	for _, name := range vision {
		if !ModelSupportsVision(name) {
			t.Fatalf("%s 应判定为视觉模型", name)
		}
	}
	plain := []string{"deepseek-v3", "deepseek-chat", "", "text-davinci-003", "some-unknown-model"}
	for _, name := range plain {
		if ModelSupportsVision(name) {
			t.Fatalf("%s 不应判定为视觉模型", name)
		}
	}
}

// 图片清洗：只收 data:image/ 前缀，限数量与单张大小。
func TestSanitizeImages(t *testing.T) {
	valid := "data:image/png;base64,iVBORw0KGgo="
	if got := SanitizeImages([]string{valid, "  " + valid + "  "}); len(got) != 2 {
		t.Fatalf("合法图片应保留：%v", got)
	}
	if got := SanitizeImages([]string{"http://example.com/a.png", "file:///etc/passwd", "data:text/plain;base64,xx"}); len(got) != 0 {
		t.Fatalf("非 data:image/ 前缀应被丢弃：%v", got)
	}
	// 超长（>8MB dataURL）应被丢弃；5MB 原图 base64 后约 6.7MB，必须保留。
	huge := "data:image/png;base64," + strings.Repeat("A", 9<<20)
	if got := SanitizeImages([]string{huge}); len(got) != 0 {
		t.Fatal("超大图片应被丢弃")
	}
	nearLimit := "data:image/png;base64," + strings.Repeat("A", 7<<20)
	if got := SanitizeImages([]string{nearLimit}); len(got) != 1 {
		t.Fatal("5MB 原图转换后的 dataURL 不应被误丢")
	}
	// 超过 6 张只保留前 6 张。
	many := make([]string, 0, 10)
	for i := 0; i < 10; i++ {
		many = append(many, valid)
	}
	if got := SanitizeImages(many); len(got) != imageMaxCount {
		t.Fatalf("最多保留 %d 张，实际 %d", imageMaxCount, len(got))
	}
}

// 图片列表的序列化与反序列化要能往返。
func TestMarshalParseImages(t *testing.T) {
	if got := MarshalImages(nil); got != "" {
		t.Fatalf("空列表应返回空串，实际 %q", got)
	}
	list := []string{"data:image/png;base64,aaa", "data:image/jpeg;base64,bbb"}
	raw := MarshalImages(list)
	back := ParseImages(raw)
	if len(back) != len(list) || back[0] != list[0] || back[1] != list[1] {
		t.Fatalf("往返失败：%v -> %q -> %v", list, raw, back)
	}
	if ParseImages("") != nil || ParseImages("{坏数据") != nil {
		t.Fatal("空串与损坏数据应返回 nil")
	}
}

// dataURL 拆分：正确格式返回 MIME 与数据，异常格式返回 false。
func TestSplitDataURL(t *testing.T) {
	mime, data, ok := SplitDataURL("data:image/png;base64,QUJD")
	if !ok || mime != "image/png" || data != "QUJD" {
		t.Fatalf("拆分失败：%q %q %v", mime, data, ok)
	}
	for _, bad := range []string{"", "data:image/png,QUJD", "QUJD", "data:image/png;base64,"} {
		if _, _, ok := SplitDataURL(bad); ok {
			t.Fatalf("%q 不应解析成功", bad)
		}
	}
}

// 视觉模型走多模态数组；纯文本模型退回字符串。
func TestChatContent(t *testing.T) {
	images := []string{"data:image/png;base64,QUJD"}
	// 支持视觉：返回 []map[string]any，含 text 与 image_url 两部分。
	multi := ChatContent("看这张图", images, true)
	parts, ok := multi.([]map[string]any)
	if !ok || len(parts) != 2 {
		t.Fatalf("视觉模型应返回多模态数组：%#v", multi)
	}
	if parts[0]["type"] != "text" || parts[1]["type"] != "image_url" {
		t.Fatalf("多模态结构错误：%#v", parts)
	}
	// 不支持视觉：退回纯文本字符串。
	if plain, ok := ChatContent("看这张图", images, false).(string); !ok || plain != "看这张图" {
		t.Fatalf("纯文本模型应返回字符串：%#v", plain)
	}
	// 没有图片时也返回纯文本。
	if plain, ok := ChatContent("看这张图", nil, true).(string); !ok || plain != "看这张图" {
		t.Fatal("无图片应返回字符串")
	}
}

// 视觉模型直接看原图：平台不做 OCR，也不写「模型不支持看图」的误导提示。
func TestPrepareExecutorImageBriefVisionSkipsOCR(t *testing.T) {
	app := &Service{}
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("fake-png"))
	if got := app.PrepareExecutorImageBrief(context.Background(), []string{png}, "opencode/hy4-flash-free"); got != "" {
		t.Fatalf("视觉模型不应走平台读图：%q", got)
	}
}

// 执行器附件：图片落盘、提示词带路径、结束后清理。
func TestPrepareExecutorImages(t *testing.T) {
	dir := t.TempDir()
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("fake-png"))
	jpg := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString([]byte("fake-jpg"))
	prompt, cleanup, err := PrepareExecutorImages(dir, "照图改代码", []string{png, jpg, "not-an-image"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompt, "照图改代码") || !strings.Contains(prompt, "【用户发送的图片附件】") {
		t.Fatalf("提示词缺少原始需求或图片说明：%q", prompt)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !strings.HasPrefix(entries[0].Name(), ".openiter-attachments-") {
		t.Fatalf("应在项目目录创建临时附件目录：%v %v", entries, err)
	}
	attachmentDir := filepath.Join(dir, entries[0].Name())
	files, err := os.ReadDir(attachmentDir)
	if err != nil || len(files) != 2 {
		t.Fatalf("应落盘两张图片：%v %v", files, err)
	}
	data, err := os.ReadFile(filepath.Join(attachmentDir, "image-1.png"))
	if err != nil || string(data) != "fake-png" {
		t.Fatalf("图片内容不正确：%q %v", data, err)
	}
	if !strings.Contains(prompt, filepath.Join(attachmentDir, "image-2.jpg")) {
		t.Fatalf("提示词应包含第二张图片路径：%q", prompt)
	}
	cleanup()
	if _, err := os.Stat(attachmentDir); !os.IsNotExist(err) {
		t.Fatalf("cleanup 应删除临时目录：%v", err)
	}
	// 没有图片时不改提示词，cleanup 是空操作。
	plain, noop, err := PrepareExecutorImages(dir, "只看文字", nil, "")
	if err != nil || plain != "只看文字" {
		t.Fatalf("无图片应原样返回：%q %v", plain, err)
	}
	noop()
	// 非法 base64 返回错误且不留下目录。
	_, failedCleanup, err := PrepareExecutorImages(dir, "坏图", []string{"data:image/png;base64,!!!"}, "")
	if err == nil {
		t.Fatal("非法 base64 应报错")
	}
	failedCleanup()
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("失败时不应留下临时目录：%v", entries)
	}
}

// 纯文本模型的用户消息要把读图结果拼进正文。
func TestImageContextUserContent(t *testing.T) {
	// 视觉模型：图片原样保留，正文不加「图片内容」段落。
	vision := ImageContext{Images: []string{"data:image/png;base64,QUJD"}}
	if parts, ok := vision.UserContent("需求描述").([]map[string]any); !ok || len(parts) != 2 {
		t.Fatalf("视觉模型应走多模态：%#v", parts)
	}
	// 纯文本模型：读图结果拼进正文，且不携带图片。
	bridged := ImageContext{Text: "图中文字：报错 stack overflow", Bridged: true}
	content, ok := bridged.UserContent("需求描述").(string)
	if !ok {
		t.Fatal("纯文本模型应返回字符串")
	}
	if !strings.Contains(content, "需求描述") || !strings.Contains(content, "报错 stack overflow") {
		t.Fatalf("正文应包含原始需求与读图结果：%q", content)
	}
	// 只有图片没有文字时，正文只包含读图结果。
	only := bridged.UserContent("")
	if !strings.Contains(only.(string), "报错 stack overflow") {
		t.Fatalf("纯图片场景应只包含读图结果：%q", only)
	}
}
