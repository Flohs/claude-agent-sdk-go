package claude

import (
	"context"
	"encoding/json"
	"testing"
)

func TestHandleCanUseTool_DenyMessage(t *testing.T) {
	for _, tc := range []struct {
		name    string
		message string
		want    string
	}{
		{"empty", "", "Permission to use Bash has been denied."},
		{"whitespace", " \t\n", "Permission to use Bash has been denied."},
		{"set", "not in this repo", "not in this repo"},
		{"kept as given", "  padded  ", "  padded  "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mt := newMockTransport()
			q := newQuery(queryConfig{
				transport: mt,
				canUseTool: func(ctx context.Context, toolName string, input map[string]any, permCtx ToolPermissionContext) (PermissionResult, error) {
					return PermissionResultDeny{Message: tc.message}, nil
				},
			})
			q.handleControlRequest(map[string]any{
				"request_id": "req-1",
				"request": map[string]any{
					"subtype":     "can_use_tool",
					"tool_name":   "Bash",
					"tool_use_id": "tu-1",
					"input":       map[string]any{},
				},
			})

			mt.mu.Lock()
			defer mt.mu.Unlock()
			if len(mt.written) != 1 {
				t.Fatalf("expected one response, got %d", len(mt.written))
			}
			var resp map[string]any
			if err := json.Unmarshal([]byte(mt.written[0]), &resp); err != nil {
				t.Fatal(err)
			}
			inner, _ := resp["response"].(map[string]any)
			payload, _ := inner["response"].(map[string]any)
			if payload["behavior"] != "deny" || payload["message"] != tc.want {
				t.Errorf("response = %v, want deny with message %q", payload, tc.want)
			}
		})
	}
}
