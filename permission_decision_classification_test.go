package claude

import (
	"context"
	"encoding/json"
	"testing"
)

func canUseToolResponseBody(t *testing.T, result PermissionResult) map[string]any {
	t.Helper()
	mt := newMockTransport()
	q := newQuery(queryConfig{
		transport: mt,
		canUseTool: func(ctx context.Context, toolName string, input map[string]any, permCtx ToolPermissionContext) (PermissionResult, error) {
			return result, nil
		},
	})
	q.handleControlRequest(map[string]any{
		"request_id": "req-class",
		"request": map[string]any{
			"subtype":     "can_use_tool",
			"tool_name":   "Bash",
			"tool_use_id": "tu-class",
			"input":       map[string]any{"command": "ls"},
		},
	})
	if len(mt.written) != 1 {
		t.Fatalf("expected one control_response write, got %d", len(mt.written))
	}
	var resp map[string]any
	if err := json.Unmarshal([]byte(mt.written[0]), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	inner, _ := resp["response"].(map[string]any)
	if inner["subtype"] != "success" {
		t.Fatalf("expected success response, got %v", resp)
	}
	body, _ := inner["response"].(map[string]any)
	return body
}

func TestHandleCanUseTool_SendsDecisionClassification(t *testing.T) {
	tests := []struct {
		name     string
		result   PermissionResult
		behavior string
		want     string
	}{
		{"allow config", PermissionResultAllow{DecisionClassification: PermissionDecisionConfig}, "allow", "config"},
		{"allow temporary", PermissionResultAllow{DecisionClassification: PermissionDecisionUserTemporary}, "allow", "user_temporary"},
		{"allow permanent", PermissionResultAllow{DecisionClassification: PermissionDecisionUserPermanent}, "allow", "user_permanent"},
		{"deny reject", PermissionResultDeny{Message: "no", DecisionClassification: PermissionDecisionUserReject}, "deny", "user_reject"},
		{"deny config", PermissionResultDeny{Message: "policy", DecisionClassification: PermissionDecisionConfig}, "deny", "config"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := canUseToolResponseBody(t, tt.result)
			if body["behavior"] != tt.behavior {
				t.Fatalf("behavior = %v, want %s", body["behavior"], tt.behavior)
			}
			if body["decisionClassification"] != tt.want {
				t.Errorf("decisionClassification = %v, want %s", body["decisionClassification"], tt.want)
			}
		})
	}
}

func TestHandleCanUseTool_OmitsEmptyDecisionClassification(t *testing.T) {
	for _, result := range []PermissionResult{PermissionResultAllow{}, PermissionResultDeny{Message: "no"}} {
		body := canUseToolResponseBody(t, result)
		if v, has := body["decisionClassification"]; has {
			t.Errorf("%T: decisionClassification should be omitted, got %v", result, v)
		}
	}
}

func TestPermissionResult_DecisionClassificationJSON(t *testing.T) {
	b, err := json.Marshal(PermissionResultDeny{Message: "m", DecisionClassification: PermissionDecisionConfig})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"message":"m","decisionClassification":"config"}`; got != want {
		t.Errorf("json = %s, want %s", got, want)
	}
}
