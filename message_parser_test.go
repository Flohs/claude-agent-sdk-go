package claude

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestParseMessage_NilData(t *testing.T) {
	_, err := ParseMessage(nil)
	if err == nil {
		t.Fatal("expected error for nil data")
	}
	if _, ok := err.(*MessageParseError); !ok {
		t.Fatalf("expected MessageParseError, got %T", err)
	}
}

func TestParseMessage_MissingType(t *testing.T) {
	_, err := ParseMessage(map[string]any{"foo": "bar"})
	if err == nil {
		t.Fatal("expected error for missing type")
	}
}

func TestParseMessage_UnknownType(t *testing.T) {
	msg, err := ParseMessage(map[string]any{"type": "future_type"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if msg != nil {
		t.Fatal("expected nil for unknown type")
	}
}

func TestParseMessage_UserMessage_StringContent(t *testing.T) {
	data := map[string]any{
		"type": "user",
		"message": map[string]any{
			"content": "hello world",
		},
		"uuid": "test-uuid",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	user, ok := msg.(*UserMessage)
	if !ok {
		t.Fatalf("expected *UserMessage, got %T", msg)
	}
	if user.Content != "hello world" {
		t.Fatalf("expected content 'hello world', got %v", user.Content)
	}
	if user.UUID != "test-uuid" {
		t.Fatalf("expected uuid 'test-uuid', got %s", user.UUID)
	}
	if user.IsMeta {
		t.Fatalf("expected IsMeta false when absent, got true")
	}
}

func TestParseMessage_UserMessage_PastedContent(t *testing.T) {
	data := map[string]any{
		"type": "user",
		"message": map[string]any{
			"content": "typed prompt",
		},
		"pasted_content": []any{
			"pasted text one",
			[]any{
				map[string]any{"type": "text", "text": "pasted block"},
			},
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	user, ok := msg.(*UserMessage)
	if !ok {
		t.Fatalf("expected *UserMessage, got %T", msg)
	}
	if len(user.PastedContent) != 2 {
		t.Fatalf("expected 2 pasted content entries, got %d", len(user.PastedContent))
	}
	if s, ok := user.PastedContent[0].(string); !ok || s != "pasted text one" {
		t.Fatalf("expected first entry to be string 'pasted text one', got %#v", user.PastedContent[0])
	}
	blocks, ok := user.PastedContent[1].([]ContentBlock)
	if !ok || len(blocks) != 1 {
		t.Fatalf("expected second entry to be []ContentBlock with 1 block, got %#v", user.PastedContent[1])
	}
}

func TestParseMessage_UserMessage_PastedContent_Absent(t *testing.T) {
	data := map[string]any{
		"type": "user",
		"message": map[string]any{
			"content": "typed prompt",
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	user, ok := msg.(*UserMessage)
	if !ok {
		t.Fatalf("expected *UserMessage, got %T", msg)
	}
	if user.PastedContent != nil {
		t.Fatalf("expected nil PastedContent when absent, got %#v", user.PastedContent)
	}
}

func TestParseMessage_UserMessage_InlinePastes(t *testing.T) {
	data := map[string]any{
		"type": "user",
		"message": map[string]any{
			"content": "typed prompt with inline paste",
		},
		"inline_pastes": []any{
			"inline paste one",
			"inline paste two",
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	user, ok := msg.(*UserMessage)
	if !ok {
		t.Fatalf("expected *UserMessage, got %T", msg)
	}
	if len(user.InlinePastes) != 2 {
		t.Fatalf("expected 2 inline paste entries, got %d", len(user.InlinePastes))
	}
	if user.InlinePastes[0] != "inline paste one" || user.InlinePastes[1] != "inline paste two" {
		t.Fatalf("unexpected InlinePastes content: %#v", user.InlinePastes)
	}
}

func TestParseMessage_UserMessage_InlinePastes_Absent(t *testing.T) {
	data := map[string]any{
		"type": "user",
		"message": map[string]any{
			"content": "typed prompt",
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	user, ok := msg.(*UserMessage)
	if !ok {
		t.Fatalf("expected *UserMessage, got %T", msg)
	}
	if user.InlinePastes != nil {
		t.Fatalf("expected nil InlinePastes when absent, got %#v", user.InlinePastes)
	}
}

func TestParseMessage_UserMessage_IsMeta(t *testing.T) {
	data := map[string]any{
		"type": "user",
		"message": map[string]any{
			"content": "synthetic",
		},
		"isMeta": true,
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	user, ok := msg.(*UserMessage)
	if !ok {
		t.Fatalf("expected *UserMessage, got %T", msg)
	}
	if !user.IsMeta {
		t.Fatalf("expected IsMeta true, got false")
	}
}

func TestParseMessage_UserMessage_ToolResultMeta(t *testing.T) {
	data := map[string]any{
		"type": "user",
		"message": map[string]any{
			"content": "denied",
		},
		"tool_result_meta": map[string]any{
			"non_execution_kind": "denied",
			"user_feedback":      "not now, please ask again later",
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	user, ok := msg.(*UserMessage)
	if !ok {
		t.Fatalf("expected *UserMessage, got %T", msg)
	}
	if user.ToolResultMeta == nil {
		t.Fatal("ToolResultMeta = nil, want non-nil")
	}
	if user.ToolResultMeta.NonExecutionKind != "denied" {
		t.Errorf("ToolResultMeta.NonExecutionKind = %q, want %q", user.ToolResultMeta.NonExecutionKind, "denied")
	}
	if user.ToolResultMeta.UserFeedback != "not now, please ask again later" {
		t.Errorf("ToolResultMeta.UserFeedback = %q, want %q", user.ToolResultMeta.UserFeedback, "not now, please ask again later")
	}
}

func TestParseMessage_UserMessage_ToolResultMeta_Absent(t *testing.T) {
	data := map[string]any{
		"type": "user",
		"message": map[string]any{
			"content": "hello world",
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	user, ok := msg.(*UserMessage)
	if !ok {
		t.Fatalf("expected *UserMessage, got %T", msg)
	}
	if user.ToolResultMeta != nil {
		t.Errorf("ToolResultMeta = %+v, want nil", user.ToolResultMeta)
	}
}

func TestParseMessage_AssistantMessage(t *testing.T) {
	data := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"model": "claude-sonnet-4-5-20250514",
			"content": []any{
				map[string]any{"type": "text", "text": "Hello!"},
				map[string]any{"type": "thinking", "thinking": "Let me think...", "signature": "sig123"},
			},
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	asst, ok := msg.(*AssistantMessage)
	if !ok {
		t.Fatalf("expected *AssistantMessage, got %T", msg)
	}
	if asst.Model != "claude-sonnet-4-5-20250514" {
		t.Fatalf("expected model 'claude-sonnet-4-5-20250514', got %s", asst.Model)
	}
	if len(asst.Content) != 2 {
		t.Fatalf("expected 2 content blocks, got %d", len(asst.Content))
	}

	textBlock, ok := asst.Content[0].(TextBlock)
	if !ok {
		t.Fatalf("expected TextBlock, got %T", asst.Content[0])
	}
	if textBlock.Text != "Hello!" {
		t.Fatalf("expected text 'Hello!', got %s", textBlock.Text)
	}

	thinkingBlock, ok := asst.Content[1].(ThinkingBlock)
	if !ok {
		t.Fatalf("expected ThinkingBlock, got %T", asst.Content[1])
	}
	if thinkingBlock.Thinking != "Let me think..." {
		t.Fatalf("expected thinking text, got %s", thinkingBlock.Thinking)
	}
}

func TestParseMessage_AssistantMessage_ServerToolUseAndResult(t *testing.T) {
	data := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"model": "claude-opus-4-7",
			"content": []any{
				map[string]any{
					"type":  "server_tool_use",
					"id":    "srvtooluse_1",
					"name":  "web_search",
					"input": map[string]any{"query": "golang generics"},
				},
				map[string]any{
					"type":        "advisor_tool_result",
					"tool_use_id": "srvtooluse_1",
					"content":     map[string]any{"type": "web_search_result", "results": []any{}},
				},
			},
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	asst := msg.(*AssistantMessage)
	if len(asst.Content) != 2 {
		t.Fatalf("expected 2 blocks, got %d", len(asst.Content))
	}
	server, ok := asst.Content[0].(ServerToolUseBlock)
	if !ok {
		t.Fatalf("expected ServerToolUseBlock, got %T", asst.Content[0])
	}
	if server.Name != ServerToolWebSearch {
		t.Errorf("Name = %q, want %q", server.Name, ServerToolWebSearch)
	}
	result, ok := asst.Content[1].(ServerToolResultBlock)
	if !ok {
		t.Fatalf("expected ServerToolResultBlock, got %T", asst.Content[1])
	}
	if result.ToolUseID != "srvtooluse_1" {
		t.Errorf("ToolUseID = %q, want %q", result.ToolUseID, "srvtooluse_1")
	}
	if result.Content["type"] != "web_search_result" {
		t.Errorf("Content[type] = %v, want web_search_result", result.Content["type"])
	}
}

func TestParseMessage_AssistantMessage_TypedFields(t *testing.T) {
	data := map[string]any{
		"type":              "assistant",
		"session_id":        "sess-123",
		"uuid":              "msg-uuid-abc",
		"user_message_uuid": "user-msg-uuid-xyz",
		"message": map[string]any{
			"id":          "msg_01",
			"model":       "claude-opus-4-7",
			"stop_reason": "end_turn",
			"content": []any{
				map[string]any{"type": "text", "text": "done"},
			},
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	asst := msg.(*AssistantMessage)

	if asst.MessageID != "msg_01" {
		t.Errorf("MessageID = %q, want msg_01", asst.MessageID)
	}
	if asst.SessionID != "sess-123" {
		t.Errorf("SessionID = %q, want sess-123", asst.SessionID)
	}
	if asst.UUID != "msg-uuid-abc" {
		t.Errorf("UUID = %q, want msg-uuid-abc", asst.UUID)
	}
	if asst.StopReason != "end_turn" {
		t.Errorf("StopReason = %q, want end_turn", asst.StopReason)
	}
	if asst.UserMessageUUID != "user-msg-uuid-xyz" {
		t.Errorf("UserMessageUUID = %q, want user-msg-uuid-xyz", asst.UserMessageUUID)
	}
}

func TestParseMessage_AssistantMessage_UserMessageUUIDs(t *testing.T) {
	data := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"model":   "claude-sonnet-4-5-20250514",
			"content": []any{},
		},
		"user_message_uuid":  "um_last",
		"user_message_uuids": []any{"um_first", "um_last"},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	asst := msg.(*AssistantMessage)
	want := []string{"um_first", "um_last"}
	if !reflect.DeepEqual(asst.UserMessageUUIDs, want) {
		t.Errorf("UserMessageUUIDs = %v, want %v", asst.UserMessageUUIDs, want)
	}
}

func TestParseMessage_AssistantMessage_ResumeReason(t *testing.T) {
	data := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"model":   "claude-sonnet-4-5-20250514",
			"content": []any{},
		},
		"resume_reason": "host_draining",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	asst := msg.(*AssistantMessage)
	if asst.ResumeReason != "host_draining" {
		t.Errorf("ResumeReason = %q, want host_draining", asst.ResumeReason)
	}
}

func TestParseMessage_AssistantMessage_UserMessageUUIDsAbsent(t *testing.T) {
	data := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"model":   "claude-sonnet-4-5-20250514",
			"content": []any{},
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	asst := msg.(*AssistantMessage)
	if asst.UserMessageUUIDs != nil {
		t.Errorf("UserMessageUUIDs = %v, want nil when absent", asst.UserMessageUUIDs)
	}
}

func TestParseMessage_AssistantMessage_WithUsage(t *testing.T) {
	data := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"model": "claude-sonnet-4-5-20250514",
			"content": []any{
				map[string]any{"type": "text", "text": "Hello!"},
			},
			"usage": map[string]any{
				"input_tokens":  float64(100),
				"output_tokens": float64(50),
			},
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	asst, ok := msg.(*AssistantMessage)
	if !ok {
		t.Fatalf("expected *AssistantMessage, got %T", msg)
	}
	if asst.Usage == nil {
		t.Fatal("expected usage to be set")
	}
	if asst.Usage["input_tokens"] != float64(100) {
		t.Errorf("expected input_tokens=100, got %v", asst.Usage["input_tokens"])
	}
	if asst.Usage["output_tokens"] != float64(50) {
		t.Errorf("expected output_tokens=50, got %v", asst.Usage["output_tokens"])
	}
}

func TestParseMessage_AssistantMessage_UsageAbsent(t *testing.T) {
	data := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"model": "claude-sonnet-4-5-20250514",
			"content": []any{
				map[string]any{"type": "text", "text": "Hello!"},
			},
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	asst := msg.(*AssistantMessage)
	if asst.Usage != nil {
		t.Errorf("expected Usage to be nil when absent, got %v", asst.Usage)
	}
}

func TestParseMessage_AssistantMessage_UsageNull(t *testing.T) {
	data := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"model":   "claude-sonnet-4-5-20250514",
			"content": []any{map[string]any{"type": "text", "text": "Hi"}},
			"usage":   nil,
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	asst := msg.(*AssistantMessage)
	if asst.Usage != nil {
		t.Errorf("expected Usage to be nil for null value, got %v", asst.Usage)
	}
}

func TestParseMessage_AssistantMessage_UsageWrongType(t *testing.T) {
	data := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"model":   "claude-sonnet-4-5-20250514",
			"content": []any{map[string]any{"type": "text", "text": "Hi"}},
			"usage":   "not-a-map",
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	asst := msg.(*AssistantMessage)
	if asst.Usage != nil {
		t.Errorf("expected Usage to be nil for wrong type, got %v", asst.Usage)
	}
}

func TestParseMessage_ToolUseBlock(t *testing.T) {
	data := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"model": "test",
			"content": []any{
				map[string]any{
					"type":  "tool_use",
					"id":    "tool-123",
					"name":  "Bash",
					"input": map[string]any{"command": "ls"},
				},
			},
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	asst := msg.(*AssistantMessage)
	toolUse, ok := asst.Content[0].(ToolUseBlock)
	if !ok {
		t.Fatalf("expected ToolUseBlock, got %T", asst.Content[0])
	}
	if toolUse.Name != "Bash" {
		t.Fatalf("expected tool name 'Bash', got %s", toolUse.Name)
	}
	if toolUse.Input["command"] != "ls" {
		t.Fatalf("expected command 'ls', got %v", toolUse.Input["command"])
	}
}

func TestParseMessage_SystemMessage(t *testing.T) {
	data := map[string]any{
		"type":    "system",
		"subtype": "init",
		"foo":     "bar",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	sys, ok := msg.(*SystemMessage)
	if !ok {
		t.Fatalf("expected *SystemMessage, got %T", msg)
	}
	if sys.Subtype != "init" {
		t.Fatalf("expected subtype 'init', got %s", sys.Subtype)
	}
}

func TestParseMessage_TaskStarted(t *testing.T) {
	data := map[string]any{
		"type":        "system",
		"subtype":     "task_started",
		"task_id":     "t1",
		"description": "Running task",
		"uuid":        "u1",
		"session_id":  "s1",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	task, ok := msg.(*TaskStartedMessage)
	if !ok {
		t.Fatalf("expected *TaskStartedMessage, got %T", msg)
	}
	if task.TaskID != "t1" {
		t.Fatalf("expected task_id 't1', got %s", task.TaskID)
	}
	// TaskStartedMessage embeds SystemMessage
	if task.Subtype != "task_started" {
		t.Fatalf("expected subtype 'task_started', got %s", task.Subtype)
	}
}

func TestParseMessage_TaskProgress_Summary(t *testing.T) {
	data := map[string]any{
		"type":        "system",
		"subtype":     "task_progress",
		"task_id":     "t1",
		"description": "Reading files",
		"usage": map[string]any{
			"total_tokens": float64(1234),
			"tool_uses":    float64(5),
			"duration_ms":  float64(4200),
		},
		"uuid":           "u1",
		"session_id":     "s1",
		"last_tool_name": "Read",
		"summary":        "Inspecting the transport layer to diagnose the stdin close race.",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	progress, ok := msg.(*TaskProgressMessage)
	if !ok {
		t.Fatalf("expected *TaskProgressMessage, got %T", msg)
	}
	if progress.Summary != "Inspecting the transport layer to diagnose the stdin close race." {
		t.Errorf("Summary = %q, want the full summary", progress.Summary)
	}
	if progress.LastToolName != "Read" {
		t.Errorf("LastToolName = %q, want Read", progress.LastToolName)
	}
	if progress.Usage.TotalTokens != 1234 {
		t.Errorf("Usage.TotalTokens = %d, want 1234", progress.Usage.TotalTokens)
	}
}

func TestParseMessage_TaskProgress_SummaryAbsent(t *testing.T) {
	data := map[string]any{
		"type":       "system",
		"subtype":    "task_progress",
		"task_id":    "t1",
		"uuid":       "u1",
		"session_id": "s1",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	progress := msg.(*TaskProgressMessage)
	if progress.Summary != "" {
		t.Errorf("Summary = %q, want empty when absent", progress.Summary)
	}
	if progress.Blocked {
		t.Errorf("Blocked = true, want false when absent")
	}
}

func TestParseMessage_TaskProgress_Blocked(t *testing.T) {
	data := map[string]any{
		"type":       "system",
		"subtype":    "task_progress",
		"task_id":    "t1",
		"uuid":       "u1",
		"session_id": "s1",
		"blocked":    true,
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	progress := msg.(*TaskProgressMessage)
	if !progress.Blocked {
		t.Errorf("Blocked = false, want true")
	}
}

func TestParseMessage_ResultMessage(t *testing.T) {
	cost := 0.05
	data := map[string]any{
		"type":            "result",
		"subtype":         "success",
		"duration_ms":     float64(1000),
		"duration_api_ms": float64(800),
		"is_error":        false,
		"num_turns":       float64(3),
		"session_id":      "sess-1",
		"total_cost_usd":  cost,
		"result":          "done",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	result, ok := msg.(*ResultMessage)
	if !ok {
		t.Fatalf("expected *ResultMessage, got %T", msg)
	}
	if result.DurationMs != 1000 {
		t.Fatalf("expected duration_ms 1000, got %d", result.DurationMs)
	}
	if result.NumTurns != 3 {
		t.Fatalf("expected num_turns 3, got %d", result.NumTurns)
	}
	if result.TotalCostUSD == nil || *result.TotalCostUSD != cost {
		t.Fatalf("expected cost %f, got %v", cost, result.TotalCostUSD)
	}
}

func TestParseMessage_ResultMessage_TerminalReason(t *testing.T) {
	data := map[string]any{
		"type":            "result",
		"subtype":         "success",
		"duration_ms":     1000,
		"duration_api_ms": 900,
		"is_error":        false,
		"num_turns":       1,
		"session_id":      "s",
		"terminal_reason": "max_turns",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result := msg.(*ResultMessage)
	if result.TerminalReason != "max_turns" {
		t.Errorf("TerminalReason = %q, want max_turns", result.TerminalReason)
	}
}

func TestParseMessage_ResultMessage_FastMode(t *testing.T) {
	data := map[string]any{
		"type":                      "result",
		"subtype":                   "success",
		"duration_ms":               1000,
		"duration_api_ms":           900,
		"is_error":                  false,
		"num_turns":                 1,
		"session_id":                "s",
		"fast_mode_state":           "cooldown",
		"fast_mode_disabled_reason": "extra_usage_disabled",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result := msg.(*ResultMessage)
	if result.FastModeState != FastModeStateCooldown {
		t.Errorf("FastModeState = %q, want %q", result.FastModeState, FastModeStateCooldown)
	}
	if result.FastModeDisabledReason != FastModeDisabledReasonExtraUsageDisabled {
		t.Errorf("FastModeDisabledReason = %q, want %q", result.FastModeDisabledReason, FastModeDisabledReasonExtraUsageDisabled)
	}
}

func TestParseMessage_ResultMessage_ModelUsage(t *testing.T) {
	data := map[string]any{
		"type":            "result",
		"subtype":         "success",
		"duration_ms":     1000,
		"duration_api_ms": 900,
		"is_error":        false,
		"num_turns":       1,
		"session_id":      "s",
		"modelUsage": map[string]any{
			"claude-opus-4-8": map[string]any{
				"inputTokens":                         float64(100),
				"outputTokens":                        float64(50),
				"thinkingTokens":                      float64(30),
				"cacheReadInputTokens":                float64(10),
				"cacheCreationInputTokens":            float64(5),
				"cacheCreationEphemeral5mInputTokens": float64(3),
				"cacheCreationEphemeral1hInputTokens": float64(1),
				"webSearchRequests":                   float64(2),
				"costUSD":                             0.25,
				"contextWindow":                       float64(200000),
				"maxOutputTokens":                     float64(8192),
				"canonicalModel":                      "claude-opus-4-7",
				"provider":                            "firstParty",
				"costBasis":                           "managed",
			},
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result := msg.(*ResultMessage)
	u, ok := result.ModelUsage["claude-opus-4-8"]
	if !ok {
		t.Fatalf("expected model usage entry for claude-opus-4-8, got %v", result.ModelUsage)
	}
	if u.InputTokens != 100 || u.OutputTokens != 50 || u.CacheReadInputTokens != 10 ||
		u.CacheCreationInputTokens != 5 || u.WebSearchRequests != 2 || u.CostUSD != 0.25 ||
		u.ContextWindow != 200000 || u.MaxOutputTokens != 8192 ||
		u.CanonicalModel != "claude-opus-4-7" || u.Provider != "firstParty" || u.CostBasis != "managed" {
		t.Errorf("unexpected ModelUsage entry: %+v", u)
	}
	if u.ThinkingTokens == nil {
		t.Fatal("ThinkingTokens is nil, want 30")
	}
	if *u.ThinkingTokens != 30 {
		t.Errorf("*ThinkingTokens = %d, want 30", *u.ThinkingTokens)
	}
	if u.CacheCreationEphemeral5mInputTokens == nil || *u.CacheCreationEphemeral5mInputTokens != 3 {
		t.Errorf("CacheCreationEphemeral5mInputTokens = %v, want 3", u.CacheCreationEphemeral5mInputTokens)
	}
	if u.CacheCreationEphemeral1hInputTokens == nil || *u.CacheCreationEphemeral1hInputTokens != 1 {
		t.Errorf("CacheCreationEphemeral1hInputTokens = %v, want 1", u.CacheCreationEphemeral1hInputTokens)
	}
}

func TestParseMessage_ResultMessage_ModelUsage_ThinkingTokensAbsent(t *testing.T) {
	data := map[string]any{
		"type":            "result",
		"subtype":         "success",
		"duration_ms":     1000,
		"duration_api_ms": 900,
		"is_error":        false,
		"num_turns":       1,
		"session_id":      "s",
		"modelUsage": map[string]any{
			"claude-opus-4-8": map[string]any{
				"inputTokens":  float64(100),
				"outputTokens": float64(50),
			},
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	result := msg.(*ResultMessage)
	u, ok := result.ModelUsage["claude-opus-4-8"]
	if !ok {
		t.Fatalf("expected model usage entry for claude-opus-4-8, got %v", result.ModelUsage)
	}
	if u.ThinkingTokens != nil {
		t.Errorf("ThinkingTokens = %v, want nil when absent", *u.ThinkingTokens)
	}
	if u.CacheCreationEphemeral5mInputTokens != nil || u.CacheCreationEphemeral1hInputTokens != nil {
		t.Errorf("cache lifetime split = %v / %v, want nil when absent", u.CacheCreationEphemeral5mInputTokens, u.CacheCreationEphemeral1hInputTokens)
	}
}

func TestParseMessage_ResultMessage_StopReasonPresent(t *testing.T) {
	data := map[string]any{
		"type":        "result",
		"subtype":     "success",
		"duration_ms": float64(500),
		"is_error":    false,
		"num_turns":   float64(1),
		"session_id":  "sess-1",
		"stop_reason": "end_turn",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	result := msg.(*ResultMessage)
	if result.StopReason != "end_turn" {
		t.Errorf("StopReason = %q, want %q", result.StopReason, "end_turn")
	}
}

func TestParseMessage_ResultMessage_StopReasonNull(t *testing.T) {
	data := map[string]any{
		"type":        "result",
		"subtype":     "success",
		"duration_ms": float64(500),
		"is_error":    false,
		"num_turns":   float64(1),
		"session_id":  "sess-1",
		"stop_reason": nil,
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	result := msg.(*ResultMessage)
	if result.StopReason != "" {
		t.Errorf("StopReason = %q, want empty string for nil", result.StopReason)
	}
}

func TestParseMessage_ResultMessage_StopReasonAbsent(t *testing.T) {
	data := map[string]any{
		"type":        "result",
		"subtype":     "success",
		"duration_ms": float64(500),
		"is_error":    false,
		"num_turns":   float64(1),
		"session_id":  "sess-1",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	result := msg.(*ResultMessage)
	if result.StopReason != "" {
		t.Errorf("StopReason = %q, want empty string for absent field", result.StopReason)
	}
}

func TestParseMessage_ConversationReset(t *testing.T) {
	data := map[string]any{
		"type":                "conversation_reset",
		"new_conversation_id": "d2f4a573-ca99-42a2-bb7a-905b40c908e8",
		"uuid":                "msg-1",
		"session_id":          "66694129-ce74-4ee1-9b0f-994155ac97ba",
		"trigger":             "clear",
		"user_message_uuid":   "msg-0",
		"timestamp":           "2026-09-24T00:00:00Z",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	event, ok := msg.(*ConversationResetMessage)
	if !ok {
		t.Fatalf("expected *ConversationResetMessage, got %T", msg)
	}
	if event.NewConversationID != "d2f4a573-ca99-42a2-bb7a-905b40c908e8" {
		t.Errorf("NewConversationID = %q, want %q", event.NewConversationID, "d2f4a573-ca99-42a2-bb7a-905b40c908e8")
	}
	if event.UUID != "msg-1" {
		t.Errorf("UUID = %q, want %q", event.UUID, "msg-1")
	}
	if event.SessionID != "66694129-ce74-4ee1-9b0f-994155ac97ba" {
		t.Errorf("SessionID = %q, want %q", event.SessionID, "66694129-ce74-4ee1-9b0f-994155ac97ba")
	}
	if event.Trigger != ConversationResetTriggerClear {
		t.Errorf("Trigger = %q, want %q", event.Trigger, ConversationResetTriggerClear)
	}
	if event.UserMessageUUID != "msg-0" {
		t.Errorf("UserMessageUUID = %q, want %q", event.UserMessageUUID, "msg-0")
	}
	if event.Timestamp != "2026-09-24T00:00:00Z" {
		t.Errorf("Timestamp = %q, want %q", event.Timestamp, "2026-09-24T00:00:00Z")
	}

	// Verify it can be used as a Message interface.
	if Message(msg) == nil {
		t.Errorf("expected non-nil Message interface")
	}
}

func TestParseMessage_ConversationReset_OptionalFieldsAbsent(t *testing.T) {
	data := map[string]any{
		"type":                "conversation_reset",
		"new_conversation_id": "d2f4a573-ca99-42a2-bb7a-905b40c908e8",
		"uuid":                "msg-1",
		"session_id":          "66694129-ce74-4ee1-9b0f-994155ac97ba",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	event, ok := msg.(*ConversationResetMessage)
	if !ok {
		t.Fatalf("expected *ConversationResetMessage, got %T", msg)
	}
	if event.Trigger != "" {
		t.Errorf("Trigger = %q, want empty", event.Trigger)
	}
	if event.UserMessageUUID != "" {
		t.Errorf("UserMessageUUID = %q, want empty", event.UserMessageUUID)
	}
	if event.Timestamp != "" {
		t.Errorf("Timestamp = %q, want empty", event.Timestamp)
	}
}

func TestParseMessage_ConversationReset_MissingField(t *testing.T) {
	tests := []struct {
		name string
		data map[string]any
	}{
		{
			name: "missing new_conversation_id",
			data: map[string]any{"type": "conversation_reset", "uuid": "u", "session_id": "s"},
		},
		{
			name: "missing uuid",
			data: map[string]any{"type": "conversation_reset", "new_conversation_id": "c", "session_id": "s"},
		},
		{
			name: "missing session_id",
			data: map[string]any{"type": "conversation_reset", "new_conversation_id": "c", "uuid": "u"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseMessage(tt.data)
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			if _, ok := err.(*MessageParseError); !ok {
				t.Fatalf("expected *MessageParseError, got %T", err)
			}
		})
	}
}

func TestParseMessage_RateLimitEvent(t *testing.T) {
	utilization := float64(0.85)
	data := map[string]any{
		"type":       "rate_limit_event",
		"uuid":       "rl-uuid-1",
		"session_id": "sess-rl-1",
		"rate_limit_info": map[string]any{
			"status":          "allowed_warning",
			"resets_at":       "2026-03-20T12:00:00Z",
			"rate_limit_type": "token",
			"utilization":     utilization,
			"overage_status":  "active",
			"limit_scope":     "group_pool",
			"overage_enabled": true,
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	event, ok := msg.(*RateLimitEvent)
	if !ok {
		t.Fatalf("expected *RateLimitEvent, got %T", msg)
	}
	if event.Type != "rate_limit_event" {
		t.Errorf("expected type 'rate_limit_event', got %s", event.Type)
	}
	if event.UUID != "rl-uuid-1" {
		t.Errorf("expected UUID 'rl-uuid-1', got %s", event.UUID)
	}
	if event.SessionID != "sess-rl-1" {
		t.Errorf("expected SessionID 'sess-rl-1', got %s", event.SessionID)
	}
	if event.RateLimitInfo.Status != RateLimitStatusAllowedWarning {
		t.Errorf("expected status 'allowed_warning', got %s", event.RateLimitInfo.Status)
	}
	if event.RateLimitInfo.ResetsAt == nil || *event.RateLimitInfo.ResetsAt != "2026-03-20T12:00:00Z" {
		t.Errorf("expected resets_at '2026-03-20T12:00:00Z', got %v", event.RateLimitInfo.ResetsAt)
	}
	if event.RateLimitInfo.RateLimitType == nil || *event.RateLimitInfo.RateLimitType != "token" {
		t.Errorf("expected rate_limit_type 'token', got %v", event.RateLimitInfo.RateLimitType)
	}
	if event.RateLimitInfo.Utilization == nil || *event.RateLimitInfo.Utilization != 0.85 {
		t.Errorf("expected utilization 0.85, got %v", event.RateLimitInfo.Utilization)
	}
	if event.RateLimitInfo.OverageStatus == nil || *event.RateLimitInfo.OverageStatus != "active" {
		t.Errorf("expected overage_status 'active', got %v", event.RateLimitInfo.OverageStatus)
	}
	if event.RateLimitInfo.OverageResetsAt != nil {
		t.Errorf("expected overage_resets_at nil, got %v", event.RateLimitInfo.OverageResetsAt)
	}
	if event.RateLimitInfo.LimitScope == nil || *event.RateLimitInfo.LimitScope != "group_pool" {
		t.Errorf("expected limit_scope 'group_pool', got %v", event.RateLimitInfo.LimitScope)
	}
	if event.RateLimitInfo.OverageEnabled == nil || !*event.RateLimitInfo.OverageEnabled {
		t.Errorf("expected overage_enabled true, got %v", event.RateLimitInfo.OverageEnabled)
	}
}

func TestParseMessage_RateLimitEvent_Minimal(t *testing.T) {
	data := map[string]any{
		"type": "rate_limit_event",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	event, ok := msg.(*RateLimitEvent)
	if !ok {
		t.Fatalf("expected *RateLimitEvent, got %T", msg)
	}
	if event.Type != "rate_limit_event" {
		t.Errorf("expected type 'rate_limit_event', got %s", event.Type)
	}
	if event.RateLimitInfo.Status != "" {
		t.Errorf("expected empty status for minimal event, got %s", event.RateLimitInfo.Status)
	}
}

func TestParseMessage_RateLimitEvent_ImplementsMessage(t *testing.T) {
	data := map[string]any{
		"type": "rate_limit_event",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify it can be used as a Message interface
	m := Message(msg)
	if m == nil {
		t.Fatal("expected non-nil Message")
	}

	// Verify type switch works
	switch m.(type) {
	case *RateLimitEvent:
		// expected
	default:
		t.Errorf("expected *RateLimitEvent in type switch, got %T", m)
	}
}

func TestParseMessage_ToolProgress(t *testing.T) {
	errorStatus := 503
	data := map[string]any{
		"type":                 "tool_progress",
		"tool_use_id":          "toolu_1",
		"tool_name":            "Task",
		"parent_tool_use_id":   "toolu_parent",
		"elapsed_time_seconds": 12.5,
		"task_id":              "task-1",
		"uuid":                 "tp-uuid-1",
		"session_id":           "sess-tp-1",
		"heartbeat":            true,
		"subagent_type":        "general-purpose",
		"description":          "Searching the codebase",
		"subagent_retry": map[string]any{
			"agent_id":       "agent-1",
			"attempt":        2,
			"max_retries":    5,
			"retry_delay_ms": 1000,
			"error_status":   float64(errorStatus),
			"error_category": "overloaded",
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	tp, ok := msg.(*ToolProgressMessage)
	if !ok {
		t.Fatalf("expected *ToolProgressMessage, got %T", msg)
	}
	if tp.ToolUseID != "toolu_1" {
		t.Errorf("expected ToolUseID 'toolu_1', got %s", tp.ToolUseID)
	}
	if tp.ToolName != "Task" {
		t.Errorf("expected ToolName 'Task', got %s", tp.ToolName)
	}
	if tp.ParentToolUseID == nil || *tp.ParentToolUseID != "toolu_parent" {
		t.Errorf("expected ParentToolUseID 'toolu_parent', got %v", tp.ParentToolUseID)
	}
	if tp.ElapsedTimeSeconds != 12.5 {
		t.Errorf("expected ElapsedTimeSeconds 12.5, got %v", tp.ElapsedTimeSeconds)
	}
	if tp.TaskID != "task-1" {
		t.Errorf("expected TaskID 'task-1', got %s", tp.TaskID)
	}
	if tp.UUID != "tp-uuid-1" {
		t.Errorf("expected UUID 'tp-uuid-1', got %s", tp.UUID)
	}
	if tp.SessionID != "sess-tp-1" {
		t.Errorf("expected SessionID 'sess-tp-1', got %s", tp.SessionID)
	}
	if !tp.Heartbeat {
		t.Error("expected Heartbeat true")
	}
	if tp.SubagentType != "general-purpose" {
		t.Errorf("expected SubagentType 'general-purpose', got %s", tp.SubagentType)
	}
	if tp.Description != "Searching the codebase" {
		t.Errorf("expected Description 'Searching the codebase', got %s", tp.Description)
	}
	if tp.SubagentRetry == nil {
		t.Fatal("expected non-nil SubagentRetry")
	}
	if tp.SubagentRetry.AgentID != "agent-1" {
		t.Errorf("expected AgentID 'agent-1', got %s", tp.SubagentRetry.AgentID)
	}
	if tp.SubagentRetry.Attempt != 2 {
		t.Errorf("expected Attempt 2, got %d", tp.SubagentRetry.Attempt)
	}
	if tp.SubagentRetry.MaxRetries != 5 {
		t.Errorf("expected MaxRetries 5, got %d", tp.SubagentRetry.MaxRetries)
	}
	if tp.SubagentRetry.RetryDelayMs != 1000 {
		t.Errorf("expected RetryDelayMs 1000, got %d", tp.SubagentRetry.RetryDelayMs)
	}
	if tp.SubagentRetry.ErrorStatus == nil || *tp.SubagentRetry.ErrorStatus != errorStatus {
		t.Errorf("expected ErrorStatus %d, got %v", errorStatus, tp.SubagentRetry.ErrorStatus)
	}
	if tp.SubagentRetry.ErrorCategory != "overloaded" {
		t.Errorf("expected ErrorCategory 'overloaded', got %s", tp.SubagentRetry.ErrorCategory)
	}
}

func TestParseMessage_ToolProgress_Minimal(t *testing.T) {
	data := map[string]any{
		"type":                 "tool_progress",
		"tool_use_id":          "toolu_2",
		"tool_name":            "Bash",
		"parent_tool_use_id":   nil,
		"elapsed_time_seconds": 0.5,
		"uuid":                 "tp-uuid-2",
		"session_id":           "sess-tp-2",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	tp, ok := msg.(*ToolProgressMessage)
	if !ok {
		t.Fatalf("expected *ToolProgressMessage, got %T", msg)
	}
	if tp.ToolUseID != "toolu_2" {
		t.Errorf("expected ToolUseID 'toolu_2', got %s", tp.ToolUseID)
	}
	if tp.ToolName != "Bash" {
		t.Errorf("expected ToolName 'Bash', got %s", tp.ToolName)
	}
	if tp.ParentToolUseID != nil {
		t.Errorf("expected nil ParentToolUseID, got %v", *tp.ParentToolUseID)
	}
	if tp.ElapsedTimeSeconds != 0.5 {
		t.Errorf("expected ElapsedTimeSeconds 0.5, got %v", tp.ElapsedTimeSeconds)
	}
	if tp.TaskID != "" {
		t.Errorf("expected empty TaskID, got %s", tp.TaskID)
	}
	if tp.Heartbeat {
		t.Error("expected Heartbeat false")
	}
	if tp.SubagentType != "" {
		t.Errorf("expected empty SubagentType, got %s", tp.SubagentType)
	}
	if tp.Description != "" {
		t.Errorf("expected empty Description, got %s", tp.Description)
	}
	if tp.SubagentRetry != nil {
		t.Errorf("expected nil SubagentRetry, got %v", tp.SubagentRetry)
	}
}

func TestParseMessage_ToolProgress_ImplementsMessage(t *testing.T) {
	data := map[string]any{
		"type":                 "tool_progress",
		"tool_use_id":          "toolu_3",
		"tool_name":            "Read",
		"elapsed_time_seconds": 1.0,
		"uuid":                 "tp-uuid-3",
		"session_id":           "sess-tp-3",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	m := Message(msg)
	if m == nil {
		t.Fatal("expected non-nil Message")
	}

	switch m.(type) {
	case *ToolProgressMessage:
		// expected
	default:
		t.Errorf("expected *ToolProgressMessage in type switch, got %T", m)
	}
}

func TestParseMessage_StreamEvent(t *testing.T) {
	data := map[string]any{
		"type":              "stream_event",
		"uuid":              "u1",
		"session_id":        "s1",
		"event":             map[string]any{"type": "content_block_delta"},
		"user_message_uuid": "user-msg-uuid-xyz",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	event, ok := msg.(*StreamEvent)
	if !ok {
		t.Fatalf("expected *StreamEvent, got %T", msg)
	}
	if event.UUID != "u1" {
		t.Fatalf("expected uuid 'u1', got %s", event.UUID)
	}
	if event.UserMessageUUID != "user-msg-uuid-xyz" {
		t.Fatalf("expected user_message_uuid 'user-msg-uuid-xyz', got %s", event.UserMessageUUID)
	}
}

func TestParseMessage_StreamEvent_UserMessageUUIDs(t *testing.T) {
	data := map[string]any{
		"type":               "stream_event",
		"uuid":               "u1",
		"session_id":         "s1",
		"event":              map[string]any{"type": "content_block_delta"},
		"user_message_uuid":  "um_last",
		"user_message_uuids": []any{"um_first", "um_last"},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	event := msg.(*StreamEvent)
	want := []string{"um_first", "um_last"}
	if !reflect.DeepEqual(event.UserMessageUUIDs, want) {
		t.Errorf("UserMessageUUIDs = %v, want %v", event.UserMessageUUIDs, want)
	}
}

func TestParseMessage_StreamEvent_ResumeReason(t *testing.T) {
	data := map[string]any{
		"type":          "stream_event",
		"uuid":          "u1",
		"session_id":    "s1",
		"event":         map[string]any{"type": "content_block_delta"},
		"resume_reason": "checkpoint_restore",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	event := msg.(*StreamEvent)
	if event.ResumeReason != "checkpoint_restore" {
		t.Errorf("ResumeReason = %q, want checkpoint_restore", event.ResumeReason)
	}
}

func TestParseMessage_MirrorErrorMessage(t *testing.T) {
	data := map[string]any{
		"type":    "system",
		"subtype": "mirror_error",
		"error":   "append failed: network reset",
		"uuid":    "err-uuid-123",
		"key": map[string]any{
			"project_key": "my-project",
			"session_id":  "abcd",
			"subpath":     "",
		},
		"session_id": "abcd",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	me, ok := msg.(*MirrorErrorMessage)
	if !ok {
		t.Fatalf("expected *MirrorErrorMessage, got %T", msg)
	}
	if me.Error != "append failed: network reset" {
		t.Errorf("Error = %q", me.Error)
	}
	if me.UUID != "err-uuid-123" {
		t.Errorf("UUID = %q", me.UUID)
	}
	if me.SessionID != "abcd" {
		t.Errorf("SessionID = %q", me.SessionID)
	}
	if me.Key == nil {
		t.Fatal("expected Key to be set")
	}
	if me.Key.ProjectKey != "my-project" || me.Key.SessionID != "abcd" {
		t.Errorf("Key = %+v", me.Key)
	}
	if me.Subtype != "mirror_error" {
		t.Errorf("Subtype = %q", me.Subtype)
	}
}

func TestParseMessage_MirrorErrorMessage_NullKey(t *testing.T) {
	// When the key is absent/nil, the Key pointer should remain nil and the
	// rest of the fields should populate.
	data := map[string]any{
		"type":       "system",
		"subtype":    "mirror_error",
		"error":      "adapter unavailable",
		"uuid":       "err-xyz",
		"session_id": "",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	me, ok := msg.(*MirrorErrorMessage)
	if !ok {
		t.Fatalf("expected *MirrorErrorMessage, got %T", msg)
	}
	if me.Key != nil {
		t.Errorf("expected nil Key, got %+v", me.Key)
	}
	if me.Error != "adapter unavailable" {
		t.Errorf("Error = %q", me.Error)
	}
}

func TestParseMessage_SessionStateChangedMessage(t *testing.T) {
	data := map[string]any{
		"type":       "system",
		"subtype":    "session_state_changed",
		"state":      "requires_action",
		"uuid":       "state-uuid-1",
		"session_id": "sess-1",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	sc, ok := msg.(*SessionStateChangedMessage)
	if !ok {
		t.Fatalf("expected *SessionStateChangedMessage, got %T", msg)
	}
	if sc.State != SessionStateChangedStateRequiresAction {
		t.Errorf("State = %q, want %q", sc.State, SessionStateChangedStateRequiresAction)
	}
	if sc.UUID != "state-uuid-1" {
		t.Errorf("UUID = %q", sc.UUID)
	}
	if sc.SessionID != "sess-1" {
		t.Errorf("SessionID = %q", sc.SessionID)
	}
	if sc.Subtype != "session_state_changed" {
		t.Errorf("Subtype = %q", sc.Subtype)
	}
}

func TestParseMessage_SessionStateChangedMessage_IdleAndRunning(t *testing.T) {
	states := []SessionStateChangedState{
		SessionStateChangedStateIdle,
		SessionStateChangedStateRunning,
	}
	for _, state := range states {
		data := map[string]any{
			"type":    "system",
			"subtype": "session_state_changed",
			"state":   string(state),
		}
		msg, err := ParseMessage(data)
		if err != nil {
			t.Fatalf("unexpected error for state %q: %v", state, err)
		}
		sc, ok := msg.(*SessionStateChangedMessage)
		if !ok {
			t.Fatalf("expected *SessionStateChangedMessage, got %T", msg)
		}
		if sc.State != state {
			t.Errorf("State = %q, want %q", sc.State, state)
		}
	}
}

func TestParseMessage_InformationalMessage(t *testing.T) {
	data := map[string]any{
		"type":                 "system",
		"subtype":              "informational",
		"content":              "Stop hook blocked continuation: outstanding TODOs",
		"level":                "warning",
		"tool_use_id":          "tool-1",
		"prevent_continuation": true,
		"tag":                  "feature-x",
		"uuid":                 "info-uuid-1",
		"session_id":           "sess-1",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	im, ok := msg.(*InformationalMessage)
	if !ok {
		t.Fatalf("expected *InformationalMessage, got %T", msg)
	}
	if im.Content != "Stop hook blocked continuation: outstanding TODOs" {
		t.Errorf("Content = %q", im.Content)
	}
	if im.Level != InformationalLevelWarning {
		t.Errorf("Level = %q, want %q", im.Level, InformationalLevelWarning)
	}
	if im.ToolUseID != "tool-1" {
		t.Errorf("ToolUseID = %q", im.ToolUseID)
	}
	if !im.PreventContinuation {
		t.Errorf("PreventContinuation = false, want true")
	}
	if im.Tag != "feature-x" {
		t.Errorf("Tag = %q, want %q", im.Tag, "feature-x")
	}
	if im.UUID != "info-uuid-1" {
		t.Errorf("UUID = %q", im.UUID)
	}
	if im.SessionID != "sess-1" {
		t.Errorf("SessionID = %q", im.SessionID)
	}
	if im.Subtype != "informational" {
		t.Errorf("Subtype = %q", im.Subtype)
	}
}

func TestParseMessage_InformationalMessage_Levels(t *testing.T) {
	levels := []InformationalLevel{
		InformationalLevelInfo,
		InformationalLevelNotice,
		InformationalLevelSuggestion,
		InformationalLevelWarning,
	}
	for _, level := range levels {
		data := map[string]any{
			"type":    "system",
			"subtype": "informational",
			"content": "banner",
			"level":   string(level),
		}
		msg, err := ParseMessage(data)
		if err != nil {
			t.Fatalf("unexpected error for level %q: %v", level, err)
		}
		im, ok := msg.(*InformationalMessage)
		if !ok {
			t.Fatalf("expected *InformationalMessage, got %T", msg)
		}
		if im.Level != level {
			t.Errorf("Level = %q, want %q", im.Level, level)
		}
		if im.ToolUseID != "" {
			t.Errorf("ToolUseID = %q, want empty", im.ToolUseID)
		}
		if im.PreventContinuation {
			t.Errorf("PreventContinuation = true, want false")
		}
	}
}

func TestParseMessage_BackgroundTasksChangedMessage(t *testing.T) {
	data := map[string]any{
		"type":       "system",
		"subtype":    "background_tasks_changed",
		"uuid":       "btc-uuid-1",
		"session_id": "sess-1",
		"tasks": []any{
			map[string]any{
				"task_id":     "task-1",
				"task_type":   "agent",
				"description": "Refactor the parser",
			},
			map[string]any{
				"task_id":     "task-2",
				"task_type":   "workflow",
				"description": "Run the test suite",
			},
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	btc, ok := msg.(*BackgroundTasksChangedMessage)
	if !ok {
		t.Fatalf("expected *BackgroundTasksChangedMessage, got %T", msg)
	}
	if btc.UUID != "btc-uuid-1" {
		t.Errorf("UUID = %q", btc.UUID)
	}
	if btc.SessionID != "sess-1" {
		t.Errorf("SessionID = %q", btc.SessionID)
	}
	if len(btc.Tasks) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(btc.Tasks))
	}
	want := []BackgroundTaskInfo{
		{TaskID: "task-1", TaskType: "agent", Description: "Refactor the parser"},
		{TaskID: "task-2", TaskType: "workflow", Description: "Run the test suite"},
	}
	for i, w := range want {
		if btc.Tasks[i] != w {
			t.Errorf("Tasks[%d] = %+v, want %+v", i, btc.Tasks[i], w)
		}
	}
	if btc.Subtype != "background_tasks_changed" {
		t.Errorf("Subtype = %q", btc.Subtype)
	}
}

func TestParseMessage_BackgroundTasksChangedMessage_Ambient(t *testing.T) {
	data := map[string]any{
		"type":       "system",
		"subtype":    "background_tasks_changed",
		"uuid":       "btc-uuid-3",
		"session_id": "sess-1",
		"tasks": []any{
			map[string]any{
				"task_id":     "task-1",
				"task_type":   "skip_transcript",
				"description": "Watch for live updates",
				"ambient":     true,
			},
		},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	btc := msg.(*BackgroundTasksChangedMessage)
	if len(btc.Tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(btc.Tasks))
	}
	if btc.Tasks[0].Ambient == nil || !*btc.Tasks[0].Ambient {
		t.Errorf("Ambient = %v, want true", btc.Tasks[0].Ambient)
	}
}

func TestParseMessage_BackgroundTasksChangedMessage_EmptyTasks(t *testing.T) {
	// An empty tasks list is the "no more background work" signal and must
	// round-trip as an empty (not nil) slice being acceptable either way —
	// the important thing is no error and no leftover tasks.
	data := map[string]any{
		"type":       "system",
		"subtype":    "background_tasks_changed",
		"uuid":       "btc-uuid-2",
		"session_id": "sess-1",
		"tasks":      []any{},
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	btc, ok := msg.(*BackgroundTasksChangedMessage)
	if !ok {
		t.Fatalf("expected *BackgroundTasksChangedMessage, got %T", msg)
	}
	if len(btc.Tasks) != 0 {
		t.Errorf("expected 0 tasks, got %d", len(btc.Tasks))
	}
}

func TestParseMessage_CommandLifecycleMessage(t *testing.T) {
	states := []CommandLifecycleState{
		CommandLifecycleStateQueued,
		CommandLifecycleStateStarted,
		CommandLifecycleStateCompleted,
		CommandLifecycleStateCancelled,
		CommandLifecycleStateDiscarded,
	}
	for _, state := range states {
		t.Run(string(state), func(t *testing.T) {
			data := map[string]any{
				"type":       "system",
				"subtype":    "command_lifecycle",
				"uuid":       "cmd-uuid-1",
				"session_id": "sess-1",
				"state":      string(state),
			}

			msg, err := ParseMessage(data)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			cl, ok := msg.(*CommandLifecycleMessage)
			if !ok {
				t.Fatalf("expected *CommandLifecycleMessage, got %T", msg)
			}
			if cl.CommandUUID != "cmd-uuid-1" {
				t.Errorf("CommandUUID = %q", cl.CommandUUID)
			}
			if cl.SessionID != "sess-1" {
				t.Errorf("SessionID = %q", cl.SessionID)
			}
			if cl.State != state {
				t.Errorf("State = %q, want %q", cl.State, state)
			}
			// Must still satisfy the Message interface via the embedded
			// SystemMessage, matching every other typed system subtype.
			var _ Message = cl
		})
	}
}

func TestParseMessage_CommandLifecycleMessage_MinimalPayload(t *testing.T) {
	data := map[string]any{
		"type":    "system",
		"subtype": "command_lifecycle",
		"uuid":    "cmd-uuid-2",
		"state":   "queued",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cl, ok := msg.(*CommandLifecycleMessage)
	if !ok {
		t.Fatalf("expected *CommandLifecycleMessage, got %T", msg)
	}
	if cl.SessionID != "" {
		t.Errorf("expected empty SessionID, got %q", cl.SessionID)
	}
	if cl.State != CommandLifecycleStateQueued {
		t.Errorf("State = %q", cl.State)
	}
}

// ---------------------------------------------------------------------------
// Coverage for [Unreleased] message-parser additions (#204):
// AssistantMessage.RequestID, ResultMessage.Origin / RequestID /
// APIErrorStatus / DeferredToolUse, TaskStartedMessage.SubagentType /
// TaskDescription, TaskNotificationMessage.SubagentType / TaskDescription.
// ---------------------------------------------------------------------------

func TestParseMessage_AssistantMessage_RequestID(t *testing.T) {
	data := map[string]any{
		"type":       "assistant",
		"session_id": "sess-1",
		"request_id": "req_abc123",
		"message": map[string]any{
			"model":   "claude-opus-4-7",
			"content": []any{map[string]any{"type": "text", "text": "ok"}},
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	asst := msg.(*AssistantMessage)
	if asst.RequestID != "req_abc123" {
		t.Errorf("RequestID = %q, want req_abc123", asst.RequestID)
	}
}

func TestParseMessage_ResultMessage_Origin(t *testing.T) {
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   false,
		"session_id": "s",
		"origin": map[string]any{
			"kind":    "task-notification",
			"subkind": "scheduled-trigger",
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.Origin == nil {
		t.Fatal("Origin = nil, want non-nil")
	}
	if r.Origin.Kind != MessageOriginKindTaskNotification {
		t.Errorf("Origin.Kind = %q, want %q", r.Origin.Kind, MessageOriginKindTaskNotification)
	}
	if r.Origin.Subkind != MessageOriginSubkindScheduledTrigger {
		t.Errorf("Origin.Subkind = %q, want %q", r.Origin.Subkind, MessageOriginSubkindScheduledTrigger)
	}
}

func TestParseMessage_ResultMessage_Origin_ScheduledTrigger_FireReason(t *testing.T) {
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   false,
		"session_id": "s",
		"origin": map[string]any{
			"kind":       "task-notification",
			"subkind":    "scheduled-trigger",
			"fireReason": "cron",
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.Origin == nil {
		t.Fatal("Origin = nil, want non-nil")
	}
	if r.Origin.Kind != MessageOriginKindTaskNotification {
		t.Errorf("Origin.Kind = %q, want %q", r.Origin.Kind, MessageOriginKindTaskNotification)
	}
	if r.Origin.Subkind != MessageOriginSubkindScheduledTrigger {
		t.Errorf("Origin.Subkind = %q, want %q", r.Origin.Subkind, MessageOriginSubkindScheduledTrigger)
	}
	if r.Origin.FireReason != "cron" {
		t.Errorf("Origin.FireReason = %q, want cron", r.Origin.FireReason)
	}
}

func TestParseMessage_ResultMessage_Origin_PeerSendMessage(t *testing.T) {
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   false,
		"session_id": "s",
		"origin": map[string]any{
			"kind":    "task-notification",
			"subkind": "peer-send-message",
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.Origin == nil {
		t.Fatal("Origin = nil, want non-nil")
	}
	if r.Origin.Kind != MessageOriginKindTaskNotification {
		t.Errorf("Origin.Kind = %q, want %q", r.Origin.Kind, MessageOriginKindTaskNotification)
	}
	if r.Origin.Subkind != MessageOriginSubkindPeerSendMessage {
		t.Errorf("Origin.Subkind = %q, want %q", r.Origin.Subkind, MessageOriginSubkindPeerSendMessage)
	}
}

func TestParseMessage_ResultMessage_Origin_Channel(t *testing.T) {
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   false,
		"session_id": "s",
		"origin": map[string]any{
			"kind":   "channel",
			"server": "slack-workspace-1",
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.Origin == nil {
		t.Fatal("Origin = nil, want non-nil")
	}
	if r.Origin.Kind != MessageOriginKindChannel {
		t.Errorf("Origin.Kind = %q, want %q", r.Origin.Kind, MessageOriginKindChannel)
	}
	if r.Origin.Server != "slack-workspace-1" {
		t.Errorf("Origin.Server = %q, want slack-workspace-1", r.Origin.Server)
	}
}

func TestParseMessage_ResultMessage_Origin_Peer_FromMode(t *testing.T) {
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   false,
		"session_id": "s",
		"origin": map[string]any{
			"kind":     "peer",
			"from":     "agent-2",
			"fromMode": "bypass",
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.Origin == nil {
		t.Fatal("Origin = nil, want non-nil")
	}
	if r.Origin.Kind != MessageOriginKindPeer {
		t.Errorf("Origin.Kind = %q, want %q", r.Origin.Kind, MessageOriginKindPeer)
	}
	if r.Origin.FromMode != "bypass" {
		t.Errorf("Origin.FromMode = %q, want bypass", r.Origin.FromMode)
	}
}

func TestParseMessage_ResultMessage_Origin_Absent(t *testing.T) {
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   false,
		"session_id": "s",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.Origin != nil {
		t.Errorf("Origin = %+v, want nil", r.Origin)
	}
}

func TestParseMessage_UserMessage_Origin_Human(t *testing.T) {
	data := map[string]any{
		"type": "user",
		"message": map[string]any{
			"content": "hi",
		},
		"origin": map[string]any{
			"kind": "human",
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	u := msg.(*UserMessage)
	if u.Origin == nil {
		t.Fatal("Origin = nil, want non-nil")
	}
	if u.Origin.Kind != MessageOriginKindHuman {
		t.Errorf("Origin.Kind = %q, want %q", u.Origin.Kind, MessageOriginKindHuman)
	}
}

func TestParseMessage_ResultMessage_RequestID(t *testing.T) {
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   false,
		"session_id": "s",
		"request_id": "req_final_xyz",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.RequestID != "req_final_xyz" {
		t.Errorf("RequestID = %q, want req_final_xyz", r.RequestID)
	}
}

func TestParseMessage_ResultMessage_APIErrorStatus(t *testing.T) {
	// is_error result carries an HTTP status (e.g. 429, 529).
	data := map[string]any{
		"type":             "result",
		"subtype":          "error",
		"is_error":         true,
		"session_id":       "s",
		"api_error_status": float64(429),
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.APIErrorStatus == nil {
		t.Fatal("APIErrorStatus is nil")
	}
	if *r.APIErrorStatus != 429 {
		t.Errorf("*APIErrorStatus = %d, want 429", *r.APIErrorStatus)
	}
}

func TestParseMessage_ResultMessage_APIErrorStatus_Absent(t *testing.T) {
	// Successful result: api_error_status not emitted by the CLI.
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   false,
		"session_id": "s",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.APIErrorStatus != nil {
		t.Errorf("APIErrorStatus = %v, want nil when absent", *r.APIErrorStatus)
	}
}

func TestParseMessage_ResultMessage_StartupFailureReason(t *testing.T) {
	data := map[string]any{
		"type":                   "result",
		"subtype":                "error",
		"is_error":               true,
		"session_id":             "s",
		"startup_failure_reason": "invalid_mcp_config",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.StartupFailureReason != "invalid_mcp_config" {
		t.Errorf("StartupFailureReason = %q, want invalid_mcp_config", r.StartupFailureReason)
	}
}

func TestParseMessage_ResultMessage_StartupFailureReason_Absent(t *testing.T) {
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   false,
		"session_id": "s",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.StartupFailureReason != "" {
		t.Errorf("StartupFailureReason = %q, want empty when absent", r.StartupFailureReason)
	}
}

func TestParseMessage_ResultMessage_CredentialExpiresAt(t *testing.T) {
	for _, subtype := range []string{"success", "error_during_execution"} {
		data := map[string]any{
			"type":                  "result",
			"subtype":               subtype,
			"is_error":              subtype != "success",
			"session_id":            "s",
			"credential_expires_at": "2026-12-01T10:00:00.000Z",
		}
		msg, err := ParseMessage(data)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", subtype, err)
		}
		r := msg.(*ResultMessage)
		if r.CredentialExpiresAt != "2026-12-01T10:00:00.000Z" {
			t.Errorf("%s: CredentialExpiresAt = %q, want 2026-12-01T10:00:00.000Z", subtype, r.CredentialExpiresAt)
		}
	}
}

func TestParseMessage_ResultMessage_CredentialExpiresAt_Absent(t *testing.T) {
	msg, err := ParseMessage(map[string]any{
		"type":       "result",
		"subtype":    "success",
		"session_id": "s",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := msg.(*ResultMessage).CredentialExpiresAt; got != "" {
		t.Errorf("CredentialExpiresAt = %q, want empty when absent", got)
	}
}

func TestResultMessage_CredentialExpiresAt_JSON(t *testing.T) {
	b, err := json.Marshal(ResultMessage{CredentialExpiresAt: "2026-12-01T10:00:00Z"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"credential_expires_at":"2026-12-01T10:00:00Z"`) {
		t.Errorf("marshal = %s, want credential_expires_at", b)
	}
	b, _ = json.Marshal(ResultMessage{})
	if strings.Contains(string(b), "credential_expires_at") {
		t.Errorf("marshal = %s, want credential_expires_at omitted when empty", b)
	}
}

func TestParseMessage_ResultMessage_QueuedTurnCount(t *testing.T) {
	data := map[string]any{
		"type":              "result",
		"subtype":           "success",
		"is_error":          false,
		"session_id":        "s",
		"queued_turn_count": float64(0),
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.QueuedTurnCount == nil {
		t.Fatal("QueuedTurnCount is nil, want a present 0 to be distinguishable from absent")
	}
	if *r.QueuedTurnCount != 0 {
		t.Errorf("*QueuedTurnCount = %d, want 0", *r.QueuedTurnCount)
	}
}

func TestParseMessage_ResultMessage_ResultIndex(t *testing.T) {
	data := map[string]any{
		"type":         "result",
		"subtype":      "success",
		"is_error":     false,
		"session_id":   "s",
		"result_index": float64(3),
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.ResultIndex == nil {
		t.Fatal("ResultIndex is nil, want a present value")
	}
	if *r.ResultIndex != 3 {
		t.Errorf("*ResultIndex = %d, want 3", *r.ResultIndex)
	}
}

func TestParseMessage_ResultMessage_ResultIndex_Absent(t *testing.T) {
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   false,
		"session_id": "s",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.ResultIndex != nil {
		t.Errorf("ResultIndex = %v, want nil", r.ResultIndex)
	}
}

func TestParseMessage_ResultMessage_QueuedTurnCount_Absent(t *testing.T) {
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   false,
		"session_id": "s",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.QueuedTurnCount != nil {
		t.Errorf("QueuedTurnCount = %v, want nil when absent", *r.QueuedTurnCount)
	}
}

func TestParseMessage_ResultMessage_DeferredToolUse(t *testing.T) {
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   false,
		"session_id": "s",
		"deferred_tool_use": map[string]any{
			"tool_use_id": "tu_123",
			"tool_name":   "Bash",
			"tool_input":  map[string]any{"command": "rm -rf /tmp/x"},
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.DeferredToolUse == nil {
		t.Fatal("DeferredToolUse is nil")
	}
	if r.DeferredToolUse.ToolUseID != "tu_123" {
		t.Errorf("DeferredToolUse.ToolUseID = %q", r.DeferredToolUse.ToolUseID)
	}
	if r.DeferredToolUse.ToolName != "Bash" {
		t.Errorf("DeferredToolUse.ToolName = %q", r.DeferredToolUse.ToolName)
	}
	if cmd, _ := r.DeferredToolUse.ToolInput["command"].(string); cmd != "rm -rf /tmp/x" {
		t.Errorf("DeferredToolUse.ToolInput[command] = %v", r.DeferredToolUse.ToolInput["command"])
	}
}

func TestParseMessage_ResultMessage_DeferredToolUse_Absent(t *testing.T) {
	// Normal (non-defer) result: DeferredToolUse stays nil.
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   false,
		"session_id": "s",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.DeferredToolUse != nil {
		t.Errorf("expected nil DeferredToolUse, got %+v", r.DeferredToolUse)
	}
}

func TestParseMessage_ResultMessage_UserMessageUUIDAndRequestSentWallMs(t *testing.T) {
	// Success result carries the triggering user message uuid and the
	// wall-clock send timestamp for cross-host request-latency correlation.
	data := map[string]any{
		"type":                 "result",
		"subtype":              "success",
		"is_error":             false,
		"session_id":           "s",
		"user_message_uuid":    "um_123",
		"request_sent_wall_ms": float64(1700000000123),
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.UserMessageUUID != "um_123" {
		t.Errorf("UserMessageUUID = %q, want %q", r.UserMessageUUID, "um_123")
	}
	if r.RequestSentWallMs == nil {
		t.Fatal("RequestSentWallMs is nil")
	}
	if *r.RequestSentWallMs != 1700000000123 {
		t.Errorf("*RequestSentWallMs = %d, want 1700000000123", *r.RequestSentWallMs)
	}
}

func TestParseMessage_ResultMessage_UserMessageUUIDAndRequestSentWallMs_Absent(t *testing.T) {
	// Non-success subtypes (and older CLIs) omit these fields; they stay
	// zero-value.
	data := map[string]any{
		"type":       "result",
		"subtype":    "error_max_turns",
		"is_error":   true,
		"session_id": "s",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.UserMessageUUID != "" {
		t.Errorf("UserMessageUUID = %q, want empty when absent", r.UserMessageUUID)
	}
	if r.RequestSentWallMs != nil {
		t.Errorf("RequestSentWallMs = %v, want nil when absent", *r.RequestSentWallMs)
	}
}

func TestParseMessage_ResultMessage_TimingFields(t *testing.T) {
	// Covers every timing/latency field added for issue #727, present.
	data := map[string]any{
		"type":                            "result",
		"subtype":                         "success",
		"is_error":                        false,
		"session_id":                      "s",
		"ttft_ms":                         float64(120),
		"ttft_stream_ms":                  float64(150),
		"time_to_request_ms":              float64(5),
		"time_to_request_from_spawn_ms":   float64(300),
		"time_origin_ms":                  float64(1700000000000),
		"first_content_frame_ms":          float64(200),
		"first_stream_post_ms":            float64(210),
		"first_stream_post_ack_ms":        float64(220),
		"first_stream_post_queue_wait_ms": float64(10),
		"first_stream_post_queued_behind": "retry_backoff",
		"first_stream_post_wall_ms":       float64(1700000000210),
		"first_text_post_ms":              float64(230),
		"first_text_post_wall_ms":         float64(1700000000230),
		"warm_spare_claimed":              true,
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)

	intChecks := []struct {
		name string
		got  *int
		want int
	}{
		{"TTFTMs", r.TTFTMs, 120},
		{"TTFTStreamMs", r.TTFTStreamMs, 150},
		{"TimeToRequestMs", r.TimeToRequestMs, 5},
		{"TimeToRequestFromSpawnMs", r.TimeToRequestFromSpawnMs, 300},
		{"FirstContentFrameMs", r.FirstContentFrameMs, 200},
		{"FirstStreamPostMs", r.FirstStreamPostMs, 210},
		{"FirstStreamPostAckMs", r.FirstStreamPostAckMs, 220},
		{"FirstStreamPostQueueWaitMs", r.FirstStreamPostQueueWaitMs, 10},
		{"FirstTextPostMs", r.FirstTextPostMs, 230},
	}
	for _, c := range intChecks {
		if c.got == nil {
			t.Errorf("%s is nil, want %d", c.name, c.want)
			continue
		}
		if *c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, *c.got, c.want)
		}
	}

	int64Checks := []struct {
		name string
		got  *int64
		want int64
	}{
		{"TimeOriginMs", r.TimeOriginMs, 1700000000000},
		{"FirstStreamPostWallMs", r.FirstStreamPostWallMs, 1700000000210},
		{"FirstTextPostWallMs", r.FirstTextPostWallMs, 1700000000230},
	}
	for _, c := range int64Checks {
		if c.got == nil {
			t.Errorf("%s is nil, want %d", c.name, c.want)
			continue
		}
		if *c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, *c.got, c.want)
		}
	}

	if r.FirstStreamPostQueuedBehind != FirstStreamPostQueuedBehindRetryBackoff {
		t.Errorf("FirstStreamPostQueuedBehind = %q, want %q", r.FirstStreamPostQueuedBehind, FirstStreamPostQueuedBehindRetryBackoff)
	}
	if r.WarmSpareClaimed == nil {
		t.Fatal("WarmSpareClaimed is nil, want a present true")
	}
	if !*r.WarmSpareClaimed {
		t.Error("*WarmSpareClaimed = false, want true")
	}
}

func TestParseMessage_ResultMessage_TimingFields_Absent(t *testing.T) {
	// Non-success subtypes (and older CLIs) omit these fields; they stay nil.
	data := map[string]any{
		"type":       "result",
		"subtype":    "error_max_turns",
		"is_error":   true,
		"session_id": "s",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)

	if r.TTFTMs != nil {
		t.Errorf("TTFTMs = %v, want nil when absent", *r.TTFTMs)
	}
	if r.TTFTStreamMs != nil {
		t.Errorf("TTFTStreamMs = %v, want nil when absent", *r.TTFTStreamMs)
	}
	if r.TimeToRequestMs != nil {
		t.Errorf("TimeToRequestMs = %v, want nil when absent", *r.TimeToRequestMs)
	}
	if r.TimeToRequestFromSpawnMs != nil {
		t.Errorf("TimeToRequestFromSpawnMs = %v, want nil when absent", *r.TimeToRequestFromSpawnMs)
	}
	if r.TimeOriginMs != nil {
		t.Errorf("TimeOriginMs = %v, want nil when absent", *r.TimeOriginMs)
	}
	if r.FirstContentFrameMs != nil {
		t.Errorf("FirstContentFrameMs = %v, want nil when absent", *r.FirstContentFrameMs)
	}
	if r.FirstStreamPostMs != nil {
		t.Errorf("FirstStreamPostMs = %v, want nil when absent", *r.FirstStreamPostMs)
	}
	if r.FirstStreamPostAckMs != nil {
		t.Errorf("FirstStreamPostAckMs = %v, want nil when absent", *r.FirstStreamPostAckMs)
	}
	if r.FirstStreamPostQueueWaitMs != nil {
		t.Errorf("FirstStreamPostQueueWaitMs = %v, want nil when absent", *r.FirstStreamPostQueueWaitMs)
	}
	if r.FirstStreamPostQueuedBehind != "" {
		t.Errorf("FirstStreamPostQueuedBehind = %q, want empty when absent", r.FirstStreamPostQueuedBehind)
	}
	if r.FirstStreamPostWallMs != nil {
		t.Errorf("FirstStreamPostWallMs = %v, want nil when absent", *r.FirstStreamPostWallMs)
	}
	if r.FirstTextPostMs != nil {
		t.Errorf("FirstTextPostMs = %v, want nil when absent", *r.FirstTextPostMs)
	}
	if r.FirstTextPostWallMs != nil {
		t.Errorf("FirstTextPostWallMs = %v, want nil when absent", *r.FirstTextPostWallMs)
	}
	if r.WarmSpareClaimed != nil {
		t.Errorf("WarmSpareClaimed = %v, want nil when absent", *r.WarmSpareClaimed)
	}
}

func TestParseMessage_ResultMessage_UserMessageUUIDs(t *testing.T) {
	data := map[string]any{
		"type":               "result",
		"subtype":            "success",
		"is_error":           false,
		"session_id":         "s",
		"user_message_uuid":  "um_last",
		"user_message_uuids": []any{"um_first", "um_last"},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	want := []string{"um_first", "um_last"}
	if !reflect.DeepEqual(r.UserMessageUUIDs, want) {
		t.Errorf("UserMessageUUIDs = %v, want %v", r.UserMessageUUIDs, want)
	}
}

func TestParseMessage_ResultMessage_ResumeReason(t *testing.T) {
	data := map[string]any{
		"type":          "result",
		"subtype":       "success",
		"is_error":      false,
		"session_id":    "s",
		"resume_reason": "container_recreated",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.ResumeReason != "container_recreated" {
		t.Errorf("ResumeReason = %q, want container_recreated", r.ResumeReason)
	}
}

func TestParseMessage_TaskStarted_SubagentTypeAndDescription(t *testing.T) {
	data := map[string]any{
		"type":             "system",
		"subtype":          "task_started",
		"task_id":          "t1",
		"description":      "Running task",
		"uuid":             "u1",
		"session_id":       "s1",
		"subagent_type":    "general-purpose",
		"task_description": "Find all callers of foo()",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	task := msg.(*TaskStartedMessage)
	if task.SubagentType != "general-purpose" {
		t.Errorf("SubagentType = %q, want general-purpose", task.SubagentType)
	}
	if task.TaskDescription != "Find all callers of foo()" {
		t.Errorf("TaskDescription = %q", task.TaskDescription)
	}
}

func TestParseMessage_TaskStarted_IsBackgroundedAndSpawnDepth(t *testing.T) {
	data := map[string]any{
		"type":            "system",
		"subtype":         "task_started",
		"task_id":         "t1",
		"description":     "Running task",
		"uuid":            "u1",
		"session_id":      "s1",
		"is_backgrounded": true,
		"spawn_depth":     float64(2),
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	task := msg.(*TaskStartedMessage)
	if task.IsBackgrounded == nil || !*task.IsBackgrounded {
		t.Errorf("IsBackgrounded = %v, want true", task.IsBackgrounded)
	}
	if task.SpawnDepth == nil || *task.SpawnDepth != 2 {
		t.Errorf("SpawnDepth = %v, want 2", task.SpawnDepth)
	}
}

func TestParseMessage_TaskStarted_IsBackgroundedAndSpawnDepthAbsent(t *testing.T) {
	data := map[string]any{
		"type":        "system",
		"subtype":     "task_started",
		"task_id":     "t1",
		"description": "Running task",
		"uuid":        "u1",
		"session_id":  "s1",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	task := msg.(*TaskStartedMessage)
	if task.IsBackgrounded != nil {
		t.Errorf("IsBackgrounded = %v, want nil when absent", *task.IsBackgrounded)
	}
	if task.SpawnDepth != nil {
		t.Errorf("SpawnDepth = %v, want nil when absent", *task.SpawnDepth)
	}
}

func TestParseMessage_TaskStarted_Ambient(t *testing.T) {
	data := map[string]any{
		"type":        "system",
		"subtype":     "task_started",
		"task_id":     "t1",
		"description": "Running task",
		"uuid":        "u1",
		"session_id":  "s1",
		"ambient":     true,
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	task := msg.(*TaskStartedMessage)
	if task.Ambient == nil || !*task.Ambient {
		t.Errorf("Ambient = %v, want true", task.Ambient)
	}
}

func TestParseMessage_TaskStarted_AmbientAbsent(t *testing.T) {
	data := map[string]any{
		"type":        "system",
		"subtype":     "task_started",
		"task_id":     "t1",
		"description": "Running task",
		"uuid":        "u1",
		"session_id":  "s1",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	task := msg.(*TaskStartedMessage)
	if task.Ambient != nil {
		t.Errorf("Ambient = %v, want nil when absent", *task.Ambient)
	}
}

func TestParseMessage_TaskProgress_SubagentTypeAndDescription(t *testing.T) {
	data := map[string]any{
		"type":             "system",
		"subtype":          "task_progress",
		"task_id":          "t1",
		"uuid":             "u1",
		"session_id":       "s1",
		"subagent_type":    "explore",
		"task_description": "Explore the codebase",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	p := msg.(*TaskProgressMessage)
	if p.SubagentType != "explore" {
		t.Errorf("SubagentType = %q, want explore", p.SubagentType)
	}
	if p.TaskDescription != "Explore the codebase" {
		t.Errorf("TaskDescription = %q", p.TaskDescription)
	}
}

func TestParseMessage_ApiRetry(t *testing.T) {
	status := 429
	data := map[string]any{
		"type":           "system",
		"subtype":        "api_retry",
		"attempt_number": float64(2),
		"max_attempts":   float64(5),
		"delay_ms":       float64(1000),
		"error_status":   float64(429),
		"error_message":  "Too Many Requests",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m, ok := msg.(*ApiRetryMessage)
	if !ok {
		t.Fatalf("expected *ApiRetryMessage, got %T", msg)
	}
	if m.AttemptNumber != 2 {
		t.Errorf("AttemptNumber: got %d, want 2", m.AttemptNumber)
	}
	if m.MaxAttempts != 5 {
		t.Errorf("MaxAttempts: got %d, want 5", m.MaxAttempts)
	}
	if m.DelayMs != 1000 {
		t.Errorf("DelayMs: got %d, want 1000", m.DelayMs)
	}
	if m.ErrorStatus == nil || *m.ErrorStatus != status {
		t.Errorf("ErrorStatus: got %v, want %d", m.ErrorStatus, status)
	}
	if m.ErrorMessage != "Too Many Requests" {
		t.Errorf("ErrorMessage: got %q, want 'Too Many Requests'", m.ErrorMessage)
	}
	if m.Subtype != "api_retry" {
		t.Errorf("Subtype: got %q, want 'api_retry'", m.Subtype)
	}
}

func TestParseMessage_ApiRetry_NoErrorStatus(t *testing.T) {
	data := map[string]any{
		"type":           "system",
		"subtype":        "api_retry",
		"attempt_number": float64(1),
		"max_attempts":   float64(3),
		"delay_ms":       float64(500),
		"error_message":  "connection reset by peer",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m, ok := msg.(*ApiRetryMessage)
	if !ok {
		t.Fatalf("expected *ApiRetryMessage, got %T", msg)
	}
	if m.ErrorStatus != nil {
		t.Errorf("ErrorStatus: got %v, want nil", m.ErrorStatus)
	}
	if m.AttemptNumber != 1 {
		t.Errorf("AttemptNumber: got %d, want 1", m.AttemptNumber)
	}
	if m.MaxAttempts != 3 {
		t.Errorf("MaxAttempts: got %d, want 3", m.MaxAttempts)
	}
	if m.DelayMs != 500 {
		t.Errorf("DelayMs: got %d, want 500", m.DelayMs)
	}
	if m.ErrorMessage != "connection reset by peer" {
		t.Errorf("ErrorMessage: got %q, want 'connection reset by peer'", m.ErrorMessage)
	}
	if m.Subtype != "api_retry" {
		t.Errorf("Subtype: got %q, want 'api_retry'", m.Subtype)
	}
}

func TestParseMessage_TaskNotification_SubagentTypeAndDescription(t *testing.T) {
	data := map[string]any{
		"type":             "system",
		"subtype":          "task_notification",
		"task_id":          "t1",
		"status":           "completed",
		"uuid":             "u1",
		"session_id":       "s1",
		"subagent_type":    "plan",
		"task_description": "Plan the migration",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	n := msg.(*TaskNotificationMessage)
	if n.SubagentType != "plan" {
		t.Errorf("SubagentType = %q, want plan", n.SubagentType)
	}
	if n.TaskDescription != "Plan the migration" {
		t.Errorf("TaskDescription = %q", n.TaskDescription)
	}
}

func TestParseMessage_TaskNotification_Ambient(t *testing.T) {
	data := map[string]any{
		"type":       "system",
		"subtype":    "task_notification",
		"task_id":    "t1",
		"status":     "completed",
		"uuid":       "u1",
		"session_id": "s1",
		"ambient":    true,
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	n := msg.(*TaskNotificationMessage)
	if n.Ambient == nil || !*n.Ambient {
		t.Errorf("Ambient = %v, want true", n.Ambient)
	}
}

func TestParseMessage_TaskNotification_Reason(t *testing.T) {
	data := map[string]any{
		"type":       "system",
		"subtype":    "task_notification",
		"task_id":    "t1",
		"status":     "stopped",
		"reason":     "worker_restart",
		"uuid":       "u1",
		"session_id": "s1",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	n := msg.(*TaskNotificationMessage)
	if n.Reason != TaskNotificationReasonWorkerRestart {
		t.Errorf("Reason = %q, want %q", n.Reason, TaskNotificationReasonWorkerRestart)
	}
}

func TestParseMessage_TaskNotification_UnfinishedAtResume(t *testing.T) {
	data := map[string]any{
		"type":       "system",
		"subtype":    "task_notification",
		"task_id":    "t2",
		"status":     "failed",
		"reason":     "unfinished_at_resume",
		"task_type":  "local_workflow",
		"uuid":       "u2",
		"session_id": "s1",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	n := msg.(*TaskNotificationMessage)
	if n.Reason != TaskNotificationReasonUnfinishedAtResume {
		t.Errorf("Reason = %q, want %q", n.Reason, TaskNotificationReasonUnfinishedAtResume)
	}
	if n.TaskType != "local_workflow" {
		t.Errorf("TaskType = %q, want local_workflow", n.TaskType)
	}
	if n.Status != TaskNotificationStatusFailed {
		t.Errorf("Status = %q, want failed", n.Status)
	}

	delete(data, "task_type")
	msg, err = ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := msg.(*TaskNotificationMessage).TaskType; got != "" {
		t.Errorf("TaskType = %q without task_type, want empty", got)
	}
}

func TestParseMessage_TaskNotification_ReasonAbsent(t *testing.T) {
	data := map[string]any{
		"type":       "system",
		"subtype":    "task_notification",
		"task_id":    "t1",
		"status":     "completed",
		"uuid":       "u1",
		"session_id": "s1",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	n := msg.(*TaskNotificationMessage)
	if n.Reason != "" {
		t.Errorf("Reason = %q, want empty", n.Reason)
	}
}

func TestParseMessage_TaskNotification_ResourceLinks(t *testing.T) {
	size := 1234
	data := map[string]any{
		"type":        "system",
		"subtype":     "task_notification",
		"task_id":     "t1",
		"status":      "completed",
		"uuid":        "u1",
		"session_id":  "s1",
		"tool_use_id": "tu1",
		"resource_links": []any{
			map[string]any{
				"uri":         "file:///tmp/report.pdf",
				"name":        "report.pdf",
				"title":       "Report",
				"description": "Generated report",
				"mimeType":    "application/pdf",
				"size":        float64(size),
				"annotations": map[string]any{"audience": []any{"user"}},
			},
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	n := msg.(*TaskNotificationMessage)
	if len(n.ResourceLinks) != 1 {
		t.Fatalf("ResourceLinks: got %d links, want 1", len(n.ResourceLinks))
	}
	link := n.ResourceLinks[0]
	if link.URI != "file:///tmp/report.pdf" {
		t.Errorf("URI = %q", link.URI)
	}
	if link.Name != "report.pdf" {
		t.Errorf("Name = %q", link.Name)
	}
	if link.Title != "Report" {
		t.Errorf("Title = %q", link.Title)
	}
	if link.Description != "Generated report" {
		t.Errorf("Description = %q", link.Description)
	}
	if link.MimeType != "application/pdf" {
		t.Errorf("MimeType = %q", link.MimeType)
	}
	if link.Size == nil || *link.Size != size {
		t.Errorf("Size = %v, want %d", link.Size, size)
	}
	if link.Annotations == nil {
		t.Errorf("Annotations = nil, want populated map")
	}
}

func TestParseMessage_TaskNotification_ResourceLinksAbsent(t *testing.T) {
	data := map[string]any{
		"type":       "system",
		"subtype":    "task_notification",
		"task_id":    "t1",
		"status":     "completed",
		"uuid":       "u1",
		"session_id": "s1",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	n := msg.(*TaskNotificationMessage)
	if n.ResourceLinks != nil {
		t.Errorf("ResourceLinks = %v, want nil", n.ResourceLinks)
	}
}

func TestParseWorkerShuttingDownMessage_WithReason(t *testing.T) {
	data := map[string]any{
		"type":    "system",
		"subtype": "worker_shutting_down",
		"reason":  "graceful_shutdown",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m, ok := msg.(*WorkerShuttingDownMessage)
	if !ok {
		t.Fatalf("expected *WorkerShuttingDownMessage, got %T", msg)
	}
	if m.Reason != "graceful_shutdown" {
		t.Errorf("Reason = %q, want %q", m.Reason, "graceful_shutdown")
	}
}

func TestParseWorkerShuttingDownMessage_Minimal(t *testing.T) {
	data := map[string]any{
		"type":    "system",
		"subtype": "worker_shutting_down",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m, ok := msg.(*WorkerShuttingDownMessage)
	if !ok {
		t.Fatalf("expected *WorkerShuttingDownMessage, got %T", msg)
	}
	if m.Reason != "" {
		t.Errorf("Reason should be empty, got %q", m.Reason)
	}
}

func TestParsePermissionDeniedAdvisoryMessage_SafetyCheck(t *testing.T) {
	data := map[string]any{
		"type":          "system",
		"subtype":       "permission_denied_advisory",
		"tool_name":     "Bash",
		"denial_reason": "safetyCheck",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m, ok := msg.(*PermissionDeniedAdvisoryMessage)
	if !ok {
		t.Fatalf("expected *PermissionDeniedAdvisoryMessage, got %T", msg)
	}
	if m.ToolName != "Bash" {
		t.Errorf("ToolName = %q, want %q", m.ToolName, "Bash")
	}
	if m.DenialReason != PermissionDeniedAdvisoryReasonSafetyCheck {
		t.Errorf("DenialReason = %q, want %q", m.DenialReason, PermissionDeniedAdvisoryReasonSafetyCheck)
	}
}

func TestParsePermissionDeniedAdvisoryMessage_AsyncAgent(t *testing.T) {
	data := map[string]any{
		"type":          "system",
		"subtype":       "permission_denied_advisory",
		"tool_name":     "Write",
		"denial_reason": "asyncAgent",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m, ok := msg.(*PermissionDeniedAdvisoryMessage)
	if !ok {
		t.Fatalf("expected *PermissionDeniedAdvisoryMessage, got %T", msg)
	}
	if m.DenialReason != PermissionDeniedAdvisoryReasonAsyncAgent {
		t.Errorf("DenialReason = %q, want %q", m.DenialReason, PermissionDeniedAdvisoryReasonAsyncAgent)
	}
}

func TestParsePermissionDeniedAdvisoryMessage_Minimal(t *testing.T) {
	data := map[string]any{
		"type":    "system",
		"subtype": "permission_denied_advisory",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m, ok := msg.(*PermissionDeniedAdvisoryMessage)
	if !ok {
		t.Fatalf("expected *PermissionDeniedAdvisoryMessage, got %T", msg)
	}
	if m.DenialReason != "" {
		t.Errorf("DenialReason should be empty, got %q", m.DenialReason)
	}
}

func TestParsePermissionDeniedMessage(t *testing.T) {
	data := map[string]any{
		"type":        "system",
		"subtype":     "permission_denied",
		"tool_name":   "Bash",
		"tool_input":  map[string]any{"command": "rm -rf /"},
		"tool_use_id": "toolu_123",
		"reason":      "auto-denied in bare headless mode",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m, ok := msg.(*PermissionDeniedMessage)
	if !ok {
		t.Fatalf("expected *PermissionDeniedMessage, got %T", msg)
	}
	if m.ToolName != "Bash" {
		t.Errorf("ToolName = %q, want %q", m.ToolName, "Bash")
	}
	if m.ToolUseID != "toolu_123" {
		t.Errorf("ToolUseID = %q, want %q", m.ToolUseID, "toolu_123")
	}
	if m.Reason != "auto-denied in bare headless mode" {
		t.Errorf("Reason = %q, want %q", m.Reason, "auto-denied in bare headless mode")
	}
	toolInput, ok := m.ToolInput.(map[string]any)
	if !ok {
		t.Fatalf("expected ToolInput to be map[string]any, got %T", m.ToolInput)
	}
	if toolInput["command"] != "rm -rf /" {
		t.Errorf("ToolInput[command] = %v, want %q", toolInput["command"], "rm -rf /")
	}
}

func TestParsePermissionDeniedMessage_Minimal(t *testing.T) {
	data := map[string]any{
		"type":    "system",
		"subtype": "permission_denied",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m, ok := msg.(*PermissionDeniedMessage)
	if !ok {
		t.Fatalf("expected *PermissionDeniedMessage, got %T", msg)
	}
	if m.ToolName != "" {
		t.Errorf("ToolName should be empty, got %q", m.ToolName)
	}
	if m.ToolInput != nil {
		t.Errorf("ToolInput should be nil, got %v", m.ToolInput)
	}
	if m.ToolUseID != "" {
		t.Errorf("ToolUseID should be empty, got %q", m.ToolUseID)
	}
	if m.Reason != "" {
		t.Errorf("Reason should be empty, got %q", m.Reason)
	}
}

func TestParseMessage_MemoryRecall(t *testing.T) {
	data := map[string]any{
		"type":    "system",
		"subtype": "memory_recall",
		"paths":   []any{"/home/user/.claude/memory.md", "/project/.claude/memory.md"},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m, ok := msg.(*MemoryRecallMessage)
	if !ok {
		t.Fatalf("expected *MemoryRecallMessage, got %T", msg)
	}
	if len(m.Paths) != 2 {
		t.Errorf("Paths length: got %d, want 2", len(m.Paths))
	}
	if m.Paths[0] != "/home/user/.claude/memory.md" {
		t.Errorf("Paths[0]: got %q", m.Paths[0])
	}
	if m.Subtype != "memory_recall" {
		t.Errorf("Subtype: got %q, want 'memory_recall'", m.Subtype)
	}
}

// ---------------------------------------------------------------------------
// Tests for wrong-type field detection (#300)
// ---------------------------------------------------------------------------

func TestParseMessage_RateLimitEvent_RateLimitInfoNull(t *testing.T) {
	// rate_limit_info present but nil — should not error (treat as missing).
	data := map[string]any{
		"type":            "rate_limit_event",
		"uuid":            "rl-uuid",
		"session_id":      "sess-1",
		"rate_limit_info": nil,
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error for nil rate_limit_info: %v", err)
	}
	event, ok := msg.(*RateLimitEvent)
	if !ok {
		t.Fatalf("expected *RateLimitEvent, got %T", msg)
	}
	if event.RateLimitInfo.Status != "" {
		t.Errorf("expected empty RateLimitInfo for nil value, got status=%q", event.RateLimitInfo.Status)
	}
}

func TestParseMessage_RateLimitEvent_RateLimitInfoWrongType(t *testing.T) {
	// rate_limit_info present as a string — should return MessageParseError.
	data := map[string]any{
		"type":            "rate_limit_event",
		"uuid":            "rl-uuid",
		"session_id":      "sess-1",
		"rate_limit_info": "invalid_string",
	}
	_, err := ParseMessage(data)
	if err == nil {
		t.Fatal("expected error for wrong-type rate_limit_info, got nil")
	}
	mpe, ok := err.(*MessageParseError)
	if !ok {
		t.Fatalf("expected *MessageParseError, got %T", err)
	}
	if mpe.Message != "rate_limit_info has wrong type" {
		t.Errorf("unexpected error message: %q", mpe.Message)
	}
}

func TestParseMessage_UserMessage_MessageNull(t *testing.T) {
	// message field present but nil — should return MessageParseError with "Missing" message.
	data := map[string]any{
		"type":    "user",
		"message": nil,
	}
	_, err := ParseMessage(data)
	if err == nil {
		t.Fatal("expected error for nil message field, got nil")
	}
	mpe, ok := err.(*MessageParseError)
	if !ok {
		t.Fatalf("expected *MessageParseError, got %T", err)
	}
	if mpe.Message != "Missing 'message' field in user message" {
		t.Errorf("unexpected error message: %q", mpe.Message)
	}
}

func TestParseMessage_UserMessage_MessageWrongType(t *testing.T) {
	// message field present as an int — should return MessageParseError with "Wrong type" message.
	data := map[string]any{
		"type":    "user",
		"message": 42,
	}
	_, err := ParseMessage(data)
	if err == nil {
		t.Fatal("expected error for wrong-type message field, got nil")
	}
	mpe, ok := err.(*MessageParseError)
	if !ok {
		t.Fatalf("expected *MessageParseError, got %T", err)
	}
	if mpe.Message != "Wrong type for 'message' field in user message" {
		t.Errorf("unexpected error message: %q", mpe.Message)
	}
}

func TestParseMessage_AssistantMessage_MessageNull(t *testing.T) {
	// message field present but nil — should return MessageParseError with "Missing" message.
	data := map[string]any{
		"type":    "assistant",
		"message": nil,
	}
	_, err := ParseMessage(data)
	if err == nil {
		t.Fatal("expected error for nil message field, got nil")
	}
	mpe, ok := err.(*MessageParseError)
	if !ok {
		t.Fatalf("expected *MessageParseError, got %T", err)
	}
	if mpe.Message != "Missing 'message' field in assistant message" {
		t.Errorf("unexpected error message: %q", mpe.Message)
	}
}

func TestParseMessage_AssistantMessage_MessageWrongType(t *testing.T) {
	// message field present as an int — should return MessageParseError with "Wrong type" message.
	data := map[string]any{
		"type":    "assistant",
		"message": 42,
	}
	_, err := ParseMessage(data)
	if err == nil {
		t.Fatal("expected error for wrong-type message field, got nil")
	}
	mpe, ok := err.(*MessageParseError)
	if !ok {
		t.Fatalf("expected *MessageParseError, got %T", err)
	}
	if mpe.Message != "Wrong type for 'message' field in assistant message" {
		t.Errorf("unexpected error message: %q", mpe.Message)
	}
}

func TestParseAssistantMessage_StopDetails(t *testing.T) {
	raw := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"content":      []any{},
			"stop_reason":  "refusal",
			"stop_details": map[string]any{"type": "refusal", "reason": "policy"},
		},
	}
	msg, err := ParseMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	am, ok := msg.(*AssistantMessage)
	if !ok {
		t.Fatalf("expected AssistantMessage, got %T", msg)
	}
	if am.StopReason != "refusal" {
		t.Errorf("expected StopReason 'refusal', got %q", am.StopReason)
	}
	if am.StopDetails == nil {
		t.Fatal("expected StopDetails to be non-nil")
	}
	if am.StopDetails["type"] != "refusal" {
		t.Errorf("expected StopDetails type 'refusal', got %v", am.StopDetails["type"])
	}
}

func TestParseAssistantMessage_Aborted(t *testing.T) {
	raw := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"content": []any{},
			"aborted": true,
		},
	}
	msg, err := ParseMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	am, ok := msg.(*AssistantMessage)
	if !ok {
		t.Fatalf("expected AssistantMessage, got %T", msg)
	}
	if !am.Aborted {
		t.Error("expected Aborted to be true")
	}
	if am.StopReason != "" {
		t.Errorf("expected empty StopReason for aborted message, got %q", am.StopReason)
	}
}

func TestParseAssistantMessage_NotAborted(t *testing.T) {
	raw := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"content":     []any{},
			"stop_reason": "end_turn",
		},
	}
	msg, err := ParseMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	am, ok := msg.(*AssistantMessage)
	if !ok {
		t.Fatalf("expected AssistantMessage, got %T", msg)
	}
	if am.Aborted {
		t.Error("expected Aborted to be false for a normally completed message")
	}
}

func TestParseAssistantMessage_ContextUsage(t *testing.T) {
	raw := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"content": []any{},
		},
		"context_usage": map[string]any{
			"model":          "claude-opus-4-8",
			"total_tokens":   float64(210000),
			"raw_max_tokens": float64(200000),
			"percentage":     float64(105),
			"over_limit": map[string]any{
				"tokens_over": float64(10000),
				"kind":        "hard_limit",
			},
			"categories": []any{
				map[string]any{"id": "messages", "name": "Messages", "tokens": float64(150000), "kind": "used"},
				map[string]any{"name": "Free space", "tokens": float64(-10000), "kind": "free"},
			},
			"mcp_tools": []any{
				map[string]any{"name": "mcp__linear__create_issue", "server_name": "linear", "tokens": float64(500)},
			},
			"memory_files": []any{
				map[string]any{"path": "/CLAUDE.md", "type": "Project", "tokens": float64(300)},
			},
			"agents": []any{
				map[string]any{"agent_type": "code-reviewer", "source": "projectSettings", "tokens": float64(200)},
			},
			"skills": []any{
				map[string]any{"name": "pdf", "source": "plugin", "plugin_name": "anthropic-skills", "tokens": float64(100)},
			},
		},
	}
	msg, err := ParseMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	am, ok := msg.(*AssistantMessage)
	if !ok {
		t.Fatalf("expected AssistantMessage, got %T", msg)
	}
	cu := am.ContextUsage
	if cu == nil {
		t.Fatal("expected ContextUsage to be non-nil")
	}
	if cu.Model != "claude-opus-4-8" || cu.TotalTokens != 210000 || cu.RawMaxTokens != 200000 || cu.Percentage != 105 {
		t.Errorf("unexpected scalar fields: %+v", cu)
	}
	if cu.OverLimit == nil || cu.OverLimit.TokensOver != 10000 || cu.OverLimit.Kind != "hard_limit" {
		t.Errorf("unexpected OverLimit: %+v", cu.OverLimit)
	}
	if len(cu.Categories) != 2 || cu.Categories[0].Name != "Messages" || cu.Categories[0].Kind != "used" {
		t.Fatalf("unexpected Categories: %+v", cu.Categories)
	}
	if cu.Categories[0].ID != ContextUsageCategoryIDMessages || cu.Categories[1].ID != "" {
		t.Errorf("Categories IDs = %q, %q; want %q and empty when absent", cu.Categories[0].ID, cu.Categories[1].ID, ContextUsageCategoryIDMessages)
	}
	if len(cu.MCPTools) != 1 || cu.MCPTools[0].Name != "mcp__linear__create_issue" || cu.MCPTools[0].ServerName != "linear" {
		t.Errorf("unexpected MCPTools: %+v", cu.MCPTools)
	}
	if len(cu.MemoryFiles) != 1 || cu.MemoryFiles[0].Path != "/CLAUDE.md" || cu.MemoryFiles[0].Type != "Project" {
		t.Errorf("unexpected MemoryFiles: %+v", cu.MemoryFiles)
	}
	if len(cu.Agents) != 1 || cu.Agents[0].AgentType != "code-reviewer" || cu.Agents[0].Source != "projectSettings" {
		t.Errorf("unexpected Agents: %+v", cu.Agents)
	}
	if len(cu.Skills) != 1 || cu.Skills[0].Name != "pdf" || cu.Skills[0].PluginName != "anthropic-skills" {
		t.Errorf("unexpected Skills: %+v", cu.Skills)
	}
}

func TestParseAssistantMessage_ContextUsage_Absent(t *testing.T) {
	raw := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"content": []any{},
		},
	}
	msg, err := ParseMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	am, ok := msg.(*AssistantMessage)
	if !ok {
		t.Fatalf("expected AssistantMessage, got %T", msg)
	}
	if am.ContextUsage != nil {
		t.Errorf("expected nil ContextUsage when absent, got %+v", am.ContextUsage)
	}
}

func TestParseAssistantMessage_UsageReport(t *testing.T) {
	raw := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"content": []any{},
		},
		"usage_report": map[string]any{
			"session": map[string]any{
				"total_cost_usd":        1.5,
				"total_api_duration_ms": float64(2000),
				"total_duration_ms":     float64(3000),
				"total_lines_added":     float64(10),
				"total_lines_removed":   float64(4),
				"model_usage": map[string]any{
					"claude-opus-4-8": map[string]any{
						"inputTokens":              float64(100),
						"outputTokens":             float64(50),
						"cacheReadInputTokens":     float64(0),
						"cacheCreationInputTokens": float64(0),
						"webSearchRequests":        float64(0),
						"costUSD":                  1.5,
						"contextWindow":            float64(200000),
						"maxOutputTokens":          float64(8192),
					},
				},
			},
			"rate_limits": map[string]any{
				"limits": []any{
					map[string]any{
						"kind":      "session",
						"group":     "session",
						"percent":   float64(42),
						"resets_at": "2026-09-17T00:00:00Z",
						"severity":  "warning",
						"is_active": true,
						"scope": map[string]any{
							"model": map[string]any{"display_name": "Opus"},
						},
					},
				},
				"extra_usage": map[string]any{
					"is_enabled":    true,
					"monthly_limit": float64(1000),
					"used_credits":  float64(250),
					"utilization":   0.25,
					"currency":      "USD",
				},
			},
		},
	}
	msg, err := ParseMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	am, ok := msg.(*AssistantMessage)
	if !ok {
		t.Fatalf("expected AssistantMessage, got %T", msg)
	}
	ur := am.UsageReport
	if ur == nil {
		t.Fatal("expected UsageReport to be non-nil")
	}
	if ur.Session.TotalCostUSD != 1.5 || ur.Session.TotalAPIDurationMs != 2000 || ur.Session.TotalDurationMs != 3000 {
		t.Errorf("unexpected Session fields: %+v", ur.Session)
	}
	if ur.Session.TotalLinesAdded != 10 || ur.Session.TotalLinesRemoved != 4 {
		t.Errorf("unexpected Session line fields: %+v", ur.Session)
	}
	mu, ok := ur.Session.ModelUsage["claude-opus-4-8"]
	if !ok || mu.InputTokens != 100 || mu.OutputTokens != 50 {
		t.Errorf("unexpected ModelUsage: %+v", ur.Session.ModelUsage)
	}
	if ur.RateLimits == nil {
		t.Fatal("expected RateLimits to be non-nil")
	}
	if len(ur.RateLimits.Limits) != 1 {
		t.Fatalf("expected 1 limit, got %d", len(ur.RateLimits.Limits))
	}
	l := ur.RateLimits.Limits[0]
	if l.Kind != "session" || l.Group != "session" || l.Percent != 42 || l.ResetsAt != "2026-09-17T00:00:00Z" || l.Severity != "warning" {
		t.Errorf("unexpected Limit fields: %+v", l)
	}
	if l.IsActive == nil || !*l.IsActive {
		t.Errorf("expected IsActive true, got %v", l.IsActive)
	}
	if l.Scope == nil || l.Scope.Model == nil || l.Scope.Model.DisplayName != "Opus" {
		t.Errorf("unexpected Scope: %+v", l.Scope)
	}
	eu := ur.RateLimits.ExtraUsage
	if eu == nil || !eu.IsEnabled || eu.Currency != "USD" {
		t.Errorf("unexpected ExtraUsage: %+v", eu)
	}
	if eu.MonthlyLimit == nil || *eu.MonthlyLimit != 1000 {
		t.Errorf("unexpected MonthlyLimit: %v", eu.MonthlyLimit)
	}
	if eu.UsedCredits == nil || *eu.UsedCredits != 250 {
		t.Errorf("unexpected UsedCredits: %v", eu.UsedCredits)
	}
	if eu.Utilization == nil || *eu.Utilization != 0.25 {
		t.Errorf("unexpected Utilization: %v", eu.Utilization)
	}
}

func TestParseAssistantMessage_UsageReport_Absent(t *testing.T) {
	raw := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"content": []any{},
		},
	}
	msg, err := ParseMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	am, ok := msg.(*AssistantMessage)
	if !ok {
		t.Fatalf("expected AssistantMessage, got %T", msg)
	}
	if am.UsageReport != nil {
		t.Errorf("expected nil UsageReport when absent, got %+v", am.UsageReport)
	}
}

// ---------------------------------------------------------------------------
// Tests for HookEventMessage (hook_started / hook_response) — issue #328
// Port of Python SDK PR anthropics/claude-agent-sdk-python#917.
// ---------------------------------------------------------------------------

func TestParseMessage_HookStarted(t *testing.T) {
	data := map[string]any{
		"type":       "system",
		"subtype":    "hook_started",
		"hook_event": "PreToolUse",
		"hook_id":    "hook_abc",
		"hook_name":  "my_hook",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	he, ok := msg.(*HookEventMessage)
	if !ok {
		t.Fatalf("expected *HookEventMessage, got %T", msg)
	}
	if he.HookEvent != "PreToolUse" {
		t.Errorf("HookEvent = %q, want PreToolUse", he.HookEvent)
	}
	if he.HookID != "hook_abc" {
		t.Errorf("HookID = %q, want hook_abc", he.HookID)
	}
	if he.HookName != "my_hook" {
		t.Errorf("HookName = %q, want my_hook", he.HookName)
	}
	if he.Subtype != "hook_started" {
		t.Errorf("Subtype = %q, want hook_started", he.Subtype)
	}
	if he.Output != nil {
		t.Errorf("Output = %v, want nil for hook_started", he.Output)
	}
	if he.ExitCode != nil {
		t.Errorf("ExitCode = %v, want nil for hook_started", he.ExitCode)
	}
	if he.Outcome != "" {
		t.Errorf("Outcome = %q, want empty for hook_started", he.Outcome)
	}
}

func TestParseMessage_HookResponse(t *testing.T) {
	data := map[string]any{
		"type":       "system",
		"subtype":    "hook_response",
		"hook_event": "PreToolUse",
		"hook_id":    "hook_abc",
		"hook_name":  "my_hook",
		"output":     map[string]any{"decision": "approve"},
		"exit_code":  float64(0),
		"outcome":    "approved",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	he, ok := msg.(*HookEventMessage)
	if !ok {
		t.Fatalf("expected *HookEventMessage, got %T", msg)
	}
	if he.HookEvent != "PreToolUse" {
		t.Errorf("HookEvent = %q, want PreToolUse", he.HookEvent)
	}
	if he.HookID != "hook_abc" {
		t.Errorf("HookID = %q, want hook_abc", he.HookID)
	}
	if he.HookName != "my_hook" {
		t.Errorf("HookName = %q, want my_hook", he.HookName)
	}
	if he.Subtype != "hook_response" {
		t.Errorf("Subtype = %q, want hook_response", he.Subtype)
	}
	if he.Output == nil {
		t.Fatal("Output is nil, want map with decision")
	}
	if he.Output["decision"] != "approve" {
		t.Errorf("Output[decision] = %v, want approve", he.Output["decision"])
	}
	if he.ExitCode == nil {
		t.Fatal("ExitCode is nil, want 0")
	}
	if *he.ExitCode != 0 {
		t.Errorf("*ExitCode = %d, want 0", *he.ExitCode)
	}
	if he.Outcome != "approved" {
		t.Errorf("Outcome = %q, want approved", he.Outcome)
	}
}

func TestParseMessage_HookEventMessage_ImplementsSystemMessage(t *testing.T) {
	// HookEventMessage embeds SystemMessage; it should be accessible as *SystemMessage
	// via a type switch on the embedded field.
	data := map[string]any{
		"type":       "system",
		"subtype":    "hook_started",
		"hook_event": "Stop",
		"hook_id":    "hook_xyz",
		"hook_name":  "stop_hook",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	he, ok := msg.(*HookEventMessage)
	if !ok {
		t.Fatalf("expected *HookEventMessage, got %T", msg)
	}
	// The embedded SystemMessage should have the correct subtype.
	if he.Subtype != "hook_started" {
		t.Errorf("embedded Subtype = %q, want hook_started", he.Subtype)
	}
	// Verify it satisfies the Message interface.
	var _ Message = he
}

func TestParseSystemMessage_ModelFallback(t *testing.T) {
	tests := []struct {
		name    string
		trigger string
		want    ModelFallbackTrigger
	}{
		{"model_not_found", "model_not_found", ModelFallbackTriggerModelNotFound},
		{"permission_denied", "permission_denied", ModelFallbackTriggerPermissionDenied},
		{"overloaded", "overloaded", ModelFallbackTriggerOverloaded},
		{"server_error", "server_error", ModelFallbackTriggerServerError},
		{"last_resort", "last_resort", ModelFallbackTriggerLastResort},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := map[string]any{
				"type":           "system",
				"subtype":        "model_fallback",
				"trigger":        tt.trigger,
				"model":          "claude-sonnet-4-6",
				"original_model": "claude-fable-5",
				"session_id":     "sess1",
				"uuid":           "uuid1",
			}
			msg, err := ParseMessage(data)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			mf, ok := msg.(*ModelFallbackMessage)
			if !ok {
				t.Fatalf("expected *ModelFallbackMessage, got %T", msg)
			}
			if mf.Trigger != tt.want {
				t.Errorf("Trigger: got %q, want %q", mf.Trigger, tt.want)
			}
			if mf.Model != "claude-sonnet-4-6" {
				t.Errorf("Model: got %q, want %q", mf.Model, "claude-sonnet-4-6")
			}
			if mf.OriginalModel != "claude-fable-5" {
				t.Errorf("OriginalModel: got %q, want %q", mf.OriginalModel, "claude-fable-5")
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Tests for non-dict content block validation — issue #459
// Port of Python SDK PR anthropics/claude-agent-sdk-python#1058 (commit d47b180).
// ---------------------------------------------------------------------------

func TestParseMessage_NonDictContentBlock_AssistantReturnsError(t *testing.T) {
	data := map[string]any{
		"type": "assistant",
		"message": map[string]any{
			"content": []any{"unexpected_string"},
			"model":   "claude-sonnet-4-6",
		},
	}
	_, err := ParseMessage(data)
	if err == nil {
		t.Fatal("expected error for non-dict content block in assistant message, got nil")
	}
	if _, ok := err.(*MessageParseError); !ok {
		t.Fatalf("expected *MessageParseError, got %T: %v", err, err)
	}
}

func TestParseMessage_NonDictContentBlock_UserReturnsError(t *testing.T) {
	data := map[string]any{
		"type": "user",
		"message": map[string]any{
			"role":    "user",
			"content": []any{42},
		},
	}
	_, err := ParseMessage(data)
	if err == nil {
		t.Fatal("expected error for non-dict content block in user message, got nil")
	}
	if _, ok := err.(*MessageParseError); !ok {
		t.Fatalf("expected *MessageParseError, got %T: %v", err, err)
	}
}

// TestParseResultMessage_FirstTextPostQueueFields verifies the
// first_text_post_queue_wait_ms / first_text_post_queued_behind fields parse,
// and stay nil/empty when absent. Port of TypeScript SDK v0.3.287.
func TestParseResultMessage_FirstTextPostQueueFields(t *testing.T) {
	base := map[string]any{"type": "result", "subtype": "success", "session_id": "s"}

	with := map[string]any{}
	for k, v := range base {
		with[k] = v
	}
	with["first_text_post_queue_wait_ms"] = float64(12)
	with["first_text_post_queued_behind"] = "durable_post"
	msg, err := ParseMessage(with)
	if err != nil {
		t.Fatalf("ParseMessage failed: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.FirstTextPostQueueWaitMs == nil || *r.FirstTextPostQueueWaitMs != 12 {
		t.Errorf("FirstTextPostQueueWaitMs = %v, want 12", r.FirstTextPostQueueWaitMs)
	}
	if r.FirstTextPostQueuedBehind != FirstStreamPostQueuedBehindDurablePost {
		t.Errorf("FirstTextPostQueuedBehind = %q, want durable_post", r.FirstTextPostQueuedBehind)
	}

	msg, err = ParseMessage(base)
	if err != nil {
		t.Fatalf("ParseMessage failed: %v", err)
	}
	r = msg.(*ResultMessage)
	if r.FirstTextPostQueueWaitMs != nil || r.FirstTextPostQueuedBehind != "" {
		t.Errorf("expected nil/empty when absent, got %v / %q", r.FirstTextPostQueueWaitMs, r.FirstTextPostQueuedBehind)
	}
}

func TestParseMessage_AgentID(t *testing.T) {
	a, err := ParseMessage(map[string]any{
		"type":     "assistant",
		"agent_id": "agent-1",
		"message":  map[string]any{"model": "m", "content": []any{map[string]any{"type": "text", "text": "hi"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := a.(*AssistantMessage).AgentID; got != "agent-1" {
		t.Errorf("AssistantMessage.AgentID = %q", got)
	}
	u, err := ParseMessage(map[string]any{
		"type":     "user",
		"agent_id": "agent-1",
		"message":  map[string]any{"role": "user", "content": "hi"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := u.(*UserMessage).AgentID; got != "agent-1" {
		t.Errorf("UserMessage.AgentID = %q", got)
	}
	main, _ := ParseMessage(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": "hi"}})
	if got := main.(*UserMessage).AgentID; got != "" {
		t.Errorf("AgentID = %q, want empty when absent", got)
	}
}

func TestParseMessage_TaskRunIDAndParentTaskID(t *testing.T) {
	sys := func(subtype string, extra map[string]any) map[string]any {
		d := map[string]any{"type": "system", "subtype": subtype, "task_id": "t1", "run_id": "r1", "uuid": "u1", "session_id": "s1"}
		for k, v := range extra {
			d[k] = v
		}
		return d
	}
	started, err := ParseMessage(sys("task_started", map[string]any{"parent_task_id": "p1"}))
	if err != nil {
		t.Fatal(err)
	}
	if m := started.(*TaskStartedMessage); m.RunID != "r1" || m.ParentTaskID != "p1" {
		t.Errorf("task_started RunID/ParentTaskID = %q/%q", m.RunID, m.ParentTaskID)
	}
	progress, _ := ParseMessage(sys("task_progress", nil))
	if m := progress.(*TaskProgressMessage); m.RunID != "r1" {
		t.Errorf("task_progress RunID = %q", m.RunID)
	}
	notif, _ := ParseMessage(sys("task_notification", map[string]any{"status": "completed"}))
	if m := notif.(*TaskNotificationMessage); m.RunID != "r1" {
		t.Errorf("task_notification RunID = %q", m.RunID)
	}
	updated, _ := ParseMessage(sys("task_updated", map[string]any{"patch": map[string]any{"status": "completed"}}))
	if m := updated.(*TaskUpdatedMessage); m.RunID != "r1" {
		t.Errorf("task_updated RunID = %q", m.RunID)
	}
	bg, _ := ParseMessage(map[string]any{
		"type": "system", "subtype": "background_tasks_changed",
		"tasks": []any{map[string]any{"task_id": "t1", "task_type": "local_agent", "run_id": "r1", "parent_task_id": "p1"}},
	})
	if m := bg.(*BackgroundTasksChangedMessage); len(m.Tasks) != 1 || m.Tasks[0].RunID != "r1" || m.Tasks[0].ParentTaskID != "p1" {
		t.Errorf("background_tasks_changed tasks = %+v", m.Tasks)
	}
	absent, _ := ParseMessage(sys("task_started", nil))
	if m := absent.(*TaskStartedMessage); m.ParentTaskID != "" {
		t.Errorf("ParentTaskID = %q, want empty when absent", m.ParentTaskID)
	}
}

func TestParseMessage_UserMessageOriginRunID(t *testing.T) {
	msg, err := ParseMessage(map[string]any{
		"type":    "user",
		"message": map[string]any{"role": "user", "content": "done"},
		"origin":  map[string]any{"kind": "task-notification", "runId": "r1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if o := msg.(*UserMessage).Origin; o == nil || o.RunID != "r1" {
		t.Errorf("Origin = %+v, want RunID r1", o)
	}
}

func TestParseMessage_BackgroundTasksChangedSubagentType(t *testing.T) {
	msg, err := ParseMessage(map[string]any{
		"type": "system", "subtype": "background_tasks_changed", "uuid": "u1", "session_id": "s1",
		"tasks": []any{map[string]any{"task_id": "t1", "task_type": "local_agent", "description": "d", "subagent_type": "general-purpose"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := msg.(*BackgroundTasksChangedMessage)
	if len(m.Tasks) != 1 || m.Tasks[0].SubagentType != "general-purpose" {
		t.Errorf("Tasks = %+v", m.Tasks)
	}
}

// TestParseMessage_CommandLifecycleTopLevelFrame parses the frame as Claude
// Code CLI 2.1.312 sends it: a top-level type, the command's id in
// command_uuid and the event's own id in uuid. Previously ParseMessage
// returned nil for it, so consumers never saw a command's lifecycle.
// (https://github.com/Flohs/claude-agent-sdk-go/issues/804)
func TestParseMessage_CommandLifecycleTopLevelFrame(t *testing.T) {
	data := map[string]any{
		"type":         "command_lifecycle",
		"command_uuid": "prompt-uuid-1",
		"state":        "cancelled",
		"uuid":         "event-uuid-1",
		"session_id":   "sess-1",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cl, ok := msg.(*CommandLifecycleMessage)
	if !ok {
		t.Fatalf("expected *CommandLifecycleMessage, got %T", msg)
	}
	if cl.CommandUUID != "prompt-uuid-1" {
		t.Errorf("CommandUUID = %q, want the command_uuid", cl.CommandUUID)
	}
	if cl.UUID != "event-uuid-1" {
		t.Errorf("UUID = %q, want the event's own uuid", cl.UUID)
	}
	if cl.State != CommandLifecycleStateCancelled || cl.SessionID != "sess-1" {
		t.Errorf("State = %q, SessionID = %q", cl.State, cl.SessionID)
	}
	if cl.Subtype != "command_lifecycle" {
		t.Errorf("Subtype = %q, want command_lifecycle for callers that switch on it", cl.Subtype)
	}
}

func TestParseMessage_CommandLifecycleRefused(t *testing.T) {
	msg, err := ParseMessage(map[string]any{"type": "command_lifecycle", "command_uuid": "c", "state": "refused"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cl, ok := msg.(*CommandLifecycleMessage); !ok || cl.State != CommandLifecycleStateRefused {
		t.Fatalf("got %#v", msg)
	}
}

// TestParseMessage_UserMessageIsReplay reads the echo the CLI sends for a
// user message it took from stdin when replay-user-messages is on.
// (https://github.com/Flohs/claude-agent-sdk-go/issues/808)
func TestParseMessage_UserMessageIsReplay(t *testing.T) {
	echo := map[string]any{
		"type":               "user",
		"uuid":               "prompt-uuid-1",
		"isReplay":           true,
		"session_id":         "sess-1",
		"parent_tool_use_id": nil,
		"message":            map[string]any{"role": "user", "content": "also check the logs"},
	}
	msg, err := ParseMessage(echo)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	um, ok := msg.(*UserMessage)
	if !ok || !um.IsReplay || um.UUID != "prompt-uuid-1" {
		t.Fatalf("want the echo marked IsReplay with its uuid, got %#v", msg)
	}

	delete(echo, "isReplay")
	msg, _ = ParseMessage(echo)
	if msg.(*UserMessage).IsReplay {
		t.Fatal("a user message without isReplay must not be marked as an echo")
	}
}

// The CLI's label for a batch of tool calls, sent when it runs with
// CLAUDE_CODE_EMIT_TOOL_USE_SUMMARIES=true. Captured from CLI 2.1.312.
func TestParseToolUseSummaryMessage(t *testing.T) {
	data := map[string]any{
		"type":                   "tool_use_summary",
		"summary":                "Listed files, counted a.txt lines",
		"preceding_tool_use_ids": []any{"toolu_016wE3FBYnp2CJ2LLbv5v8Ks", "toolu_011uwe9g6vk82oSbktBiMEdy"},
		"uuid":                   "8ec7ff7c-4e53-4906-ba50-af6ea47b0f93",
		"session_id":             "95f3d083-94f4-44e6-ad85-7dd6f3f11a52",
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	ts, ok := msg.(*ToolUseSummaryMessage)
	if !ok {
		t.Fatalf("expected *ToolUseSummaryMessage, got %T", msg)
	}
	if ts.Summary != "Listed files, counted a.txt lines" {
		t.Errorf("Summary = %q", ts.Summary)
	}
	if len(ts.PrecedingToolUseIDs) != 2 || ts.PrecedingToolUseIDs[0] != "toolu_016wE3FBYnp2CJ2LLbv5v8Ks" || ts.PrecedingToolUseIDs[1] != "toolu_011uwe9g6vk82oSbktBiMEdy" {
		t.Errorf("PrecedingToolUseIDs = %v", ts.PrecedingToolUseIDs)
	}
	if ts.UUID != "8ec7ff7c-4e53-4906-ba50-af6ea47b0f93" || ts.SessionID != "95f3d083-94f4-44e6-ad85-7dd6f3f11a52" {
		t.Errorf("UUID = %q, SessionID = %q", ts.UUID, ts.SessionID)
	}
}

// A summary without ids still parses; the ids are simply empty.
func TestParseToolUseSummaryMessageWithoutIDs(t *testing.T) {
	msg, err := ParseMessage(map[string]any{"type": "tool_use_summary", "summary": "Read the config"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	ts, ok := msg.(*ToolUseSummaryMessage)
	if !ok || ts.Summary != "Read the config" || len(ts.PrecedingToolUseIDs) != 0 {
		t.Fatalf("got %#v", msg)
	}
}

// TestParseMessage_ResultMessage_InvalidConfigFile verifies the
// invalid_config_file object of a config_file_invalid result is parsed, and
// is nil when absent. Port of TypeScript SDK v0.3.324.
func TestParseMessage_ResultMessage_InvalidConfigFile(t *testing.T) {
	data := map[string]any{
		"type":                   "result",
		"subtype":                "error_during_execution",
		"is_error":               true,
		"session_id":             "s",
		"startup_failure_reason": "config_file_invalid",
		"invalid_config_file": map[string]any{
			"path":            "/home/u/.claude.json",
			"is_global":       true,
			"backup_searched": true,
			"backup_path":     "/home/u/.claude/backups/.claude.json.backup.1",
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got := msg.(*ResultMessage).InvalidConfigFile
	want := &InvalidConfigFile{
		Path:           "/home/u/.claude.json",
		IsGlobal:       true,
		BackupSearched: true,
		BackupPath:     "/home/u/.claude/backups/.claude.json.backup.1",
	}
	if got == nil || *got != *want {
		t.Fatalf("InvalidConfigFile = %+v, want %+v", got, want)
	}

	delete(data, "invalid_config_file")
	msg, err = ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := msg.(*ResultMessage).InvalidConfigFile; got != nil {
		t.Errorf("InvalidConfigFile = %+v, want nil when absent", got)
	}
}

func TestParseMessage_TaskStarted_PromptWorkflowNameSkipTranscript(t *testing.T) {
	data := map[string]any{
		"type":            "system",
		"subtype":         "task_started",
		"task_id":         "t1",
		"description":     "Run the spec workflow",
		"uuid":            "u1",
		"session_id":      "s1",
		"task_type":       "local_workflow",
		"workflow_name":   "spec",
		"prompt":          "Write the spec for the parser",
		"skip_transcript": true,
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	task := msg.(*TaskStartedMessage)
	if task.WorkflowName != "spec" {
		t.Errorf("WorkflowName = %q, want spec", task.WorkflowName)
	}
	if task.Prompt != "Write the spec for the parser" {
		t.Errorf("Prompt = %q", task.Prompt)
	}
	if task.SkipTranscript == nil || !*task.SkipTranscript {
		t.Errorf("SkipTranscript = %v, want true", task.SkipTranscript)
	}
}

func TestParseMessage_TaskStarted_PromptWorkflowNameSkipTranscriptAbsent(t *testing.T) {
	data := map[string]any{
		"type":        "system",
		"subtype":     "task_started",
		"task_id":     "t1",
		"description": "Running task",
		"uuid":        "u1",
		"session_id":  "s1",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	task := msg.(*TaskStartedMessage)
	if task.Prompt != "" || task.WorkflowName != "" || task.SkipTranscript != nil {
		t.Errorf("expected zero values when absent, got Prompt=%q WorkflowName=%q SkipTranscript=%v",
			task.Prompt, task.WorkflowName, task.SkipTranscript)
	}
}

func TestParseMessage_ResultMessage_Origin_ExternalEvent(t *testing.T) {
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   false,
		"session_id": "s",
		"origin": map[string]any{
			"kind":    "task-notification",
			"subkind": "external-event",
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if r.Origin == nil {
		t.Fatal("Origin = nil, want non-nil")
	}
	if r.Origin.Kind != MessageOriginKindTaskNotification {
		t.Errorf("Origin.Kind = %q, want %q", r.Origin.Kind, MessageOriginKindTaskNotification)
	}
	if r.Origin.Subkind != MessageOriginSubkindExternalEvent {
		t.Errorf("Origin.Subkind = %q, want %q", r.Origin.Subkind, MessageOriginSubkindExternalEvent)
	}
}

func TestMessageOriginSubkindValues(t *testing.T) {
	cases := map[string]string{
		MessageOriginSubkindScheduledTrigger: "scheduled-trigger",
		MessageOriginSubkindPeerSendMessage:  "peer-send-message",
		MessageOriginSubkindProjectsRelay:    "projects-relay",
		MessageOriginSubkindSessionInbox:     "session-inbox",
		MessageOriginSubkindExternalEvent:    "external-event",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("subkind constant = %q, want %q", got, want)
		}
	}
}

func TestParseMessage_TaskNotificationDurationMs(t *testing.T) {
	base := func(extra map[string]any) map[string]any {
		d := map[string]any{
			"type": "system", "subtype": "task_notification", "task_id": "t1",
			"status": "completed", "output_file": "/tmp/o", "summary": "done",
			"uuid": "u1", "session_id": "s1",
			"usage": map[string]any{"total_tokens": 1.0, "tool_uses": 0.0, "duration_ms": 9.0},
		}
		for k, v := range extra {
			d[k] = v
		}
		return d
	}
	msg, err := ParseMessage(base(map[string]any{"duration_ms": 1234.0}))
	if err != nil {
		t.Fatal(err)
	}
	m := msg.(*TaskNotificationMessage)
	if m.DurationMs == nil || *m.DurationMs != 1234 {
		t.Errorf("DurationMs = %v, want 1234", m.DurationMs)
	}
	if m.Usage == nil || m.Usage.DurationMs != 9 {
		t.Errorf("Usage = %+v, want DurationMs 9", m.Usage)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"duration_ms":1234`) {
		t.Errorf("marshaled = %s, want duration_ms 1234", b)
	}

	absent, _ := ParseMessage(base(nil))
	if d := absent.(*TaskNotificationMessage).DurationMs; d != nil {
		t.Errorf("DurationMs = %v, want nil when absent", *d)
	}
}

func TestParseMessage_ResultPermissionDenials(t *testing.T) {
	data := map[string]any{
		"type":       "result",
		"subtype":    "success",
		"is_error":   true,
		"result":     "final text",
		"session_id": "s1",
		"permission_denials": []any{
			map[string]any{
				"tool_name":           "Bash",
				"tool_use_id":         "toolu_1",
				"tool_input":          map[string]any{"command": "rm -rf build"},
				"auto_mode_unchecked": "no_verdict",
			},
			"not an object",
			map[string]any{
				"tool_name":   "Write",
				"tool_use_id": "toolu_2",
				"tool_input":  map[string]any{"file_path": "/tmp/x"},
			},
		},
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if len(r.PermissionDenials) != 2 {
		t.Fatalf("PermissionDenials = %+v, want 2 entries", r.PermissionDenials)
	}
	d := r.PermissionDenials[0]
	if d.ToolName != "Bash" || d.ToolUseID != "toolu_1" || d.ToolInput["command"] != "rm -rf build" {
		t.Errorf("first denial = %+v", d)
	}
	if d.AutoModeUnchecked != AutoModeUncheckedNoVerdict {
		t.Errorf("AutoModeUnchecked = %q, want %q", d.AutoModeUnchecked, AutoModeUncheckedNoVerdict)
	}
	if got := r.PermissionDenials[1].AutoModeUnchecked; got != "" {
		t.Errorf("second AutoModeUnchecked = %q, want empty", got)
	}

	out, err := json.Marshal(r.PermissionDenials[0])
	if err != nil {
		t.Fatal(err)
	}
	want := `{"tool_name":"Bash","tool_use_id":"toolu_1","tool_input":{"command":"rm -rf build"},"auto_mode_unchecked":"no_verdict"}`
	if string(out) != want {
		t.Errorf("marshal = %s, want %s", out, want)
	}
}

func TestParseMessage_ResultPermissionDenialsAbsentAndEmpty(t *testing.T) {
	base := map[string]any{"type": "result", "subtype": "success", "session_id": "s1"}
	msg, err := ParseMessage(base)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := msg.(*ResultMessage).PermissionDenials; got != nil {
		t.Errorf("PermissionDenials = %+v without the field, want nil", got)
	}

	base["permission_denials"] = []any{}
	msg, err = ParseMessage(base)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := msg.(*ResultMessage).PermissionDenials; got == nil || len(got) != 0 {
		t.Errorf("PermissionDenials = %#v for an empty array, want empty non-nil", got)
	}
}

func TestParseMessage_ResultPermissionDenialNobodyToAsk(t *testing.T) {
	msg, err := ParseMessage(map[string]any{
		"type":       "result",
		"subtype":    "success",
		"session_id": "s1",
		"permission_denials": []any{
			map[string]any{
				"tool_name":           "Write",
				"tool_use_id":         "toolu_1",
				"tool_input":          map[string]any{"file_path": "/tmp/x"},
				"auto_mode_unchecked": "nobody_to_ask",
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	r := msg.(*ResultMessage)
	if len(r.PermissionDenials) != 1 {
		t.Fatalf("PermissionDenials = %+v, want 1 entry", r.PermissionDenials)
	}
	if got := r.PermissionDenials[0].AutoModeUnchecked; got != AutoModeUncheckedNobodyToAsk {
		t.Errorf("AutoModeUnchecked = %q, want %q", got, AutoModeUncheckedNobodyToAsk)
	}
}

// TestParseMessage_ApiRetry_WireKeys checks the keys Claude Code sends
// (SDKAPIRetryMessage in the TypeScript SDK's sdk.d.ts).
func TestParseMessage_ApiRetry_WireKeys(t *testing.T) {
	data := map[string]any{
		"type":           "system",
		"subtype":        "api_retry",
		"attempt":        float64(3),
		"max_retries":    float64(10),
		"retry_delay_ms": float64(2500),
		"error_status":   nil,
		"error":          "rate_limit",
		"uuid":           "u-1",
		"session_id":     "s-1",
	}
	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m, ok := msg.(*ApiRetryMessage)
	if !ok {
		t.Fatalf("expected *ApiRetryMessage, got %T", msg)
	}
	if m.AttemptNumber != 3 {
		t.Errorf("AttemptNumber = %d, want 3", m.AttemptNumber)
	}
	if m.MaxRetries != 10 {
		t.Errorf("MaxRetries = %d, want 10", m.MaxRetries)
	}
	if m.MaxAttempts != 11 {
		t.Errorf("MaxAttempts = %d, want 11 (MaxRetries + 1)", m.MaxAttempts)
	}
	if m.DelayMs != 2500 {
		t.Errorf("DelayMs = %d, want 2500", m.DelayMs)
	}
	if m.ErrorStatus != nil {
		t.Errorf("ErrorStatus = %v, want nil", *m.ErrorStatus)
	}
	if m.Error != ApiRetryErrorRateLimit {
		t.Errorf("Error = %q, want rate_limit", m.Error)
	}
	if m.ErrorMessage != "" {
		t.Errorf("ErrorMessage = %q, want empty", m.ErrorMessage)
	}
}

func TestParseMessage_ApiRetry_NoMaxRetries(t *testing.T) {
	msg, err := ParseMessage(map[string]any{
		"type":    "system",
		"subtype": "api_retry",
		"attempt": float64(1),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m := msg.(*ApiRetryMessage)
	if m.MaxRetries != 0 || m.MaxAttempts != 0 {
		t.Errorf("MaxRetries = %d, MaxAttempts = %d, want 0 and 0", m.MaxRetries, m.MaxAttempts)
	}
}

func TestParseMessage_ApiRetry_NoResponse(t *testing.T) {
	msg, err := ParseMessage(map[string]any{
		"type":           "system",
		"subtype":        "api_retry",
		"attempt":        float64(1),
		"max_retries":    float64(1),
		"retry_delay_ms": float64(0),
		"error_status":   nil,
		"error":          "unknown",
		"no_response":    map[string]any{"waited_ms": float64(60000), "retry_wait_ms": float64(120000)},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m := msg.(*ApiRetryMessage)
	if m.NoResponse == nil {
		t.Fatal("NoResponse = nil, want set")
	}
	if m.NoResponse.WaitedMs != 60000 || m.NoResponse.RetryWaitMs != 120000 {
		t.Errorf("NoResponse = %+v, want {60000 120000}", *m.NoResponse)
	}

	msg, err = ParseMessage(map[string]any{"type": "system", "subtype": "api_retry", "attempt": float64(1)})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if nr := msg.(*ApiRetryMessage).NoResponse; nr != nil {
		t.Errorf("NoResponse = %+v, want nil", *nr)
	}
}

func TestParseMessage_ApiRetry_UsageLimit(t *testing.T) {
	msg, err := ParseMessage(map[string]any{
		"type":           "system",
		"subtype":        "api_retry",
		"attempt":        float64(1),
		"max_retries":    float64(10),
		"retry_delay_ms": float64(21600000),
		"error_status":   float64(429),
		"error":          "rate_limit",
		"usage_limit":    map[string]any{"rate_limit_type": "five_hour", "resets_at": float64(1797400000)},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	m := msg.(*ApiRetryMessage)
	if m.UsageLimit == nil {
		t.Fatal("UsageLimit = nil, want set")
	}
	if m.UsageLimit.RateLimitType != "five_hour" || m.UsageLimit.ResetsAt != 1797400000 {
		t.Errorf("UsageLimit = %+v, want {five_hour 1797400000}", *m.UsageLimit)
	}

	// rate_limit_type is absent when the API didn't name a limit.
	msg, err = ParseMessage(map[string]any{
		"type":        "system",
		"subtype":     "api_retry",
		"usage_limit": map[string]any{"resets_at": float64(1797400000)},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	ul := msg.(*ApiRetryMessage).UsageLimit
	if ul == nil || ul.RateLimitType != "" || ul.ResetsAt != 1797400000 {
		t.Errorf("UsageLimit = %+v, want {\"\" 1797400000}", ul)
	}

	msg, err = ParseMessage(map[string]any{"type": "system", "subtype": "api_retry"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ul := msg.(*ApiRetryMessage).UsageLimit; ul != nil {
		t.Errorf("UsageLimit = %+v, want nil", *ul)
	}
}

func TestParseMessage_UserMessage_ToolUseResultValue(t *testing.T) {
	cases := []struct {
		name    string
		result  any
		wantMap bool
	}{
		{"object", map[string]any{"stdout": "ok"}, true},
		{"list from an MCP tool", []any{map[string]any{"type": "text", "text": "hi"}}, false},
		{"string from a denied call", "Error: permission denied", false},
		{"number", float64(3), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg, err := ParseMessage(map[string]any{
				"type":            "user",
				"message":         map[string]any{"content": "x"},
				"tool_use_result": tc.result,
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			user := msg.(*UserMessage)
			if !reflect.DeepEqual(user.ToolUseResultValue, tc.result) {
				t.Fatalf("ToolUseResultValue = %#v, want %#v", user.ToolUseResultValue, tc.result)
			}
			if tc.wantMap {
				if !reflect.DeepEqual(user.ToolUseResult, tc.result) {
					t.Fatalf("ToolUseResult = %#v, want %#v", user.ToolUseResult, tc.result)
				}
			} else if user.ToolUseResult != nil {
				t.Fatalf("ToolUseResult = %#v, want nil for a non-object result", user.ToolUseResult)
			}
		})
	}
}

func TestParseMessage_UserMessage_ToolUseResultAbsent(t *testing.T) {
	for _, data := range []map[string]any{
		{"type": "user", "message": map[string]any{"content": "x"}},
		{"type": "user", "message": map[string]any{"content": "x"}, "tool_use_result": nil},
	} {
		msg, err := ParseMessage(data)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		user := msg.(*UserMessage)
		if user.ToolUseResultValue != nil || user.ToolUseResult != nil {
			t.Fatalf("want nil results, got %#v and %#v", user.ToolUseResultValue, user.ToolUseResult)
		}
	}
}

func TestUserMessage_ToolUseResultValueNotMarshaled(t *testing.T) {
	data, err := json.Marshal(UserMessage{
		Content:            "x",
		ToolUseResult:      map[string]any{"a": "b"},
		ToolUseResultValue: map[string]any{"a": "b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); !strings.Contains(got, `"tool_use_result":{"a":"b"}`) || strings.Count(got, "tool_use_result") != 1 {
		t.Fatalf("unexpected JSON: %s", got)
	}
}
