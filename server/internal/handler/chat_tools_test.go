package handler

import "testing"

func TestOnlyProjectToolsAllowsProjectCallsInConversation(t *testing.T) {
	if !onlyProjectTools([]ToolCall{{Name: "openiter_read_file"}, {Name: "openiter_run_script"}}) {
		t.Fatal("project tools should be allowed in conversation mode")
	}
	if onlyProjectTools([]ToolCall{{Name: "openiter_read_file"}, {Name: "openiter_create_work_item"}}) {
		t.Fatal("platform tool calls must still be rejected in conversation mode")
	}
	if onlyProjectTools(nil) {
		t.Fatal("empty tool call list must not be treated as project-only")
	}
}
