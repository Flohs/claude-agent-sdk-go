package claude

import (
	"testing"
	"time"
)

// TestBuildEnv_SetsSDKReadsSessionState verifies that the CLI is started with
// CLAUDE_CODE_SDK_READS_SESSION_STATE=1, so it sends the session_state_changed
// frames waitForIdleState reads. Port of Python SDK v0.2.193 and TypeScript
// SDK v0.3.347.
func TestBuildEnv_SetsSDKReadsSessionState(t *testing.T) {
	t.Setenv(sdkReadsSessionStateEnv, "")
	tr := &SubprocessTransport{options: &Options{InheritEnv: boolPtr(false)}}
	got := envValues(tr.buildEnv(), sdkReadsSessionStateEnv)
	if len(got) != 1 || got[0] != "1" {
		t.Fatalf("%s = %v, want [1]", sdkReadsSessionStateEnv, got)
	}
}

// TestBuildEnv_SDKReadsSessionStateCallerWins verifies that a value the
// caller chose, through Options.Env or the inherited environment and in any
// case, is left alone.
func TestBuildEnv_SDKReadsSessionStateCallerWins(t *testing.T) {
	tr := &SubprocessTransport{options: &Options{
		InheritEnv: boolPtr(false),
		Env:        map[string]string{"claude_code_sdk_reads_session_state": "0"},
	}}
	env := tr.buildEnv()
	if got := envValues(env, sdkReadsSessionStateEnv); len(got) != 0 {
		t.Fatalf("%s = %v, want it left out when Options.Env sets it", sdkReadsSessionStateEnv, got)
	}
	if got := envValues(env, "claude_code_sdk_reads_session_state"); len(got) != 1 || got[0] != "0" {
		t.Fatalf("caller's value = %v, want [0]", got)
	}

	t.Setenv(sdkReadsSessionStateEnv, "0")
	tr = &SubprocessTransport{options: &Options{}}
	if got := envValues(tr.buildEnv(), sdkReadsSessionStateEnv); len(got) != 1 || got[0] != "0" {
		t.Fatalf("%s = %v, want the inherited [0] only", sdkReadsSessionStateEnv, got)
	}
}

// TestReadMessages_DropsHostOnlySessionState verifies that a
// session_state_changed frame marked sdk_host_only updates the tracked state
// but does not reach the message stream, while an unmarked one (the caller
// set CLAUDE_CODE_EMIT_SESSION_STATE_EVENTS) still does.
func TestReadMessages_DropsHostOnlySessionState(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	out := q.receiveMessages()

	mt.messages <- map[string]any{
		"type": "system", "subtype": "session_state_changed",
		"state": "running", "sdk_host_only": true,
	}
	mt.messages <- map[string]any{
		"type": "system", "subtype": "session_state_changed", "state": "idle",
	}

	select {
	case msg := <-out:
		if msg["state"] != "idle" || msg["sdk_host_only"] != nil {
			t.Fatalf("first message delivered = %v, want the unmarked idle frame", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the unmarked session_state_changed frame")
	}

	q.stateMu.Lock()
	seen, state := q.sawSessionState, q.lastSessionState
	q.stateMu.Unlock()
	if !seen || state != SessionStateChangedStateIdle {
		t.Fatalf("tracked state = %v (seen %v), want idle", state, seen)
	}

	mt.messages <- map[string]any{
		"type": "system", "subtype": "session_state_changed",
		"state": "running", "sdk_host_only": true,
	}
	mt.messages <- map[string]any{"type": "assistant", "message": map[string]any{}}
	select {
	case msg := <-out:
		if msg["type"] != "assistant" {
			t.Fatalf("delivered %v, want the host-only frame skipped", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the assistant message")
	}
	q.stateMu.Lock()
	state = q.lastSessionState
	q.stateMu.Unlock()
	if state != SessionStateChangedStateRunning {
		t.Fatalf("tracked state = %v, want running from the host-only frame", state)
	}
}
