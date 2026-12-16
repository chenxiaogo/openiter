package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"openiter/internal/model"
)

type ChatExecutionProgress struct {
	Version uint64                    `json:"version"`
	Text    string                    `json:"text"`
	Tools   []model.ChatExecutionTool `json:"tools"`
	// PromptTokens / OutputTokens 是执行器上报的真实 token 用量（拿不到时为 0）。
	PromptTokens int `json:"promptTokens,omitempty"`
	OutputTokens int `json:"outputTokens,omitempty"`
	// ContextTokens 是最近一轮实际占用的上下文 token（取最近值，不累加）；
	// ContextWindow 是当前模型的上下文窗口大小（由模型目录探测，拿不到为 0）。
	// 两者一起前端可显示「19.8% · 190.6K / 960.0K 上下文已使用」。
	ContextTokens int                  `json:"contextTokens,omitempty"`
	ContextWindow int                  `json:"contextWindow,omitempty"`
	Approval      *chatApprovalRequest `json:"approval,omitempty"`
}

func (p ChatExecutionProgress) copy() ChatExecutionProgress {
	p.Tools = append([]model.ChatExecutionTool(nil), p.Tools...)
	return p
}

func (p *chatProgressBuffer) setApproval(request *chatApprovalRequest) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Approval = request
	p.Version++
	p.notifyLocked()
}

type chatProgressBuffer struct {
	mu       sync.Mutex
	changed  chan struct{}
	finished bool
	ChatExecutionProgress
}

// ObserveChatExecutionProgress keeps the last snapshot accessible to existing streams after cleanup.
func (a *Service) ObserveChatExecutionProgress(key string) func(uint64) (ChatExecutionProgress, <-chan struct{}) {
	item, exists := a.chatExecutionProgress.Load(key)
	if !exists {
		return nil
	}
	p := item.(*chatProgressBuffer)
	return func(version uint64) (ChatExecutionProgress, <-chan struct{}) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.changed == nil && !p.finished {
			p.changed = make(chan struct{})
		}
		if version == p.Version {
			return ChatExecutionProgress{}, p.changed
		}
		return p.copy(), p.changed
	}
}

func (p *chatProgressBuffer) notifyLocked() {
	if p.changed != nil {
		close(p.changed)
		p.changed = nil
	}
}

func (p *chatProgressBuffer) finish() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.finished = true
	p.notifyLocked()
}

func (a *Service) ChatExecutionProgress(key string) (ChatExecutionProgress, bool) {
	item, exists := a.chatExecutionProgress.Load(key)
	if !exists {
		return ChatExecutionProgress{}, false
	}
	p := item.(*chatProgressBuffer)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.copy(), true
}

// addUsage 累加 token 用量；执行器多次上报时按增量累加。
// Snapshot 返回当前工具列表的副本，供一次性读取（Orca 工具直调用）。
func (p *chatProgressBuffer) Snapshot() ChatExecutionProgress {
	if p == nil {
		return ChatExecutionProgress{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.copy()
}

// setContext 记录最近一轮的上下文占用与窗口大小（取最近值，不累加）。
func (p *chatProgressBuffer) setContext(tokens, window int) {
	if p == nil || (tokens <= 0 && window <= 0) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if tokens > 0 {
		p.ContextTokens = tokens
	}
	if window > 0 {
		p.ContextWindow = window
	}
	p.Version++
	p.notifyLocked()
}

func (p *chatProgressBuffer) addUsage(prompt, output int) {
	if p == nil || (prompt <= 0 && output <= 0) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.PromptTokens += prompt
	p.OutputTokens += output
	p.Version++
	p.notifyLocked()
}

// tidyExecutorText 把执行器返回的多余空行收敛成一个空行。
// OpenCode/Claude 在每段思考后常带三五个换行，直接展示会变成大片空白。
func tidyExecutorText(text string) string {
	if !strings.Contains(text, "\n\n\n") {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	blank := 0
	for _, r := range text {
		if r == '\n' {
			blank++
			if blank > 2 {
				continue
			}
		} else {
			blank = 0
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (p *chatProgressBuffer) appendText(text string) {
	if p == nil || text == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Text = tidyExecutorText(p.Text + text)
	if len(p.Text) > 12<<10 {
		cut := len(p.Text) - 12<<10
		for cut < len(p.Text) && !utf8.RuneStart(p.Text[cut]) {
			cut++
		}
		p.Text = p.Text[cut:]
	}
	p.Version++
	p.notifyLocked()
}

func (p *chatProgressBuffer) tool(id, name, status, detail string) {
	if p == nil || id == "" {
		return
	}
	detail = strings.TrimSpace(stripAnsi(detail))
	if len(detail) > 2048 {
		end := 2048
		for !utf8.RuneStart(detail[end]) {
			end--
		}
		detail = detail[:end] + "…"
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.Tools {
		tool := &p.Tools[i]
		if tool.ID != id {
			continue
		}
		if status == "running" {
			status = tool.Status
		}
		if detail == "" {
			detail = tool.Detail
		}
		if tool.Status != status || tool.Detail != detail {
			tool.Status, tool.Detail = status, detail
			p.Version++
			p.notifyLocked()
		}
		return
	}
	if name == "" {
		return
	}
	if len(p.Tools) == 12 {
		p.Tools = p.Tools[1:]
	}
	p.Tools = append(p.Tools, model.ChatExecutionTool{ID: id, Name: name, Status: status, Detail: detail})
	p.Version++
	p.notifyLocked()
}

func (p *chatProgressBuffer) toolResult(id, result string) {
	if p == nil || id == "" || result == "" {
		return
	}
	result = strings.TrimSpace(stripAnsi(result))
	if len(result) > 8192 {
		end := 8192
		for !utf8.RuneStart(result[end]) {
			end--
		}
		result = result[:end] + "…"
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.Tools {
		if p.Tools[i].ID != id {
			continue
		}
		if p.Tools[i].Result != result {
			p.Tools[i].Result = result
			p.Version++
			p.notifyLocked()
		}
		return
	}
}

func cliToolResultText(part cliContent) string {
	if part.Text != "" {
		return part.Text
	}
	if len(part.Content) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(part.Content, &text) == nil {
		return text
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(part.Content, &blocks) == nil {
		var parts []string
		for _, block := range blocks {
			if block.Text != "" {
				parts = append(parts, block.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return string(part.Content)
}

func cliToolDetail(name string, raw json.RawMessage) string {
	var input struct {
		Command  string `json:"command"`
		FilePath string `json:"filePath"`
		File     string `json:"file_path"`
	}
	_ = json.Unmarshal(raw, &input)
	switch strings.ToLower(name) {
	case "bash", "shell", "exec_command":
		return input.Command
	case "read", "write", "edit", "multiedit", "apply_patch":
		if input.FilePath != "" {
			return input.FilePath
		}
		return input.File
	}
	return ""
}

type cliContent struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	Content   json.RawMessage `json:"content"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Input     json.RawMessage `json:"input"`
}

type chatCLIOutput struct {
	executor string
	progress *chatProgressBuffer
	// lastOutput 记录最近一次收到执行器输出的时间，用来检测 CLI 卡住不返回的情况。
	lastOutput atomic.Int64
	// received 标记是否已经收到过任何输出，用于区分「连不上模型」和「执行中卡住」。
	received atomic.Bool
	raw      limitedOutput
	text     limitedOutput
	// narration 保留 CodeBuddy 原样展示的思考与搜索过程，避免只剩一句结果。
	narration limitedOutput
	line      []byte
	discard   bool
	partial   bool
	// narrated 标记思考过程是否已推过「深度思考」标题，避免流式分片重复刷标题。
	narrated         bool
	thinkingOpen     bool
	streamedThinking map[int]bool
	result           string
	err              error
}

func (o *chatCLIOutput) Write(data []byte) (int, error) {
	if len(data) > 0 {
		o.lastOutput.Store(time.Now().UnixNano())
		o.received.Store(true)
	}
	_, _ = o.raw.Write(data)
	for rest := data; len(rest) != 0; {
		line, tail, closed := bytes.Cut(rest, []byte{'\n'})
		if !o.discard && len(o.line)+len(line) <= 256<<10 {
			o.line = append(o.line, line...)
		} else {
			o.discard = true
		}
		if closed {
			if !o.discard {
				o.parse(o.line)
			}
			o.line = o.line[:0]
			o.discard = false
		}
		rest = tail
	}
	return len(data), nil
}

func (o *chatCLIOutput) appendText(text string) {
	if text != "" {
		text = tidyExecutorText(text)
		_, _ = o.text.Write([]byte(text))
		o.progress.appendText(text)
	}
}

// appendNarration 把 CodeBuddy 的思考/检索过程逐行留下，顺序与 CLI 输出一致。
// 关键：同时写进 progress，执行过程中前端就能看到「思考 / 搜索 / 修改」，
// 而不是一直停在「等待执行器输出…」直到结束才一次性吐出全部过程。
func (o *chatCLIOutput) appendNarration(text string) {
	text = strings.TrimSpace(stripAnsi(text))
	if text == "" {
		return
	}
	o.writeNarration(text + "\n")
}

func (o *chatCLIOutput) writeNarration(text string) {
	_, _ = o.narration.Write([]byte(text))
	o.progress.appendText(text)
}

func (o *chatCLIOutput) appendThinking(text string) {
	if !o.narrated {
		o.appendNarration("深度思考")
		o.narrated = true
	}
	if text = stripAnsi(text); text != "" {
		o.writeNarration(text)
		o.thinkingOpen = true
	}
}

func (o *chatCLIOutput) closeThinking() {
	if o.thinkingOpen {
		o.writeNarration("\n")
		o.thinkingOpen = false
	}
}

func (o *chatCLIOutput) parse(line []byte) {
	var e struct {
		Type    string          `json:"type"`
		Subtype string          `json:"subtype"`
		Result  string          `json:"result"`
		IsError bool            `json:"is_error"`
		Message json.RawMessage `json:"message"`
		Usage   struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
		Event struct {
			Type  string     `json:"type"`
			Index int        `json:"index"`
			Block cliContent `json:"content_block"`
			Delta cliContent `json:"delta"`
		} `json:"event"`
		Part struct {
			ID     string `json:"id"`
			Text   string `json:"text"`
			Tool   string `json:"tool"`
			CallID string `json:"callID"`
			State  struct {
				Status string          `json:"status"`
				Title  string          `json:"title"`
				Input  json.RawMessage `json:"input"`
			} `json:"state"`
			// OpenCode step_finish 的 token 占用：input 已含 cache.read，total 是聚合值。
			Tokens *struct {
				Input     int `json:"input"`
				Output    int `json:"output"`
				Reasoning int `json:"reasoning"`
				Total     int `json:"total"`
			} `json:"tokens"`
		} `json:"part"`
		Item struct {
			ID     string          `json:"id"`
			Type   string          `json:"type"`
			Text   string          `json:"text"`
			Status string          `json:"status"`
			Input  json.RawMessage `json:"input"`
		} `json:"item"`
	}
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return
	}
	if line[0] != '{' {
		o.appendText(stripAnsi(string(line)) + "\n")
		return
	}
	if json.Unmarshal(line, &e) != nil {
		return
	}
	switch e.Type {
	case "system":
		// CodeBuddy / Claude 在启动时先发一条 system/init（含工具清单、模型等内部元数据）。
		// 它是执行器已经就绪的信号：推一行简短状态进实时进展，用户就不必对着
		// 「等待执行器输出…」干等；同时绝不能把这段原始 JSON 当答案展示。
		if e.Subtype == "init" {
			o.progress.appendText(o.executor + " 已启动，正在理解任务…\n")
		}
	case "stream_event":
		switch e.Event.Type {
		case "message_start":
			o.closeThinking()
			o.partial = false
			o.narrated = false
			clear(o.streamedThinking)
		case "content_block_delta":
			switch e.Event.Delta.Type {
			case "text_delta":
				o.closeThinking()
				o.partial = true
				o.appendText(e.Event.Delta.Text)
			case "thinking_delta":
				if e.Event.Delta.Thinking != "" {
					if o.streamedThinking == nil {
						o.streamedThinking = make(map[int]bool)
					}
					o.streamedThinking[e.Event.Index] = true
					o.appendThinking(e.Event.Delta.Thinking)
				}
			}
		case "content_block_stop", "message_stop":
			o.closeThinking()
		case "content_block_start":
			o.closeThinking()
			switch e.Event.Block.Type {
			case "tool_use":
				o.progress.tool(e.Event.Block.ID, e.Event.Block.Name, "running", cliToolDetail(e.Event.Block.Name, e.Event.Block.Input))
				if o.executor == "codebuddy" {
					o.appendNarration(cliNarration(e.Event.Block.Name, e.Event.Block.Input))
				}
			case "thinking":
				o.appendThinking("")
			}
		}
	case "assistant", "user":
		var message struct {
			Content []cliContent `json:"content"`
		}
		if json.Unmarshal(e.Message, &message) != nil {
			return
		}
		o.closeThinking()
		for index, part := range message.Content {
			switch part.Type {
			case "text":
				if e.Type == "assistant" && !o.partial {
					o.appendText(part.Text + "\n")
				}
			case "thinking", "redacted_thinking":
				if e.Type == "assistant" && o.executor == "codebuddy" && !o.streamedThinking[index] {
					text := part.Text
					if text == "" {
						text = part.Thinking
					}
					o.appendThinking(strings.TrimSpace(text))
					o.closeThinking()
				}
			case "tool_use":
				o.progress.tool(part.ID, part.Name, "running", cliToolDetail(part.Name, part.Input))
				if e.Type == "assistant" && o.executor == "codebuddy" {
					o.appendNarration(cliNarration(part.Name, part.Input))
				}
			case "tool_result":
				o.progress.tool(part.ToolUseID, "", cliToolStatus(part.IsError), "")
				o.progress.toolResult(part.ToolUseID, cliToolResultText(part))
			}
		}
	case "result":
		o.result = e.Result
		// 执行器在结果事件里带 usage 时记下真实 token 用量。
		if e.Usage.InputTokens > 0 || e.Usage.OutputTokens > 0 {
			o.progress.addUsage(e.Usage.InputTokens, e.Usage.OutputTokens)
		}
		if e.IsError {
			o.err = errors.New("执行器返回失败结果")
		}
	case "step_finish", "step-finish":
		// OpenCode 每轮结束时上报本轮 token 占用。input 已含 cache.read，total 为聚合值；
		// 取 total（无 total 时用 input+output+reasoning），代表最近一轮实际占用的上下文，
		// 供前端按「已用 / 窗口」显示上下文进度。这里取最近值、不累加。
		if t := e.Part.Tokens; t != nil {
			used := t.Total
			if used <= 0 {
				used = t.Input + t.Output + t.Reasoning
			}
			if used > 0 {
				o.progress.setContext(used, 0)
			}
		}
	case "text":
		if o.executor == "opencode" {
			o.appendText(e.Part.Text + "\n")
		}
	case "tool_use":
		key := e.Part.CallID
		if key == "" {
			key = e.Part.ID
		}
		status := e.Part.State.Status
		if status == "error" {
			status = "failed"
		} else if status != "completed" {
			status = "running"
		}
		// OpenCode 的工具详情在 part.state：title 通常是命令或文件名，
		// input 是结构化参数（command/filePath 等）。两者都取，尽量给出可读的一步说明。
		detail := strings.TrimSpace(e.Part.State.Title)
		if detail == "" {
			detail = cliToolDetail(e.Part.Tool, e.Part.State.Input)
		}
		o.progress.tool(key, e.Part.Tool, status, detail)
	case "item.started", "item.completed":
		switch e.Item.Type {
		case "agent_message":
			if e.Type == "item.completed" {
				o.appendText(e.Item.Text + "\n")
			}
		case "command_execution", "file_change", "mcp_tool_call", "web_search":
			status := "running"
			if e.Type == "item.completed" {
				status = cliToolStatus(e.Item.Status == "failed")
			}
			o.progress.tool(e.Item.ID, e.Item.Type, status, cliToolDetail(e.Item.Type, e.Item.Input))
			if e.Type == "item.completed" && e.Item.Text != "" {
				o.progress.toolResult(e.Item.ID, e.Item.Text)
			}
		}
	case "error", "turn.failed":
		if o.executor != "opencode" {
			o.err = errors.New("执行器返回失败事件")
		} else if _, err := parseOpencodeEvents(string(line)); err != nil {
			o.err = err
		}
	}
}

func cliToolStatus(failed bool) string {
	if failed {
		return "failed"
	}
	return "completed"
}

// cliNarration 把工具调用翻译成 CodeBuddy 界面里的过程行（搜索 / 文件变更）。
func cliNarration(name string, raw json.RawMessage) string {
	var input struct {
		Query       string `json:"query"`
		SearchQuery string `json:"search_query"`
		Pattern     string `json:"pattern"`
		Path        string `json:"path"`
		FilePath    string `json:"file_path"`
		File        string `json:"filePath"`
	}
	_ = json.Unmarshal(raw, &input)
	lower := strings.ToLower(name)
	switch {
	case lower == "read", lower == "cat", lower == "view":
		path := input.FilePath
		if path == "" {
			path = input.File
		}
		if path == "" {
			path = input.Path
		}
		if path == "" {
			return "查看文件"
		}
		return "读取 " + path
	case strings.Contains(lower, "search"), lower == "grep", lower == "glob":
		query := input.Query
		if query == "" {
			query = input.SearchQuery
		}
		if query == "" {
			query = input.Pattern
		}
		if query == "" {
			query = input.Path
		}
		if query == "" {
			return "搜索"
		}
		return "搜索 " + query
	case lower == "write", lower == "edit", lower == "multiedit", lower == "apply_patch", lower == "file_change":
		path := input.FilePath
		if path == "" {
			path = input.File
		}
		if path == "" {
			path = input.Path
		}
		verb := "修改"
		if lower == "write" {
			verb = "写入"
		}
		if path == "" {
			return verb + "文件"
		}
		return verb + " " + path
	default:
		return ""
	}
}

func (o *chatCLIOutput) finish() (string, error) {
	if !o.discard && len(o.line) != 0 {
		o.parse(o.line)
	}
	narration := ""
	if o.executor == "codebuddy" {
		narration = strings.TrimSpace(stripAnsi(o.narration.String()))
	}
	result := ""
	if o.result != "" {
		result = tidyExecutorText(stripAnsi(o.result))
	} else if output := strings.TrimSpace(o.text.String()); output != "" {
		result = tidyExecutorText(stripAnsi(output))
	}
	if narration != "" {
		if result != "" && result != narration {
			return narration + "\n" + result, o.err
		}
		return narration, o.err
	}
	if result != "" {
		return result, o.err
	}
	output, err := summarizeExecutorOutput(o.executor, o.raw.String())
	return output, errors.Join(o.err, err)
}
