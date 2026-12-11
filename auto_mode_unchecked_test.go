package claude

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// initializeRequest runs initialize against an auto-responding transport
// and returns the initialize request the query wrote.
func initializeRequest(t *testing.T, cfg queryConfig) map[string]any {
	t.Helper()
	mt := newAutoRespondTransport()
	cfg.transport = mt
	q := newQuery(cfg)
	q.start()
	if _, err := q.initialize(); err != nil {
		t.Fatalf("initialize failed: %v", err)
	}
	mt.mu.Lock()
	written := make([]string, len(mt.written))
	copy(written, mt.written)
	mt.mu.Unlock()
	_ = q.close()

	for _, w := range written {
		var msg map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(w)), &msg); err != nil {
			continue
		}
		if req, _ := msg["request"].(map[string]any); req != nil && req["subtype"] == "initialize" {
			return req
		}
	}
	t.Fatal("no initialize request written")
	return nil
}

func TestInitialize_AskWhenAutoModeCannotCheck(t *testing.T) {
	req := initializeRequest(t, queryConfig{askWhenAutoModeCannotCheck: true})
	if req["askWhenAutoModeCannotCheck"] != true {
		t.Errorf("askWhenAutoModeCannotCheck = %v, want true", req["askWhenAutoModeCannotCheck"])
	}

	req = initializeRequest(t, queryConfig{})
	if _, ok := req["askWhenAutoModeCannotCheck"]; ok {
		t.Error("askWhenAutoModeCannotCheck should be omitted when false")
	}
}

func TestHandleCanUseTool_AutoModeUnchecked(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
		want  bool
	}{
		{"true", true, true},
		{"absent", nil, false},
		{"not a bool", "true", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gotCtx ToolPermissionContext
			q := newQuery(queryConfig{
				transport: newMockTransport(),
				canUseTool: func(ctx context.Context, toolName string, input map[string]any, permCtx ToolPermissionContext) (PermissionResult, error) {
					gotCtx = permCtx
					return PermissionResultAllow{}, nil
				},
			})
			request := map[string]any{
				"subtype":     "can_use_tool",
				"tool_name":   "Bash",
				"tool_use_id": "tu-1",
				"input":       map[string]any{},
			}
			if tc.value != nil {
				request["auto_mode_unchecked"] = tc.value
			}
			q.handleControlRequest(map[string]any{"request_id": "req-1", "request": request})
			if gotCtx.AutoModeUnchecked != tc.want {
				t.Errorf("AutoModeUnchecked = %v, want %v", gotCtx.AutoModeUnchecked, tc.want)
			}
		})
	}
}
