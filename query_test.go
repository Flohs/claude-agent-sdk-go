package claude

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// mockTransport is a test Transport that records calls and allows control over behavior.
type mockTransport struct {
	mu             sync.Mutex
	written        []string
	endInputCalled bool
	endInputTime   time.Time
	messages       chan map[string]any
	closed         bool
}

func newMockTransport() *mockTransport {
	return &mockTransport{
		messages: make(chan map[string]any, 100),
	}
}

func (m *mockTransport) Connect(ctx context.Context) error { return nil }

func (m *mockTransport) Write(data string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.written = append(m.written, data)
	return nil
}

func (m *mockTransport) ReadMessages(ctx context.Context) <-chan map[string]any {
	return m.messages
}

func (m *mockTransport) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	m.closed = true
	close(m.messages)
	return nil
}

// sendIfOpen queues msg unless Close has closed the channel, so a test can
// send while Close may be running without a send on a closed channel.
func (m *mockTransport) sendIfOpen(msg map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.closed {
		m.messages <- msg
	}
}

func (m *mockTransport) IsReady() bool { return true }

func (m *mockTransport) EndInput() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.endInputCalled = true
	m.endInputTime = time.Now()
	return nil
}

func (m *mockTransport) getEndInputCalled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.endInputCalled
}

func TestWaitForResultAndEndInput_NoMcpOrHooks(t *testing.T) {
	// Without MCP servers or hooks, EndInput should be called immediately.
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})

	q.waitForResultAndEndInput()

	if !mt.getEndInputCalled() {
		t.Fatal("expected EndInput to be called")
	}
}

func TestWaitForResultAndEndInput_WithMcpServers_WaitsForResult(t *testing.T) {
	// With MCP servers configured, EndInput should wait for firstResultCh.
	mt := newMockTransport()
	q := newQuery(queryConfig{
		transport: mt,
		mcpServers: map[string]*McpSdkServerConfig{
			"test-server": {
				Name: "test",
			},
		},
	})

	done := make(chan struct{})
	go func() {
		q.waitForResultAndEndInput()
		close(done)
	}()

	// EndInput should NOT have been called yet
	time.Sleep(50 * time.Millisecond)
	if mt.getEndInputCalled() {
		t.Fatal("EndInput should not be called before first result")
	}

	// Signal main-session result (empty origin).
	q.mainResultOnce.Do(func() { close(q.mainResultCh) })

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("waitForResultAndEndInput did not return after main-session result")
	}

	if !mt.getEndInputCalled() {
		t.Fatal("expected EndInput to be called after main-session result")
	}
}

func TestWaitForResultAndEndInput_WithHooks_WaitsForResult(t *testing.T) {
	// With hooks configured, EndInput should wait for firstResultCh.
	mt := newMockTransport()
	q := newQuery(queryConfig{
		transport: mt,
		hooks: map[HookEvent][]HookMatcher{
			HookEventPreToolUse: {
				{
					Matcher: "Bash",
					Hooks: []HookCallback{
						func(ctx context.Context, input HookInput, toolUseID string, hctx HookContext) (HookJSONOutput, error) {
							return nil, nil
						},
					},
				},
			},
		},
	})

	done := make(chan struct{})
	go func() {
		q.waitForResultAndEndInput()
		close(done)
	}()

	// EndInput should NOT have been called yet
	time.Sleep(50 * time.Millisecond)
	if mt.getEndInputCalled() {
		t.Fatal("EndInput should not be called before first result when hooks are configured")
	}

	// Signal main-session result (empty origin).
	q.mainResultOnce.Do(func() { close(q.mainResultCh) })

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("waitForResultAndEndInput did not return after main-session result")
	}

	if !mt.getEndInputCalled() {
		t.Fatal("expected EndInput to be called after main-session result")
	}
}

func TestWaitForResultAndEndInput_WithCanUseTool_WaitsForResult(t *testing.T) {
	// With a CanUseTool callback configured (and no hooks or MCP servers),
	// EndInput should wait for the main-session result, so stdin stays open
	// long enough for the CLI to send a can_use_tool control_request and
	// read back the SDK's control_response.
	mt := newMockTransport()
	q := newQuery(queryConfig{
		transport: mt,
		canUseTool: func(ctx context.Context, toolName string, input map[string]any, permCtx ToolPermissionContext) (PermissionResult, error) {
			return PermissionResultAllow{}, nil
		},
	})

	done := make(chan struct{})
	go func() {
		q.waitForResultAndEndInput()
		close(done)
	}()

	// EndInput should NOT have been called yet
	time.Sleep(50 * time.Millisecond)
	if mt.getEndInputCalled() {
		t.Fatal("EndInput should not be called before the main-session result when CanUseTool is configured")
	}

	// Signal main-session result (empty origin).
	q.mainResultOnce.Do(func() { close(q.mainResultCh) })

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("waitForResultAndEndInput did not return after main-session result")
	}

	if !mt.getEndInputCalled() {
		t.Fatal("expected EndInput to be called after main-session result")
	}
}

func TestWaitForResultAndEndInput_ContextCancellation(t *testing.T) {
	// When context is cancelled, EndInput should still be called.
	mt := newMockTransport()
	q := newQuery(queryConfig{
		transport: mt,
		mcpServers: map[string]*McpSdkServerConfig{
			"test-server": {
				Name: "test",
			},
		},
	})

	done := make(chan struct{})
	go func() {
		q.waitForResultAndEndInput()
		close(done)
	}()

	// Cancel the query context
	q.cancelFn()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("waitForResultAndEndInput did not return after context cancellation")
	}

	if !mt.getEndInputCalled() {
		t.Fatal("expected EndInput to be called after context cancellation")
	}
}

// TestWaitForResultAndEndInput_WaitsForIdleState verifies the Python SDK
// v0.2.160 (#1190, #1279) fix: once a CLI has ever sent a
// session_state_changed message, waitForResultAndEndInput must not call
// EndInput on the main-session result alone — it must also wait for the
// CLI to report state "idle", even if the last reported state before the
// result was "running" (e.g. a background task still finishing its own
// control-channel handshake).
func TestWaitForResultAndEndInput_WaitsForIdleState(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{
		transport: mt,
		mcpServers: map[string]*McpSdkServerConfig{
			"test-server": {Name: "test"},
		},
	})

	// CLI reports it's still running before the result arrives.
	q.trackSessionState(map[string]any{"state": "running"})

	done := make(chan struct{})
	go func() {
		q.waitForResultAndEndInput()
		close(done)
	}()

	// The main-session result arrives, but the CLI hasn't reported idle yet.
	q.mainResultOnce.Do(func() { close(q.mainResultCh) })

	time.Sleep(50 * time.Millisecond)
	if mt.getEndInputCalled() {
		t.Fatal("EndInput must not be called while the CLI still reports a non-idle session state")
	}

	// CLI finally reports idle.
	q.trackSessionState(map[string]any{"state": "idle"})

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("waitForResultAndEndInput did not return after the CLI reported idle")
	}

	if !mt.getEndInputCalled() {
		t.Fatal("expected EndInput to be called once the CLI reported idle")
	}
}

// TestWaitForResultAndEndInput_NoSessionStateChanged_ClosesImmediately
// verifies the fallback for CLIs older than TS SDK v0.3.280, which never
// send session_state_changed: EndInput must fire right on the main-session
// result, exactly as before this fix, rather than waiting for an idle
// signal that will never arrive.
func TestWaitForResultAndEndInput_NoSessionStateChanged_ClosesImmediately(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{
		transport: mt,
		mcpServers: map[string]*McpSdkServerConfig{
			"test-server": {Name: "test"},
		},
	})

	done := make(chan struct{})
	go func() {
		q.waitForResultAndEndInput()
		close(done)
	}()

	q.mainResultOnce.Do(func() { close(q.mainResultCh) })

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("waitForResultAndEndInput did not return after main-session result")
	}

	if !mt.getEndInputCalled() {
		t.Fatal("expected EndInput to be called after main-session result when the CLI never reports session state")
	}
}

// TestWaitForResultAndEndInput_IdleWaitBounded verifies the idle wait is
// bounded by streamCloseTimeout: a CLI that reports a non-idle state and
// then goes silent (never reports idle, and never sends another state
// update) must not hang waitForResultAndEndInput forever.
func TestWaitForResultAndEndInput_IdleWaitBounded(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{
		transport: mt,
		mcpServers: map[string]*McpSdkServerConfig{
			"test-server": {Name: "test"},
		},
	})
	q.streamCloseTimeout = 0.05 // 50ms, instead of the 60s default

	q.trackSessionState(map[string]any{"state": "running"})

	done := make(chan struct{})
	go func() {
		q.waitForResultAndEndInput()
		close(done)
	}()

	q.mainResultOnce.Do(func() { close(q.mainResultCh) })

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("waitForResultAndEndInput did not return once streamCloseTimeout elapsed")
	}

	if !mt.getEndInputCalled() {
		t.Fatal("expected EndInput to be called once the idle wait timed out")
	}
}

func TestStreamInput_UsesWaitForResultAndEndInput(t *testing.T) {
	// Verify streamInput still works correctly with the refactored method.
	mt := newMockTransport()
	q := newQuery(queryConfig{
		transport: mt,
		mcpServers: map[string]*McpSdkServerConfig{
			"test-server": {
				Name: "test",
			},
		},
	})

	inputCh := make(chan map[string]any, 1)
	inputCh <- map[string]any{"type": "user", "message": "hello"}
	close(inputCh)

	done := make(chan struct{})
	go func() {
		q.streamInput(inputCh)
		close(done)
	}()

	// Should be waiting for first result
	time.Sleep(50 * time.Millisecond)
	if mt.getEndInputCalled() {
		t.Fatal("streamInput should wait for first result before calling EndInput")
	}

	// Signal main-session result (empty origin).
	q.mainResultOnce.Do(func() { close(q.mainResultCh) })

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("streamInput did not complete after main-session result")
	}

	if !mt.getEndInputCalled() {
		t.Fatal("expected EndInput to be called")
	}

	// Verify the message was written
	mt.mu.Lock()
	defer mt.mu.Unlock()
	if len(mt.written) == 0 {
		t.Fatal("expected at least one message to be written")
	}
}

func TestStreamInput_NothingWritten_EndsInputImmediately(t *testing.T) {
	// When inputCh is closed without any message ever being written, no
	// result will ever arrive to release waitForResultAndEndInput's wait —
	// streamInput must end input immediately instead of blocking for the
	// full streamCloseTimeout. MCP servers are configured here so a real
	// result-wait would normally apply if anything had been written.
	mt := newMockTransport()
	q := newQuery(queryConfig{
		transport: mt,
		mcpServers: map[string]*McpSdkServerConfig{
			"test-server": {Name: "test"},
		},
	})
	// Sanity check: streamCloseTimeout is much longer than the deadline
	// used below, so a pass here can't be explained by a naturally short
	// timeout.
	if q.streamCloseTimeout < 1 {
		t.Fatalf("expected a streamCloseTimeout of at least 1s, got %v", q.streamCloseTimeout)
	}

	inputCh := make(chan map[string]any)
	close(inputCh)

	done := make(chan struct{})
	go func() {
		q.streamInput(inputCh)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("streamInput did not return promptly when nothing was written")
	}

	if !mt.getEndInputCalled() {
		t.Fatal("expected EndInput to be called")
	}

	mt.mu.Lock()
	wroteAnything := len(mt.written) > 0
	mt.mu.Unlock()
	if wroteAnything {
		t.Fatal("expected no messages to have been written")
	}
}

func TestWaitForResultAndEndInput_BackgroundAgentResultDoesNotTriggerEndInput(t *testing.T) {
	// A result with non-empty origin (background agent) must not unblock
	// waitForResultAndEndInput — only the main-session result (empty origin) should.
	mt := newMockTransport()
	q := newQuery(queryConfig{
		transport: mt,
		mcpServers: map[string]*McpSdkServerConfig{
			"test-server": {Name: "test"},
		},
	})

	done := make(chan struct{})
	go func() {
		q.waitForResultAndEndInput()
		close(done)
	}()

	// Signal that a background-agent result arrived (non-empty origin).
	// firstResultCh closes, but mainResultCh must stay open.
	q.firstResultOnce.Do(func() { close(q.firstResultCh) })

	// waitForResultAndEndInput must still be blocked.
	time.Sleep(50 * time.Millisecond)
	select {
	case <-done:
		t.Fatal("waitForResultAndEndInput returned after background-agent result; should still be waiting")
	default:
	}
	if mt.getEndInputCalled() {
		t.Fatal("EndInput must not be called on background-agent result")
	}

	// Now signal the main-session result.
	q.mainResultOnce.Do(func() { close(q.mainResultCh) })

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("waitForResultAndEndInput did not return after main-session result")
	}
	if !mt.getEndInputCalled() {
		t.Fatal("expected EndInput to be called after main-session result")
	}
}

// mainResultChClosed reports whether q.mainResultCh has been closed, without blocking.
func mainResultChClosed(q *query) bool {
	select {
	case <-q.mainResultCh:
		return true
	default:
		return false
	}
}

// TestReadMessages_InFlightTaskDelaysMainResultClose drains a background
// task lifecycle (task_started for a deferring task_type, then
// task_notification) through readMessages and verifies mainResultCh only
// closes on the main-session result that arrives once the task is no longer
// in flight — reproducing the fix for Python SDK #1088/#1103 (a background
// task still needing stdin for hook/SDK-MCP control responses past the
// first result frame).
func TestReadMessages_InFlightTaskDelaysMainResultClose(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	out := q.receiveMessages()
	drain := func(n int) {
		for i := 0; i < n; i++ {
			select {
			case <-out:
			case <-time.After(time.Second):
				t.Fatalf("timed out draining message %d/%d", i+1, n)
			}
		}
	}

	mt.messages <- map[string]any{
		"type": "system", "subtype": "task_started",
		"task_id": "t1", "task_type": "local_agent",
	}
	mt.messages <- map[string]any{"type": "result", "subtype": "success"}
	drain(2)

	time.Sleep(50 * time.Millisecond)
	if mainResultChClosed(q) {
		t.Fatal("mainResultCh must not close while task t1 is in flight")
	}

	mt.messages <- map[string]any{
		"type": "system", "subtype": "task_notification",
		"task_id": "t1", "status": "completed",
	}
	mt.messages <- map[string]any{"type": "result", "subtype": "success"}
	drain(2)

	deadline := time.After(time.Second)
	for !mainResultChClosed(q) {
		select {
		case <-deadline:
			t.Fatal("mainResultCh did not close after task t1 completed and a follow-up main-session result arrived")
		case <-time.After(time.Millisecond):
		}
	}
}

// TestReadMessages_InFlightTaskViaTaskUpdatedDelaysMainResultClose is the
// same as TestReadMessages_InFlightTaskDelaysMainResultClose, but clears the
// in-flight task via a terminal task_updated patch instead of
// task_notification (background tasks may reach a terminal state via either
// message).
func TestReadMessages_InFlightTaskViaTaskUpdatedDelaysMainResultClose(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	out := q.receiveMessages()
	drain := func(n int) {
		for i := 0; i < n; i++ {
			select {
			case <-out:
			case <-time.After(time.Second):
				t.Fatalf("timed out draining message %d/%d", i+1, n)
			}
		}
	}

	mt.messages <- map[string]any{
		"type": "system", "subtype": "task_started",
		"task_id": "t1", "task_type": "local_workflow",
	}
	mt.messages <- map[string]any{"type": "result", "subtype": "success"}
	drain(2)

	time.Sleep(50 * time.Millisecond)
	if mainResultChClosed(q) {
		t.Fatal("mainResultCh must not close while task t1 is in flight")
	}

	mt.messages <- map[string]any{
		"type": "system", "subtype": "task_updated",
		"task_id": "t1", "patch": map[string]any{"status": "completed"},
	}
	mt.messages <- map[string]any{"type": "result", "subtype": "success"}
	drain(2)

	deadline := time.After(time.Second)
	for !mainResultChClosed(q) {
		select {
		case <-deadline:
			t.Fatal("mainResultCh did not close after task t1 completed and a follow-up main-session result arrived")
		case <-time.After(time.Millisecond):
		}
	}
}

// TestReadMessages_CommandsChangedReplacesLatestCommands drives a
// commands_changed system message (the CLI's fire-and-forget push of the
// full slash-command list after a mid-session change, e.g. skills
// discovered dynamically as the agent works in a subdirectory) through
// readMessages and verifies q.slashCommands() then returns the pushed list
// instead of falling back to the initialize response's own "commands"
// field. A subsequent malformed push (missing "commands") is ignored rather
// than clearing the cache, mirroring the TypeScript client's
// Array.isArray(e.commands) guard. Port of TypeScript SDK v0.3.277
// (SDKCommandsChangedMessage). ([#725])
func TestReadMessages_CommandsChangedReplacesLatestCommands(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})
	q.initializationResult = map[string]any{
		"commands": []any{
			map[string]any{"name": "old-command", "description": "stale"},
		},
	}
	q.start()
	out := q.receiveMessages()
	// mockTransport.ReadMessages doesn't respect context cancellation (unlike
	// autoRespondTransport), so q.close() would deadlock here; following the
	// other plain-mockTransport readMessages tests above, the query is left
	// running and cleaned up by process exit.

	// Before any push, slashCommands falls back to the initialize response.
	commands, err := q.slashCommands()
	if err != nil {
		t.Fatalf("slashCommands failed: %v", err)
	}
	if len(commands) != 1 || commands[0].Name != "old-command" {
		t.Fatalf("commands = %+v, want [old-command]", commands)
	}

	mt.messages <- map[string]any{
		"type": "system", "subtype": "commands_changed",
		"commands": []any{
			map[string]any{"name": "new-command", "description": "fresh", "builtin": true},
		},
	}
	select {
	case <-out:
	case <-time.After(time.Second):
		t.Fatal("timed out draining commands_changed message")
	}

	commands, err = q.slashCommands()
	if err != nil {
		t.Fatalf("slashCommands failed: %v", err)
	}
	if len(commands) != 1 || commands[0].Name != "new-command" || !commands[0].Builtin {
		t.Fatalf("commands = %+v, want a single builtin new-command", commands)
	}

	// A malformed push (no "commands" field) must not clear the cache.
	mt.messages <- map[string]any{"type": "system", "subtype": "commands_changed"}
	select {
	case <-out:
	case <-time.After(time.Second):
		t.Fatal("timed out draining malformed commands_changed message")
	}

	commands, err = q.slashCommands()
	if err != nil {
		t.Fatalf("slashCommands failed: %v", err)
	}
	if len(commands) != 1 || commands[0].Name != "new-command" {
		t.Fatalf("commands after malformed push = %+v, want cache unchanged at [new-command]", commands)
	}
}

// autoRespondTransport extends mockTransport to automatically respond to control requests.
// It overrides ReadMessages to respect context cancellation, so query.close() doesn't deadlock.
type autoRespondTransport struct {
	mockTransport
}

func newAutoRespondTransport() *autoRespondTransport {
	return &autoRespondTransport{
		mockTransport: mockTransport{
			messages: make(chan map[string]any, 100),
		},
	}
}

func (a *autoRespondTransport) Write(data string) error {
	a.mu.Lock()
	a.written = append(a.written, data)
	a.mu.Unlock()

	// Auto-respond to control requests
	var msg map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &msg); err == nil {
		if msg["type"] == "control_request" {
			reqID, _ := msg["request_id"].(string)
			go func() {
				a.messages <- map[string]any{
					"type": "control_response",
					"response": map[string]any{
						"subtype":    "success",
						"request_id": reqID,
						"response":   map[string]any{},
					},
				}
			}()
		}
	}
	return nil
}

func (a *autoRespondTransport) ReadMessages(ctx context.Context) <-chan map[string]any {
	out := make(chan map[string]any, 100)
	go func() {
		defer close(out)
		for {
			select {
			case msg, ok := <-a.messages:
				if !ok {
					return
				}
				out <- msg
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

// TestQueryFramePeel_TranscriptMirror drives a fake transport that emits
// interleaved transcript_mirror and regular messages. The test verifies:
//   - mirror frames land in the attached SessionStore,
//   - mirror frames are NEVER yielded through receiveMessages to the caller,
//   - a result message unblocks receiveMessages as usual.
func TestQueryFramePeel_TranscriptMirror(t *testing.T) {
	mt := newMockTransport()
	store := NewInMemorySessionStore()

	projectsDir := filepath.Join(t.TempDir(), "projects")
	sessionID := "deadbeef-dead-beef-dead-beefdeadbeef"
	mirrorPath := filepath.Join(projectsDir, "my-project", sessionID+".jsonl")

	q := newQuery(queryConfig{
		transport:    mt,
		sessionStore: store,
		projectsDir:  projectsDir,
	})
	q.start()

	// Emit: regular user msg, transcript_mirror (should be peeled),
	// regular assistant msg, another transcript_mirror, result.
	frames := []map[string]any{
		{"type": "user", "uuid": "u1"},
		{
			"type":     "transcript_mirror",
			"filePath": mirrorPath,
			"entries":  []any{map[string]any{"uuid": "e1"}, map[string]any{"uuid": "e2"}},
		},
		{"type": "assistant", "uuid": "a1"},
		{
			"type":     "transcript_mirror",
			"filePath": mirrorPath,
			"entries":  []any{map[string]any{"uuid": "e3"}},
		},
		{"type": "result", "subtype": "success"},
	}
	go func() {
		for _, f := range frames {
			mt.messages <- f
		}
	}()

	// Receive messages through the query's receive channel. Collect types
	// observed; transcript_mirror must not appear.
	out := q.receiveMessages()
	var observed []string
	timeout := time.After(2 * time.Second)
collectLoop:
	for {
		select {
		case msg, ok := <-out:
			if !ok {
				break collectLoop
			}
			t, _ := msg["type"].(string)
			observed = append(observed, t)
			if t == "result" {
				break collectLoop
			}
		case <-timeout:
			t.Fatalf("timed out waiting for messages; observed so far: %v", observed)
		}
	}

	for _, obs := range observed {
		if obs == "transcript_mirror" {
			t.Fatalf("caller observed transcript_mirror frame (should be peeled): %v", observed)
		}
	}
	want := []string{"user", "assistant", "result"}
	if !stringSlicesEqual(observed, want) {
		t.Fatalf("observed = %v, want %v", observed, want)
	}

	// The store must have received all 3 entries in order.
	key := SessionKey{
		ProjectKey: "my-project",
		SessionID:  sessionID,
	}
	entries, err := store.Load(context.Background(), key)
	if err != nil {
		t.Fatalf("store.Load: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries in store, got %d: %+v", len(entries), entries)
	}
	for i, want := range []string{"e1", "e2", "e3"} {
		if entries[i]["uuid"] != want {
			t.Errorf("entries[%d].uuid = %v, want %s", i, entries[i]["uuid"], want)
		}
	}

	// Close the transport so readMessages exits; then close the query.
	_ = mt.Close()
	_ = q.close()
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestInitialize_ExcludeDynamicSections(t *testing.T) {
	t.Run("sends excludeDynamicSections when true", func(t *testing.T) {
		mt := newAutoRespondTransport()
		q := newQuery(queryConfig{
			transport:              mt,
			excludeDynamicSections: true,
		})

		q.start()
		_, err := q.initialize()
		if err != nil {
			t.Fatalf("initialize failed: %v", err)
		}

		// Copy written data before close (close acquires mu)
		mt.mu.Lock()
		written := make([]string, len(mt.written))
		copy(written, mt.written)
		mt.mu.Unlock()

		_ = q.close()

		found := false
		for _, w := range written {
			var msg map[string]any
			if err := json.Unmarshal([]byte(strings.TrimSpace(w)), &msg); err != nil {
				continue
			}
			req, _ := msg["request"].(map[string]any)
			if req != nil && req["subtype"] == "initialize" {
				if val, ok := req["excludeDynamicSections"]; ok && val == true {
					found = true
				}
			}
		}
		if !found {
			t.Error("initialize request should contain excludeDynamicSections: true")
		}
	})

	t.Run("omits excludeDynamicSections when false", func(t *testing.T) {
		mt := newAutoRespondTransport()
		q := newQuery(queryConfig{
			transport:              mt,
			excludeDynamicSections: false,
		})

		q.start()
		_, err := q.initialize()
		if err != nil {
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
			req, _ := msg["request"].(map[string]any)
			if req != nil && req["subtype"] == "initialize" {
				if _, ok := req["excludeDynamicSections"]; ok {
					t.Error("initialize request should not contain excludeDynamicSections when false")
				}
			}
		}
	})
}

func TestInitialize_SystemPromptSnapshot(t *testing.T) {
	t.Run("sends systemPromptSnapshot when true", func(t *testing.T) {
		mt := newAutoRespondTransport()
		q := newQuery(queryConfig{
			transport:            mt,
			systemPromptSnapshot: true,
		})

		q.start()
		_, err := q.initialize()
		if err != nil {
			t.Fatalf("initialize failed: %v", err)
		}

		// Copy written data before close (close acquires mu)
		mt.mu.Lock()
		written := make([]string, len(mt.written))
		copy(written, mt.written)
		mt.mu.Unlock()

		_ = q.close()

		found := false
		for _, w := range written {
			var msg map[string]any
			if err := json.Unmarshal([]byte(strings.TrimSpace(w)), &msg); err != nil {
				continue
			}
			req, _ := msg["request"].(map[string]any)
			if req != nil && req["subtype"] == "initialize" {
				if val, ok := req["systemPromptSnapshot"]; ok && val == true {
					found = true
				}
			}
		}
		if !found {
			t.Error("initialize request should contain systemPromptSnapshot: true")
		}
	})

	t.Run("omits systemPromptSnapshot when false", func(t *testing.T) {
		mt := newAutoRespondTransport()
		q := newQuery(queryConfig{
			transport:            mt,
			systemPromptSnapshot: false,
		})

		q.start()
		_, err := q.initialize()
		if err != nil {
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
			req, _ := msg["request"].(map[string]any)
			if req != nil && req["subtype"] == "initialize" {
				if _, ok := req["systemPromptSnapshot"]; ok {
					t.Error("initialize request should not contain systemPromptSnapshot when false")
				}
			}
		}
	})
}

func TestInitialize_SdkMcpServerManifests(t *testing.T) {
	t.Run("includes manifests for registered SDK MCP servers", func(t *testing.T) {
		mt := newAutoRespondTransport()
		server := NewSdkMcpServer("calculator", "1.0.0", []SdkMcpTool{
			{
				Name:        "add",
				Description: "Adds two numbers",
				InputSchema: map[string]any{"type": "object"},
				Handler: func(ctx context.Context, args map[string]any) (map[string]any, error) {
					return nil, nil
				},
			},
		})
		q := newQuery(queryConfig{
			transport:  mt,
			mcpServers: map[string]*McpSdkServerConfig{"calculator": server},
		})

		q.start()
		_, err := q.initialize()
		if err != nil {
			t.Fatalf("initialize failed: %v", err)
		}

		mt.mu.Lock()
		written := make([]string, len(mt.written))
		copy(written, mt.written)
		mt.mu.Unlock()

		_ = q.close()

		var manifests map[string]any
		for _, w := range written {
			var msg map[string]any
			if err := json.Unmarshal([]byte(strings.TrimSpace(w)), &msg); err != nil {
				continue
			}
			req, _ := msg["request"].(map[string]any)
			if req != nil && req["subtype"] == "initialize" {
				manifests, _ = req["sdkMcpServerManifests"].(map[string]any)
			}
		}
		if manifests == nil {
			t.Fatal("initialize request should contain sdkMcpServerManifests")
		}
		entry, ok := manifests["calculator"].(map[string]any)
		if !ok {
			t.Fatal("sdkMcpServerManifests should contain an entry for 'calculator'")
		}
		initResult, ok := entry["initializeResult"].(map[string]any)
		if !ok {
			t.Fatal("manifest entry should contain initializeResult")
		}
		serverInfo, _ := initResult["serverInfo"].(map[string]any)
		if serverInfo == nil || serverInfo["name"] != "calculator" {
			t.Errorf("initializeResult.serverInfo.name = %v, want %q", serverInfo, "calculator")
		}
		toolsResult, ok := entry["toolsListResult"].(map[string]any)
		if !ok {
			t.Fatal("manifest entry should contain toolsListResult")
		}
		tools, _ := toolsResult["tools"].([]any)
		if len(tools) != 1 {
			t.Errorf("toolsListResult.tools has %d entries, want 1", len(tools))
		}
	})

	t.Run("omits sdkMcpServerManifests when no SDK servers are registered", func(t *testing.T) {
		mt := newAutoRespondTransport()
		q := newQuery(queryConfig{transport: mt})

		q.start()
		_, err := q.initialize()
		if err != nil {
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
			req, _ := msg["request"].(map[string]any)
			if req != nil && req["subtype"] == "initialize" {
				if _, ok := req["sdkMcpServerManifests"]; ok {
					t.Error("initialize request should not contain sdkMcpServerManifests when no SDK servers are registered")
				}
			}
		}
	})
}

func TestInitialize_SdkMcpServerToolPolicies(t *testing.T) {
	initRequest := func(t *testing.T, servers map[string]*McpSdkServerConfig) map[string]any {
		t.Helper()
		mt := newAutoRespondTransport()
		q := newQuery(queryConfig{transport: mt, mcpServers: servers})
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

	t.Run("sends sdkMcpServers and sdkMcpServerConfigs tools", func(t *testing.T) {
		server := NewSdkMcpServer("calc", "1.0.0", nil)
		server.Tools = []McpServerToolPolicy{
			{Name: "add", PermissionPolicy: McpToolPolicyAlwaysAsk},
			{Name: "drop", PermissionPolicy: McpToolPolicyAlwaysDeny},
		}
		req := initRequest(t, map[string]*McpSdkServerConfig{"calc": server})

		names, _ := req["sdkMcpServers"].([]any)
		if len(names) != 1 || names[0] != "calc" {
			t.Fatalf("sdkMcpServers = %v, want [calc]", names)
		}
		configs, _ := req["sdkMcpServerConfigs"].(map[string]any)
		entry, _ := configs["calc"].(map[string]any)
		tools, _ := entry["tools"].([]any)
		if len(tools) != 2 {
			t.Fatalf("tools = %v, want 2 entries", tools)
		}
		first, _ := tools[0].(map[string]any)
		if first["name"] != "add" || first["permission_policy"] != "always_ask" {
			t.Errorf("tools[0] = %v", first)
		}
	})

	t.Run("sends connectorId in sdkMcpServerConfigs", func(t *testing.T) {
		server := NewSdkMcpServer("calc", "1.0.0", nil)
		server.ConnectorID = "conn-123"
		req := initRequest(t, map[string]*McpSdkServerConfig{"calc": server})
		configs, _ := req["sdkMcpServerConfigs"].(map[string]any)
		entry, _ := configs["calc"].(map[string]any)
		if entry["connectorId"] != "conn-123" {
			t.Errorf("connectorId = %v, want conn-123", entry["connectorId"])
		}
		if _, ok := entry["tools"]; ok {
			t.Error("tools should be omitted")
		}
	})

	t.Run("omits both fields when no server declares a policy", func(t *testing.T) {
		req := initRequest(t, map[string]*McpSdkServerConfig{"calc": NewSdkMcpServer("calc", "1.0.0", nil)})
		if _, ok := req["sdkMcpServers"]; ok {
			t.Error("sdkMcpServers should be omitted")
		}
		if _, ok := req["sdkMcpServerConfigs"]; ok {
			t.Error("sdkMcpServerConfigs should be omitted")
		}
	})
}

func TestInitialize_ForwardSubagentText(t *testing.T) {
	t.Run("sends forwardSubagentText when true", func(t *testing.T) {
		mt := newAutoRespondTransport()
		q := newQuery(queryConfig{
			transport:           mt,
			forwardSubagentText: true,
		})

		q.start()
		_, err := q.initialize()
		if err != nil {
			t.Fatalf("initialize failed: %v", err)
		}

		// Copy written data before close (close acquires mu)
		mt.mu.Lock()
		written := make([]string, len(mt.written))
		copy(written, mt.written)
		mt.mu.Unlock()

		_ = q.close()

		found := false
		for _, w := range written {
			var msg map[string]any
			if err := json.Unmarshal([]byte(strings.TrimSpace(w)), &msg); err != nil {
				continue
			}
			req, _ := msg["request"].(map[string]any)
			if req != nil && req["subtype"] == "initialize" {
				if val, ok := req["forwardSubagentText"]; ok && val == true {
					found = true
				}
			}
		}
		if !found {
			t.Error("initialize request should contain forwardSubagentText: true")
		}
	})

	t.Run("omits forwardSubagentText when false", func(t *testing.T) {
		mt := newAutoRespondTransport()
		q := newQuery(queryConfig{
			transport:           mt,
			forwardSubagentText: false,
		})

		q.start()
		_, err := q.initialize()
		if err != nil {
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
			req, _ := msg["request"].(map[string]any)
			if req != nil && req["subtype"] == "initialize" {
				if _, ok := req["forwardSubagentText"]; ok {
					t.Error("initialize request should not contain forwardSubagentText when false")
				}
			}
		}
	})
}

func TestInitialize_PluginDelivery(t *testing.T) {
	testPlugins := []SdkPluginConfig{
		{Type: "local", Path: "/plugins/one"},
		{Type: "local", Path: "/plugins/two", SkipMcpDiscovery: true},
	}

	t.Run("sends plugins when delivery is initialize and plugins are set", func(t *testing.T) {
		mt := newAutoRespondTransport()
		q := newQuery(queryConfig{
			transport:      mt,
			pluginDelivery: "initialize",
			plugins:        testPlugins,
		})

		q.start()
		_, err := q.initialize()
		if err != nil {
			t.Fatalf("initialize failed: %v", err)
		}

		mt.mu.Lock()
		written := make([]string, len(mt.written))
		copy(written, mt.written)
		mt.mu.Unlock()

		_ = q.close()

		found := false
		for _, w := range written {
			var msg map[string]any
			if err := json.Unmarshal([]byte(strings.TrimSpace(w)), &msg); err != nil {
				continue
			}
			req, _ := msg["request"].(map[string]any)
			if req != nil && req["subtype"] == "initialize" {
				plugins, ok := req["plugins"].([]any)
				if ok && len(plugins) == 2 {
					found = true
				}
			}
		}
		if !found {
			t.Error("initialize request should contain plugins when pluginDelivery is 'initialize'")
		}
	})

	t.Run("omits plugins when delivery is argv (default)", func(t *testing.T) {
		mt := newAutoRespondTransport()
		q := newQuery(queryConfig{
			transport: mt,
			plugins:   testPlugins,
		})

		q.start()
		_, err := q.initialize()
		if err != nil {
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
			req, _ := msg["request"].(map[string]any)
			if req != nil && req["subtype"] == "initialize" {
				if _, ok := req["plugins"]; ok {
					t.Error("initialize request should not contain plugins when pluginDelivery is 'argv' (default)")
				}
			}
		}
	})

	t.Run("omits plugins when delivery is initialize but no plugins are configured", func(t *testing.T) {
		mt := newAutoRespondTransport()
		q := newQuery(queryConfig{
			transport:      mt,
			pluginDelivery: "initialize",
		})

		q.start()
		_, err := q.initialize()
		if err != nil {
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
			req, _ := msg["request"].(map[string]any)
			if req != nil && req["subtype"] == "initialize" {
				if _, ok := req["plugins"]; ok {
					t.Error("initialize request should not contain plugins when none are configured")
				}
			}
		}
	})
}

// ---------------------------------------------------------------------------
// ProcessError / ResultError construction on subprocess exit (#204 follow-up
// for #174, refined by #602). query.readMessages must:
//   - build a *ResultError carrying the payload when the most recently
//     delivered result had is_error:true (#602: enriches what #204
//     originally suppressed outright, since a ResultError is no longer a
//     redundant "exit code 1" alongside the already-delivered ResultMessage
//     but carries information a caller watching only the errors channel
//     would otherwise never see);
//   - build a plain *ProcessError when no is_error result was ever
//     delivered;
//   - build nothing (nil) when an earlier is_error result was since
//     superseded by a non-error one, i.e. the run actually recovered and a
//     later exit error is unrelated to it (the original #204 case).
// ---------------------------------------------------------------------------

func TestReadMessages_ResultErrorBuiltAfterIsErrorResult(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()

	frames := []map[string]any{
		// is_error result is the last thing the CLI reported.
		{
			"type":       "result",
			"subtype":    "error_max_turns",
			"is_error":   true,
			"session_id": "s-123",
			"errors":     []any{"Max turns (5) reached"},
		},
		// Exit-error frame that follows must be replaced with a *ResultError.
		{"type": "error", "error": "exit 1", "exit_code": 1},
	}
	go func() {
		for _, f := range frames {
			mt.messages <- f
		}
		_ = mt.Close()
	}()

	// Drain the message channel until it closes.
	out := q.receiveMessages()
	timeout := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-out:
			if !ok {
				goto done
			}
		case <-timeout:
			t.Fatal("timed out waiting for message channel to close")
		}
	}
done:

	resErr, ok := q.processError.(*ResultError)
	if !ok {
		t.Fatalf("processError should be *ResultError, got %T (%v)", q.processError, q.processError)
	}
	if resErr.Subtype != "error_max_turns" {
		t.Errorf("Subtype = %q, want %q", resErr.Subtype, "error_max_turns")
	}
	if len(resErr.Errors) != 1 || resErr.Errors[0] != "Max turns (5) reached" {
		t.Errorf("Errors = %v, want [%q]", resErr.Errors, "Max turns (5) reached")
	}
	if resErr.SessionID != "s-123" {
		t.Errorf("SessionID = %q, want %q", resErr.SessionID, "s-123")
	}
	if resErr.ExitCode == nil || *resErr.ExitCode != 1 {
		t.Errorf("ExitCode = %v, want 1", resErr.ExitCode)
	}
	if !strings.Contains(resErr.Error(), "Max turns (5) reached") {
		t.Errorf("Error() = %q, want it to include the errors text", resErr.Error())
	}
	if resErr.Data == nil {
		t.Error("Data should hold the raw result payload")
	}
	_ = q.close()
}

func TestReadMessages_ProcessErrorSuppressedAfterRecoveredIsErrorResult(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()

	frames := []map[string]any{
		// An earlier is_error result...
		{"type": "result", "subtype": "error", "is_error": true, "session_id": "s"},
		// ...superseded by a later successful one: the run recovered.
		{"type": "result", "subtype": "success", "is_error": false, "session_id": "s"},
		// A subsequent exit error is unrelated to the earlier is_error result
		// and must not be turned into a stale ResultError.
		{"type": "error", "error": "exit 1"},
	}
	go func() {
		for _, f := range frames {
			mt.messages <- f
		}
		_ = mt.Close()
	}()

	out := q.receiveMessages()
	timeout := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-out:
			if !ok {
				goto done
			}
		case <-timeout:
			t.Fatal("timed out waiting for message channel to close")
		}
	}
done:

	if q.processError != nil {
		t.Errorf("processError should be suppressed after a recovered is_error result, got: %v", q.processError)
	}
	_ = q.close()
}

// TestPendingControlRequest_FailsFastWithActionableTextOnStartupError mirrors
// the Python SDK's test_pending_initialize_gets_result_error_text (commit
// be2d0df, anthropics/claude-agent-sdk-python#1198): an error result
// (e.g. a resume refused by --resume-drops-turn) followed by the subprocess
// exiting must resolve a still-pending initialize() immediately with the
// CLI's actionable error text, not leave it to time out.
func TestPendingControlRequest_FailsFastWithActionableTextOnStartupError(t *testing.T) {
	mt := newMockTransport()
	// Small but non-zero initTimeout: long enough that a passing test can't
	// accidentally pass via the timeout path, short enough to fail fast if
	// the fix regresses.
	q := newQuery(queryConfig{transport: mt, initTimeout: 5})
	q.start()
	defer func() { _ = q.close() }()

	// Drain messageCh concurrently so readMessages's forwarding send never
	// blocks (nothing else in this test consumes it).
	out := q.receiveMessages()
	go func() {
		for range out {
		}
	}()

	type initResult struct {
		err error
	}
	resultCh := make(chan initResult, 1)
	go func() {
		_, err := q.initialize()
		resultCh <- initResult{err: err}
	}()

	// Give initialize() time to register its pending control request before
	// the frames arrive.
	time.Sleep(20 * time.Millisecond)

	mt.messages <- map[string]any{
		"type":       "result",
		"subtype":    "error_during_execution",
		"is_error":   true,
		"session_id": "s",
		"errors":     []any{"Resume rejected by --resume-drops-turn: nope"},
	}
	mt.messages <- map[string]any{"type": "error", "error": "exec failed: exit status 1"}
	_ = mt.Close()

	select {
	case r := <-resultCh:
		if r.err == nil {
			t.Fatal("expected initialize() to fail, got nil error")
		}
		if strings.Contains(r.err.Error(), "control request timeout") {
			t.Errorf("initialize() timed out instead of failing fast: %v", r.err)
		}
		wantSubstr := "Resume rejected by --resume-drops-turn: nope"
		if !strings.Contains(r.err.Error(), wantSubstr) {
			t.Errorf("initialize() error = %q, want it to contain %q", r.err.Error(), wantSubstr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("initialize() did not return within 2s; pending control request was not resolved")
	}
}

func TestReadMessages_ProcessErrorSurfacedWhenNoIsErrorResult(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()

	frames := []map[string]any{
		// A normal (non-error) result first.
		{"type": "result", "subtype": "success", "is_error": false, "session_id": "s"},
		// Then the subprocess exits with an error frame: no prior is_error,
		// so processError must capture it.
		{"type": "error", "error": "exec failed: signal: killed"},
	}
	go func() {
		for _, f := range frames {
			mt.messages <- f
		}
		_ = mt.Close()
	}()

	out := q.receiveMessages()
	timeout := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-out:
			if !ok {
				goto done
			}
		case <-timeout:
			t.Fatal("timed out waiting for message channel to close")
		}
	}
done:

	if q.processError == nil {
		t.Fatal("processError should be set when no is_error result preceded the exit error")
	}
	if !strings.Contains(q.processError.Error(), "exec failed") {
		t.Errorf("processError.Error() = %q, want it to include 'exec failed'", q.processError.Error())
	}
	if _, ok := q.processError.(*ProcessError); !ok {
		t.Errorf("processError should be *ProcessError, got %T", q.processError)
	}
	_ = q.close()
}

// ---------------------------------------------------------------------------
// parsePermissionUpdate coverage (#204 follow-up for #176): exercise each
// PermissionUpdateType branch so the typed parsing path stays correct.
// ---------------------------------------------------------------------------

func TestParsePermissionUpdate_AddRules(t *testing.T) {
	in := map[string]any{
		"type":     "addRules",
		"behavior": "allow",
		"rules": []any{
			map[string]any{"toolName": "Bash", "ruleContent": "ls *"},
			map[string]any{"toolName": "Read"},
		},
		"destination": "session",
	}
	p := parsePermissionUpdate(in)
	if p.Type != PermissionUpdateAddRules {
		t.Errorf("Type = %q", p.Type)
	}
	if p.Behavior != "allow" {
		t.Errorf("Behavior = %q", p.Behavior)
	}
	if p.Destination != PermissionUpdateDestSession {
		t.Errorf("Destination = %q", p.Destination)
	}
	if len(p.Rules) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(p.Rules))
	}
	if p.Rules[0].ToolName != "Bash" || p.Rules[0].RuleContent != "ls *" {
		t.Errorf("Rules[0] = %+v", p.Rules[0])
	}
	if p.Rules[1].ToolName != "Read" || p.Rules[1].RuleContent != "" {
		t.Errorf("Rules[1] = %+v", p.Rules[1])
	}
}

func TestParsePermissionUpdate_SetMode(t *testing.T) {
	in := map[string]any{
		"type": "setMode",
		"mode": "acceptEdits",
	}
	p := parsePermissionUpdate(in)
	if p.Type != PermissionUpdateSetMode {
		t.Errorf("Type = %q", p.Type)
	}
	if p.Mode != PermissionMode("acceptEdits") {
		t.Errorf("Mode = %q", p.Mode)
	}
}

func TestParsePermissionUpdate_AddDirectories(t *testing.T) {
	in := map[string]any{
		"type":        "addDirectories",
		"directories": []any{"/a", "/b", "/c"},
	}
	p := parsePermissionUpdate(in)
	if p.Type != PermissionUpdateAddDirectories {
		t.Errorf("Type = %q", p.Type)
	}
	if len(p.Directories) != 3 || p.Directories[0] != "/a" || p.Directories[2] != "/c" {
		t.Errorf("Directories = %v", p.Directories)
	}
}

func TestParsePermissionUpdate_IgnoresNonStringDirectoryEntries(t *testing.T) {
	// Defensive: directories array could contain mixed types under a buggy CLI.
	in := map[string]any{
		"type":        "addDirectories",
		"directories": []any{"/a", 42, "/c"},
	}
	p := parsePermissionUpdate(in)
	if len(p.Directories) != 2 {
		t.Errorf("expected 2 valid string directories, got %v", p.Directories)
	}
}

func TestParsePermissionUpdate_IgnoresNonMapRuleEntries(t *testing.T) {
	in := map[string]any{
		"type": "addRules",
		"rules": []any{
			map[string]any{"toolName": "Bash"},
			"not-a-map", // should be skipped without panic.
		},
	}
	p := parsePermissionUpdate(in)
	if len(p.Rules) != 1 {
		t.Errorf("expected 1 valid rule, got %v", p.Rules)
	}
}

func TestWarmQuery_Close_Idempotent(t *testing.T) {
	// Verify WarmQuery.Close does not hang or panic when no query has been sent.
	// Uses autoRespondTransport whose ReadMessages respects context cancellation
	// so that query.close() can unblock the readMessages goroutine via cancelFn.
	mt := newAutoRespondTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	wq := &WarmQuery{transport: mt, q: q}
	done := make(chan struct{})
	go func() {
		wq.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("WarmQuery.Close did not return within 5 seconds")
	}
}

func TestReadMessages_ResultForwardedBeforeFirstResultSignal(t *testing.T) {
	// Verifies that q.firstResultCh is closed AFTER the result message is
	// put on messageCh, so waitForResultAndEndInput cannot call EndInput
	// before block-feedback messages are accessible to consumers.
	mt := newMockTransport()
	q := newQuery(queryConfig{
		transport: mt,
		hooks: map[HookEvent][]HookMatcher{
			HookEventUserPromptSubmit: {
				{
					Matcher: "",
					Hooks: []HookCallback{
						func(ctx context.Context, input HookInput, toolUseID string, hctx HookContext) (HookJSONOutput, error) {
							return HookJSONOutput{"decision": "block", "reason": "blocked"}, nil
						},
					},
				},
			},
		},
	})
	q.start()

	// Feed a result message (simulating the CLI's block-feedback result)
	resultMsg := map[string]any{
		"type":     "result",
		"is_error": true,
	}

	// Drain messageCh in the background so sends don't block.
	// Capture whether a "result" message arrived before firstResultCh closes.
	resultInCh := make(chan struct{})
	go func() {
		for msg := range q.messageCh {
			if tp, _ := msg["type"].(string); tp == "result" {
				// Signal that the result reached the consumer channel.
				select {
				case <-resultInCh:
				default:
					close(resultInCh)
				}
			}
		}
	}()

	// Inject the result message, then close the transport so readMessages exits.
	mt.messages <- resultMsg
	_ = mt.Close()

	// The result should appear in messageCh before we check firstResultCh.
	select {
	case <-resultInCh:
		// good - message reached consumer
	case <-time.After(time.Second):
		t.Fatal("result message did not reach messageCh within 1s")
	}

	// firstResultCh should be closed now (signal comes after message forwarding).
	select {
	case <-q.firstResultCh:
		// good
	case <-time.After(time.Second):
		t.Fatal("firstResultCh not closed after result message was forwarded")
	}

	_ = q.close()
}

func TestHandleCanUseTool_PopulatesRequestID(t *testing.T) {
	mt := newMockTransport()
	var gotRequestID string
	q := newQuery(queryConfig{
		transport: mt,
		canUseTool: func(ctx context.Context, toolName string, input map[string]any, permCtx ToolPermissionContext) (PermissionResult, error) {
			gotRequestID = permCtx.RequestID
			return PermissionResultAllow{}, nil
		},
	})

	q.handleControlRequest(map[string]any{
		"request_id": "req-123",
		"request": map[string]any{
			"subtype":     "can_use_tool",
			"tool_name":   "Bash",
			"tool_use_id": "tu-1",
			"input":       map[string]any{},
		},
	})

	if gotRequestID != "req-123" {
		t.Fatalf("expected RequestID %q, got %q", "req-123", gotRequestID)
	}

	written := mt.written
	if len(written) != 1 {
		t.Fatalf("expected exactly one control_response write, got %d", len(written))
	}
	var resp map[string]any
	if err := json.Unmarshal([]byte(written[0]), &resp); err != nil {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
	inner, _ := resp["response"].(map[string]any)
	if inner["subtype"] != "success" {
		t.Fatalf("expected success response, got %v", resp)
	}
}

func TestHandleCanUseTool_PopulatesMatchedAskRuleAndSuppressAlwaysAllowRuleAndDefaultToNo(t *testing.T) {
	mt := newMockTransport()
	var gotCtx ToolPermissionContext
	q := newQuery(queryConfig{
		transport: mt,
		canUseTool: func(ctx context.Context, toolName string, input map[string]any, permCtx ToolPermissionContext) (PermissionResult, error) {
			gotCtx = permCtx
			return PermissionResultAllow{}, nil
		},
	})

	q.handleControlRequest(map[string]any{
		"request_id": "req-789",
		"request": map[string]any{
			"subtype":                    "can_use_tool",
			"tool_name":                  "Bash",
			"tool_use_id":                "tu-3",
			"input":                      map[string]any{},
			"suppress_always_allow_rule": true,
			"default_to_no":              true,
			"matched_ask_rule": map[string]any{
				"source":       "/home/user/.claude/settings.json",
				"tool_name":    "Bash",
				"rule_content": "Bash(rm:*)",
			},
		},
	})

	if !gotCtx.SuppressAlwaysAllowRule {
		t.Error("expected SuppressAlwaysAllowRule to be true")
	}
	if !gotCtx.DefaultToNo {
		t.Error("expected DefaultToNo to be true")
	}
	if gotCtx.MatchedAskRule == nil {
		t.Fatal("expected MatchedAskRule to be non-nil")
	}
	if gotCtx.MatchedAskRule.Source != "/home/user/.claude/settings.json" {
		t.Errorf("MatchedAskRule.Source = %q, want %q", gotCtx.MatchedAskRule.Source, "/home/user/.claude/settings.json")
	}
	if gotCtx.MatchedAskRule.ToolName != "Bash" {
		t.Errorf("MatchedAskRule.ToolName = %q, want %q", gotCtx.MatchedAskRule.ToolName, "Bash")
	}
	if gotCtx.MatchedAskRule.RuleContent != "Bash(rm:*)" {
		t.Errorf("MatchedAskRule.RuleContent = %q, want %q", gotCtx.MatchedAskRule.RuleContent, "Bash(rm:*)")
	}
}

func TestHandleCanUseTool_PopulatesMcpServer(t *testing.T) {
	mt := newMockTransport()
	var gotCtx ToolPermissionContext
	q := newQuery(queryConfig{
		transport: mt,
		canUseTool: func(ctx context.Context, toolName string, input map[string]any, permCtx ToolPermissionContext) (PermissionResult, error) {
			gotCtx = permCtx
			return PermissionResultAllow{}, nil
		},
	})

	q.handleControlRequest(map[string]any{
		"request_id": "req-mcp",
		"request": map[string]any{
			"subtype":     "can_use_tool",
			"tool_name":   "mcp__calculator__add",
			"tool_use_id": "tu-mcp",
			"input":       map[string]any{},
			"mcp_server":  map[string]any{"name": "calculator", "source": "sdk"},
		},
	})

	if gotCtx.McpServer == nil {
		t.Fatal("expected McpServer to be non-nil")
	}
	if gotCtx.McpServer.Name != "calculator" || gotCtx.McpServer.Source != "sdk" {
		t.Errorf("McpServer = %+v, want {calculator sdk}", gotCtx.McpServer)
	}
}

func TestHandleCanUseTool_McpServerAbsentForBuiltinTool(t *testing.T) {
	mt := newMockTransport()
	var gotCtx ToolPermissionContext
	q := newQuery(queryConfig{
		transport: mt,
		canUseTool: func(ctx context.Context, toolName string, input map[string]any, permCtx ToolPermissionContext) (PermissionResult, error) {
			gotCtx = permCtx
			return PermissionResultAllow{}, nil
		},
	})

	q.handleControlRequest(map[string]any{
		"request_id": "req-builtin",
		"request": map[string]any{
			"subtype":     "can_use_tool",
			"tool_name":   "Bash",
			"tool_use_id": "tu-builtin",
			"input":       map[string]any{},
		},
	})

	if gotCtx.McpServer != nil {
		t.Errorf("McpServer = %+v, want nil for a built-in tool", gotCtx.McpServer)
	}
}

func TestHandleCanUseTool_NilResultSuppressesControlResponse(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{
		transport: mt,
		canUseTool: func(ctx context.Context, toolName string, input map[string]any, permCtx ToolPermissionContext) (PermissionResult, error) {
			// Simulate a consumer that already answered out-of-band.
			return nil, nil
		},
	})

	q.handleControlRequest(map[string]any{
		"request_id": "req-456",
		"request": map[string]any{
			"subtype":     "can_use_tool",
			"tool_name":   "Bash",
			"tool_use_id": "tu-2",
			"input":       map[string]any{},
		},
	})

	if len(mt.written) != 0 {
		t.Fatalf("expected no control_response to be written, got %v", mt.written)
	}
}

// TestHandleControlRequest_DuplicateInFlightRequestIsIgnored guards against a
// regression where a control_request redelivered while the original is still
// being handled (e.g. a redelivered pending_permission_requests entry, or a
// transport-level redelivery) would invoke the permission callback a second
// time and write a second control_response for the same request_id. Port of
// TypeScript SDK v0.3.196.
func TestHandleControlRequest_DuplicateInFlightRequestIsIgnored(t *testing.T) {
	mt := newMockTransport()
	var callCount int32
	callbackEntered := make(chan struct{})
	releaseCallback := make(chan struct{})
	q := newQuery(queryConfig{
		transport: mt,
		canUseTool: func(ctx context.Context, toolName string, input map[string]any, permCtx ToolPermissionContext) (PermissionResult, error) {
			atomic.AddInt32(&callCount, 1)
			close(callbackEntered)
			<-releaseCallback
			return PermissionResultAllow{}, nil
		},
	})

	msg := map[string]any{
		"request_id": "req-dup-1",
		"request": map[string]any{
			"subtype":     "can_use_tool",
			"tool_name":   "Bash",
			"tool_use_id": "tu-dup-1",
			"input":       map[string]any{},
		},
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		q.handleControlRequest(msg)
	}()

	select {
	case <-callbackEntered:
	case <-time.After(time.Second):
		t.Fatal("callback was never invoked")
	}

	// Redeliver the same request_id while the first call is still in flight.
	// This must return immediately without invoking the callback again.
	q.handleControlRequest(msg)

	close(releaseCallback)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("first handleControlRequest call never returned")
	}

	if got := atomic.LoadInt32(&callCount); got != 1 {
		t.Fatalf("expected canUseTool to be invoked exactly once, got %d", got)
	}
	if len(mt.written) != 1 {
		t.Fatalf("expected exactly one control_response write, got %d: %v", len(mt.written), mt.written)
	}
}

// interruptRespondTransport auto-responds to control requests like
// autoRespondTransport, but replies to "interrupt" requests with a
// configurable response body so tests can simulate both the
// interrupt_receipt_v1 payload and older CLIs that omit it.
type interruptRespondTransport struct {
	mockTransport
	interruptResponse map[string]any
}

func newInterruptRespondTransport(interruptResponse map[string]any) *interruptRespondTransport {
	return &interruptRespondTransport{
		mockTransport:     mockTransport{messages: make(chan map[string]any, 100)},
		interruptResponse: interruptResponse,
	}
}

func (a *interruptRespondTransport) Write(data string) error {
	a.mu.Lock()
	a.written = append(a.written, data)
	a.mu.Unlock()

	var msg map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &msg); err == nil {
		if msg["type"] == "control_request" {
			reqID, _ := msg["request_id"].(string)
			response := map[string]any{}
			if req, ok := msg["request"].(map[string]any); ok && req["subtype"] == "interrupt" {
				response = a.interruptResponse
			}
			go func() {
				a.messages <- map[string]any{
					"type": "control_response",
					"response": map[string]any{
						"subtype":    "success",
						"request_id": reqID,
						"response":   response,
					},
				}
			}()
		}
	}
	return nil
}

func (a *interruptRespondTransport) ReadMessages(ctx context.Context) <-chan map[string]any {
	out := make(chan map[string]any, 100)
	go func() {
		defer close(out)
		for {
			select {
			case msg, ok := <-a.messages:
				if !ok {
					return
				}
				out <- msg
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

// TestInterrupt_PopulatesStillQueued verifies that query.interrupt surfaces
// the still_queued uuids from a CLI advertising interrupt_receipt_v1. Port
// of TypeScript SDK v0.3.205.
func TestInterrupt_PopulatesStillQueued(t *testing.T) {
	mt := newInterruptRespondTransport(map[string]any{
		"still_queued": []any{"uuid-1", "uuid-2"},
	})
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	receipt, err := q.interrupt(context.Background(), false)
	if err != nil {
		t.Fatalf("interrupt failed: %v", err)
	}
	if receipt == nil {
		t.Fatal("expected non-nil receipt")
	}
	want := []string{"uuid-1", "uuid-2"}
	if len(receipt.StillQueued) != len(want) {
		t.Fatalf("StillQueued = %v, want %v", receipt.StillQueued, want)
	}
	for i, s := range want {
		if receipt.StillQueued[i] != s {
			t.Fatalf("StillQueued[%d] = %q, want %q", i, receipt.StillQueued[i], s)
		}
	}
}

// TestInterrupt_OlderCLIOmitsStillQueued verifies that an empty success
// response (older CLIs without interrupt_receipt_v1) yields a non-nil
// receipt with a nil StillQueued, rather than an error.
func TestInterrupt_OlderCLIOmitsStillQueued(t *testing.T) {
	mt := newInterruptRespondTransport(map[string]any{})
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	receipt, err := q.interrupt(context.Background(), false)
	if err != nil {
		t.Fatalf("interrupt failed: %v", err)
	}
	if receipt == nil {
		t.Fatal("expected non-nil receipt")
	}
	if receipt.StillQueued != nil {
		t.Fatalf("StillQueued = %v, want nil", receipt.StillQueued)
	}
}

// TestInterrupt_CancelQueuedSendsFlagAndPopulatesCancelled verifies that
// query.interrupt(ctx, true) sends "cancel_queued": true on the wire and
// surfaces the response's "cancelled" uuids on InterruptReceipt.Cancelled.
// Port of TypeScript SDK v0.3.219.
func TestInterrupt_CancelQueuedSendsFlagAndPopulatesCancelled(t *testing.T) {
	mt := newInterruptRespondTransport(map[string]any{
		"still_queued": []any{},
		"cancelled":    []any{"uuid-3", "uuid-4"},
	})
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	receipt, err := q.interrupt(context.Background(), true)
	if err != nil {
		t.Fatalf("interrupt failed: %v", err)
	}
	if receipt == nil {
		t.Fatal("expected non-nil receipt")
	}
	want := []string{"uuid-3", "uuid-4"}
	if len(receipt.Cancelled) != len(want) {
		t.Fatalf("Cancelled = %v, want %v", receipt.Cancelled, want)
	}
	for i, s := range want {
		if receipt.Cancelled[i] != s {
			t.Fatalf("Cancelled[%d] = %q, want %q", i, receipt.Cancelled[i], s)
		}
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()
	found := false
	for _, w := range written {
		if strings.Contains(w, `"cancel_queued":true`) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected a written control_request containing cancel_queued:true, got %v", written)
	}
}

// TestInterrupt_PlainInterruptPopulatesCancelled verifies that a plain
// interrupt (no cancel_queued) still surfaces "cancelled" uuids when the CLI
// sends them, as it may in a remote session behind a flag, and does not send
// cancel_queued. Port of TypeScript SDK v0.3.321.
func TestInterrupt_PlainInterruptPopulatesCancelled(t *testing.T) {
	mt := newInterruptRespondTransport(map[string]any{
		"still_queued": []any{"uuid-1"},
		"cancelled":    []any{"uuid-held"},
	})
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	receipt, err := q.interrupt(context.Background(), false)
	if err != nil {
		t.Fatalf("interrupt failed: %v", err)
	}
	if len(receipt.Cancelled) != 1 || receipt.Cancelled[0] != "uuid-held" {
		t.Fatalf("Cancelled = %v, want [uuid-held]", receipt.Cancelled)
	}
	if len(receipt.StillQueued) != 1 || receipt.StillQueued[0] != "uuid-1" {
		t.Fatalf("StillQueued = %v, want [uuid-1]", receipt.StillQueued)
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()
	for _, w := range written {
		if strings.Contains(w, `"cancel_queued"`) {
			t.Fatalf("plain interrupt must not send cancel_queued, got %v", w)
		}
	}
}

// TestGetContextUsage_OmitsDetailByDefault verifies that query.getContextUsage("")
// (the path used by Client.GetContextUsage) sends a get_context_usage
// control request with no "detail" key, letting the CLI fall back to its
// default 'full' behavior.
func TestGetContextUsage_OmitsDetailByDefault(t *testing.T) {
	mt := newAutoRespondTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	if _, err := q.getContextUsage(""); err != nil {
		t.Fatalf("getContextUsage failed: %v", err)
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()
	found := false
	for _, w := range written {
		if strings.Contains(w, `"get_context_usage"`) {
			found = true
			if strings.Contains(w, `"detail"`) {
				t.Fatalf("expected no detail key in request, got %v", w)
			}
		}
	}
	if !found {
		t.Fatalf("expected a written get_context_usage control_request, got %v", written)
	}
}

// TestGetContextUsage_DetailSummarySendsDetailKey verifies that
// query.getContextUsage("summary") (the path used by
// Client.GetContextUsageDetail) sends "detail":"summary" on the wire.
// Port of TypeScript SDK v0.3.257.
func TestGetContextUsage_DetailSummarySendsDetailKey(t *testing.T) {
	mt := newAutoRespondTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	if _, err := q.getContextUsage("summary"); err != nil {
		t.Fatalf("getContextUsage failed: %v", err)
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()
	found := false
	for _, w := range written {
		if strings.Contains(w, `"detail":"summary"`) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected a written control_request containing detail:summary, got %v", written)
	}
}

// hooksListingRespondTransport auto-responds to control requests like
// autoRespondTransport, but replies to "get_hooks_listing" requests with a
// configurable response body so tests can simulate both a full /hooks menu
// snapshot and a minimal one that omits every optional field.
type hooksListingRespondTransport struct {
	mockTransport
	hooksListingResponse map[string]any
}

func newHooksListingRespondTransport(hooksListingResponse map[string]any) *hooksListingRespondTransport {
	return &hooksListingRespondTransport{
		mockTransport:        mockTransport{messages: make(chan map[string]any, 100)},
		hooksListingResponse: hooksListingResponse,
	}
}

func (a *hooksListingRespondTransport) Write(data string) error {
	a.mu.Lock()
	a.written = append(a.written, data)
	a.mu.Unlock()

	var msg map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &msg); err == nil {
		if msg["type"] == "control_request" {
			reqID, _ := msg["request_id"].(string)
			response := map[string]any{}
			if req, ok := msg["request"].(map[string]any); ok && req["subtype"] == "get_hooks_listing" {
				response = a.hooksListingResponse
			}
			go func() {
				a.messages <- map[string]any{
					"type": "control_response",
					"response": map[string]any{
						"subtype":    "success",
						"request_id": reqID,
						"response":   response,
					},
				}
			}()
		}
	}
	return nil
}

func (a *hooksListingRespondTransport) ReadMessages(ctx context.Context) <-chan map[string]any {
	out := make(chan map[string]any, 100)
	go func() {
		defer close(out)
		for {
			select {
			case msg, ok := <-a.messages:
				if !ok {
					return
				}
				out <- msg
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

// TestGetHooksListing_FullResponse verifies that query.getHooksListing()
// (the path used by Client.GetHooksListing) unmarshals a full get_hooks_listing
// response — every optional field present — into all nested HooksListing
// struct fields. Port of TypeScript SDK v0.3.269.
func TestGetHooksListing_FullResponse(t *testing.T) {
	mt := newHooksListingRespondTransport(map[string]any{
		"events": []any{
			map[string]any{
				"name":            "PreToolUse",
				"summary":         "Runs before a tool call",
				"supportsMatcher": true,
				"hookCount":       2,
			},
		},
		"hooks": []any{
			map[string]any{
				"event":            "PreToolUse",
				"matcher":          "Bash",
				"source":           "userSettings",
				"sourceLabel":      "User settings",
				"pluginName":       "my-plugin",
				"type":             "command",
				"displayText":      "echo hi",
				"commandText":      "echo hi",
				"contentLabel":     "Command",
				"condition":        "always",
				"timeout":          30,
				"statusMessage":    "ok",
				"runsOnce":         true,
				"runsInBackground": true,
				"disabled":         true,
				"editable": map[string]any{
					"matcher":         "Bash",
					"config":          map[string]any{"command": "echo hi"},
					"headersRedacted": true,
				},
			},
		},
		"eventCatalog": []any{
			map[string]any{
				"name":            "PreToolUse",
				"summary":         "Runs before a tool call",
				"supportsMatcher": true,
			},
		},
		"policy": map[string]any{
			"disabledByPolicy": false,
			"managedOnly":      false,
			"pluginOnly":       false,
			"allDisabled":      false,
			"policyHookCount":  0,
			"policyUnreadable": true,
		},
		"safeMode": map[string]any{
			"managedHooksStillApply": true,
			"exitHint":               "Press q to exit safe mode",
		},
		"bareMode": map[string]any{
			"exitHint": "Press q to exit bare mode",
		},
		"errors": []any{
			map[string]any{"message": "bad settings file", "path": "/tmp/settings.json"},
		},
	})
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	listing, err := q.getHooksListing()
	if err != nil {
		t.Fatalf("getHooksListing failed: %v", err)
	}
	if listing == nil {
		t.Fatal("expected non-nil listing")
	}

	if len(listing.Events) != 1 || listing.Events[0].Name != "PreToolUse" ||
		listing.Events[0].Summary != "Runs before a tool call" ||
		!listing.Events[0].SupportsMatcher || listing.Events[0].HookCount != 2 {
		t.Fatalf("unexpected Events: %+v", listing.Events)
	}

	if len(listing.Hooks) != 1 {
		t.Fatalf("expected 1 hook, got %d", len(listing.Hooks))
	}
	h := listing.Hooks[0]
	if h.Event != "PreToolUse" || h.Matcher != "Bash" || h.Source != "userSettings" ||
		h.SourceLabel != "User settings" || h.Type != "command" ||
		h.DisplayText != "echo hi" || h.CommandText != "echo hi" || h.ContentLabel != "Command" {
		t.Fatalf("unexpected hook base fields: %+v", h)
	}
	if h.PluginName == nil || *h.PluginName != "my-plugin" {
		t.Fatalf("PluginName = %v, want my-plugin", h.PluginName)
	}
	if h.Condition == nil || *h.Condition != "always" {
		t.Fatalf("Condition = %v, want always", h.Condition)
	}
	if h.Timeout == nil || *h.Timeout != 30 {
		t.Fatalf("Timeout = %v, want 30", h.Timeout)
	}
	if h.StatusMessage == nil || *h.StatusMessage != "ok" {
		t.Fatalf("StatusMessage = %v, want ok", h.StatusMessage)
	}
	if h.RunsOnce == nil || !*h.RunsOnce {
		t.Fatalf("RunsOnce = %v, want true", h.RunsOnce)
	}
	if h.RunsInBackground == nil || !*h.RunsInBackground {
		t.Fatalf("RunsInBackground = %v, want true", h.RunsInBackground)
	}
	if h.Disabled == nil || !*h.Disabled {
		t.Fatalf("Disabled = %v, want true", h.Disabled)
	}
	if h.Editable == nil {
		t.Fatal("expected non-nil Editable")
	}
	if h.Editable.Matcher != "Bash" {
		t.Fatalf("Editable.Matcher = %q, want Bash", h.Editable.Matcher)
	}
	if h.Editable.Config["command"] != "echo hi" {
		t.Fatalf("Editable.Config[command] = %v, want echo hi", h.Editable.Config["command"])
	}
	if h.Editable.HeadersRedacted == nil || !*h.Editable.HeadersRedacted {
		t.Fatalf("Editable.HeadersRedacted = %v, want true", h.Editable.HeadersRedacted)
	}

	if len(listing.EventCatalog) != 1 || listing.EventCatalog[0].Name != "PreToolUse" ||
		!listing.EventCatalog[0].SupportsMatcher {
		t.Fatalf("unexpected EventCatalog: %+v", listing.EventCatalog)
	}

	if listing.Policy.DisabledByPolicy || listing.Policy.ManagedOnly || listing.Policy.PluginOnly ||
		listing.Policy.AllDisabled || listing.Policy.PolicyHookCount != 0 {
		t.Fatalf("unexpected Policy: %+v", listing.Policy)
	}
	if listing.Policy.PolicyUnreadable == nil || !*listing.Policy.PolicyUnreadable {
		t.Fatalf("PolicyUnreadable = %v, want true", listing.Policy.PolicyUnreadable)
	}

	if listing.SafeMode == nil || !listing.SafeMode.ManagedHooksStillApply ||
		listing.SafeMode.ExitHint != "Press q to exit safe mode" {
		t.Fatalf("unexpected SafeMode: %+v", listing.SafeMode)
	}

	if listing.BareMode == nil || listing.BareMode.ExitHint != "Press q to exit bare mode" {
		t.Fatalf("unexpected BareMode: %+v", listing.BareMode)
	}

	if len(listing.Errors) != 1 || listing.Errors[0]["message"] != "bad settings file" {
		t.Fatalf("unexpected Errors: %+v", listing.Errors)
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()
	found := false
	for _, w := range written {
		if strings.Contains(w, `"get_hooks_listing"`) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected a written get_hooks_listing control_request, got %v", written)
	}
}

// TestGetHooksListing_MinimalResponse verifies that query.getHooksListing()
// unmarshals a minimal get_hooks_listing response — no hooks and every
// optional field absent — without error, leaving the optional pointer
// fields nil. Port of TypeScript SDK v0.3.269.
func TestGetHooksListing_MinimalResponse(t *testing.T) {
	mt := newHooksListingRespondTransport(map[string]any{
		"events":       []any{},
		"hooks":        []any{},
		"eventCatalog": []any{},
		"policy": map[string]any{
			"disabledByPolicy": false,
			"managedOnly":      false,
			"pluginOnly":       false,
			"allDisabled":      false,
			"policyHookCount":  0,
		},
	})
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	listing, err := q.getHooksListing()
	if err != nil {
		t.Fatalf("getHooksListing failed: %v", err)
	}
	if listing == nil {
		t.Fatal("expected non-nil listing")
	}
	if len(listing.Events) != 0 || len(listing.Hooks) != 0 || len(listing.EventCatalog) != 0 {
		t.Fatalf("expected empty slices, got events=%v hooks=%v eventCatalog=%v",
			listing.Events, listing.Hooks, listing.EventCatalog)
	}
	if listing.SafeMode != nil {
		t.Fatalf("expected nil SafeMode, got %+v", listing.SafeMode)
	}
	if listing.BareMode != nil {
		t.Fatalf("expected nil BareMode, got %+v", listing.BareMode)
	}
	if listing.Errors != nil {
		t.Fatalf("expected nil Errors, got %+v", listing.Errors)
	}
	if listing.Policy.PolicyUnreadable != nil {
		t.Fatalf("expected nil PolicyUnreadable, got %v", *listing.Policy.PolicyUnreadable)
	}
}

// TestGetUsageExperimental_OmitsSkipBehaviorsByDefault verifies that
// query.getUsageExperimentalDetail(false) (the path used by
// Client.GetUsageExperimental) sends a get_usage control request with no
// "skip_behaviors" key, letting the CLI fall back to its default of
// scanning local transcripts to populate the behaviors section.
func TestGetUsageExperimental_OmitsSkipBehaviorsByDefault(t *testing.T) {
	mt := newAutoRespondTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	if _, err := q.getUsageExperimentalDetail(false); err != nil {
		t.Fatalf("getUsageExperimentalDetail failed: %v", err)
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()
	found := false
	for _, w := range written {
		if strings.Contains(w, `"get_usage"`) {
			found = true
			if strings.Contains(w, `"skip_behaviors"`) {
				t.Fatalf("expected no skip_behaviors key in request, got %v", w)
			}
		}
	}
	if !found {
		t.Fatalf("expected a written get_usage control_request, got %v", written)
	}
}

// TestGetUsageExperimental_SkipBehaviorsSendsSkipBehaviorsKey verifies that
// query.getUsageExperimentalDetail(true) (the path used by
// Client.GetUsageExperimentalDetail) sends "skip_behaviors":true on the
// wire, so the CLI skips the local-transcript scan.
// Port of TypeScript SDK v0.3.261.
func TestGetUsageExperimental_SkipBehaviorsSendsSkipBehaviorsKey(t *testing.T) {
	mt := newAutoRespondTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	if _, err := q.getUsageExperimentalDetail(true); err != nil {
		t.Fatalf("getUsageExperimentalDetail failed: %v", err)
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()
	found := false
	for _, w := range written {
		if strings.Contains(w, `"skip_behaviors":true`) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected a written control_request containing skip_behaviors:true, got %v", written)
	}
}

// TestReloadPlugins_OmitsHoldOnCacheImpactByDefault verifies that
// query.reloadPlugins(false) (the path used by Client.ReloadPlugins) sends
// a reload_plugins control request with no "hold_on_cache_impact" key,
// letting the CLI apply the reload unconditionally.
func TestReloadPlugins_OmitsHoldOnCacheImpactByDefault(t *testing.T) {
	mt := newAutoRespondTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	if _, err := q.reloadPlugins(false); err != nil {
		t.Fatalf("reloadPlugins failed: %v", err)
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()
	found := false
	for _, w := range written {
		if strings.Contains(w, `"reload_plugins"`) {
			found = true
			if strings.Contains(w, `"hold_on_cache_impact"`) {
				t.Fatalf("expected no hold_on_cache_impact key in request, got %v", w)
			}
		}
	}
	if !found {
		t.Fatalf("expected a written reload_plugins control_request, got %v", written)
	}
}

// TestReloadPlugins_HoldOnCacheImpactSendsKey verifies that
// query.reloadPlugins(true) (the path used by
// Client.ReloadPluginsWithOptions) sends "hold_on_cache_impact":true on the
// wire, so the CLI holds the reload back when it would invalidate the
// conversation's prompt cache. Port of TypeScript SDK v0.3.268.
func TestReloadPlugins_HoldOnCacheImpactSendsKey(t *testing.T) {
	mt := newAutoRespondTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	if _, err := q.reloadPlugins(true); err != nil {
		t.Fatalf("reloadPlugins failed: %v", err)
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()
	found := false
	for _, w := range written {
		if strings.Contains(w, `"hold_on_cache_impact":true`) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected a written control_request containing hold_on_cache_impact:true, got %v", written)
	}
}

// TestReloadPluginsAdding_SendsAddPlugins verifies that add_plugins carries
// the plugin configs on the wire, and is omitted when none are given. Port of
// TypeScript SDK v0.3.297-v0.3.301.
func TestReloadPluginsAdding_SendsAddPlugins(t *testing.T) {
	mt := newAutoRespondTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	if _, err := q.reloadPluginsAdding(false, []SdkPluginConfig{{Type: "local", Path: "/abs/plug"}}); err != nil {
		t.Fatalf("reloadPluginsAdding failed: %v", err)
	}
	if _, err := q.reloadPlugins(false); err != nil {
		t.Fatalf("reloadPlugins failed: %v", err)
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()
	var with, without int
	for _, w := range written {
		if !strings.Contains(w, `"reload_plugins"`) {
			continue
		}
		if strings.Contains(w, `"add_plugins":[{"type":"local","path":"/abs/plug"}]`) {
			with++
		} else if !strings.Contains(w, "add_plugins") {
			without++
		}
	}
	if with != 1 || without != 1 {
		t.Fatalf("with=%d without=%d, written=%v", with, without, written)
	}
}

// TestUpdateSettings_SendsSubtypeSourceAndSettings verifies that
// query.updateSettings sends a control request with subtype
// "update_settings" carrying the given source and settings map on the wire.
// Port of TypeScript SDK v0.3.257.
func TestUpdateSettings_SendsSubtypeSourceAndSettings(t *testing.T) {
	mt := newAutoRespondTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	settings := map[string]any{"outputStyle": "concise"}
	if err := q.updateSettings("localSettings", settings); err != nil {
		t.Fatalf("updateSettings failed: %v", err)
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()

	var found map[string]any
	for _, w := range written {
		var msg map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(w)), &msg); err != nil {
			continue
		}
		if msg["type"] != "control_request" {
			continue
		}
		req, ok := msg["request"].(map[string]any)
		if !ok || req["subtype"] != "update_settings" {
			continue
		}
		found = req
		break
	}
	if found == nil {
		t.Fatalf("expected a written control_request with subtype update_settings, got %v", written)
	}
	if found["source"] != "localSettings" {
		t.Fatalf("source = %v, want %q", found["source"], "localSettings")
	}
	gotSettings, ok := found["settings"].(map[string]any)
	if !ok {
		t.Fatalf("settings field missing or wrong type: %v", found["settings"])
	}
	if gotSettings["outputStyle"] != "concise" {
		t.Fatalf("settings[outputStyle] = %v, want %q", gotSettings["outputStyle"], "concise")
	}
}

// stubResponseTransport is a mockTransport that answers every control
// request with a fixed response payload, letting tests assert on the value
// a query method extracts from a specific response shape.
type stubResponseTransport struct {
	mockTransport
	response map[string]any
}

func newStubResponseTransport(response map[string]any) *stubResponseTransport {
	return &stubResponseTransport{
		mockTransport: mockTransport{
			messages: make(chan map[string]any, 100),
		},
		response: response,
	}
}

func (s *stubResponseTransport) Write(data string) error {
	s.mu.Lock()
	s.written = append(s.written, data)
	s.mu.Unlock()

	var msg map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &msg); err == nil {
		if msg["type"] == "control_request" {
			reqID, _ := msg["request_id"].(string)
			go func() {
				s.messages <- map[string]any{
					"type": "control_response",
					"response": map[string]any{
						"subtype":    "success",
						"request_id": reqID,
						"response":   s.response,
					},
				}
			}()
		}
	}
	return nil
}

func (s *stubResponseTransport) ReadMessages(ctx context.Context) <-chan map[string]any {
	out := make(chan map[string]any, 100)
	go func() {
		defer close(out)
		for {
			select {
			case msg, ok := <-s.messages:
				if !ok {
					return
				}
				out <- msg
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

// TestReloadOutputStyles_SendsSubtypeAndParsesResponse verifies that
// query.reloadOutputStyles() (the path used by Client.ReloadOutputStyles)
// sends a reload_output_styles control_request and extracts the
// available_output_styles string slice from the response. Port of
// TypeScript SDK v0.3.261. ([#673])
func TestReloadOutputStyles_SendsSubtypeAndParsesResponse(t *testing.T) {
	mt := newStubResponseTransport(map[string]any{
		"available_output_styles": []any{"default", "explanatory", "custom-style"},
	})
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	styles, err := q.reloadOutputStyles()
	if err != nil {
		t.Fatalf("reloadOutputStyles failed: %v", err)
	}

	want := []string{"default", "explanatory", "custom-style"}
	if len(styles) != len(want) {
		t.Fatalf("styles = %v, want %v", styles, want)
	}
	for i, s := range want {
		if styles[i] != s {
			t.Fatalf("styles[%d] = %q, want %q", i, styles[i], s)
		}
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()
	found := false
	for _, w := range written {
		if strings.Contains(w, `"reload_output_styles"`) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected a written reload_output_styles control_request, got %v", written)
	}
}

// TestReadMcpResource_SendsRequestAndParsesResponse verifies that
// query.readMcpResource (the path used by Client.ReadMcpResource) sends a
// mcp_read_resource control_request with serverName/uri fields, and decodes
// the response's "contents" array into typed McpResourceContent values,
// covering both a text and a binary (blob) entry. Port of TypeScript SDK
// v0.3.280 (readMcpResource, alpha).
func TestReadMcpResource_SendsRequestAndParsesResponse(t *testing.T) {
	mt := newStubResponseTransport(map[string]any{
		"contents": []any{
			map[string]any{
				"uri":      "ui://example/widget",
				"mimeType": "text/html",
				"text":     "<div>hello</div>",
			},
			map[string]any{
				"uri":      "ui://example/image",
				"mimeType": "image/png",
				"blob":     "YmluYXJ5ZGF0YQ==",
			},
		},
	})
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	resp, err := q.readMcpResource("my-server", "ui://example/widget")
	if err != nil {
		t.Fatalf("readMcpResource failed: %v", err)
	}

	if len(resp.Contents) != 2 {
		t.Fatalf("Contents = %v, want 2 entries", resp.Contents)
	}
	if resp.Contents[0].URI != "ui://example/widget" || resp.Contents[0].MimeType != "text/html" || resp.Contents[0].Text != "<div>hello</div>" {
		t.Fatalf("Contents[0] = %+v, unexpected", resp.Contents[0])
	}
	if resp.Contents[1].URI != "ui://example/image" || resp.Contents[1].MimeType != "image/png" || resp.Contents[1].Blob != "YmluYXJ5ZGF0YQ==" {
		t.Fatalf("Contents[1] = %+v, unexpected", resp.Contents[1])
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()

	var found map[string]any
	for _, w := range written {
		var msg map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(w)), &msg); err != nil {
			continue
		}
		if msg["type"] != "control_request" {
			continue
		}
		req, ok := msg["request"].(map[string]any)
		if !ok || req["subtype"] != "mcp_read_resource" {
			continue
		}
		found = req
		break
	}
	if found == nil {
		t.Fatalf("expected a written control_request with subtype mcp_read_resource, got %v", written)
	}
	if found["serverName"] != "my-server" {
		t.Fatalf("serverName = %v, want %q", found["serverName"], "my-server")
	}
	if found["uri"] != "ui://example/widget" {
		t.Fatalf("uri = %v, want %q", found["uri"], "ui://example/widget")
	}
}

// TestHandleHookCallback_TimesOutHungCallback verifies that a hook callback
// which never returns is bounded by its configured per-callback timeout
// instead of wedging the control request forever.
func TestHandleHookCallback_TimesOutHungCallback(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})

	observedCancel := make(chan struct{})
	q.hookCallbacks["hook_0"] = func(ctx context.Context, input HookInput, toolUseID string, hookCtx HookContext) (HookJSONOutput, error) {
		<-ctx.Done()
		close(observedCancel)
		return nil, ctx.Err()
	}
	q.hookCallbackTimeouts["hook_0"] = 20 * time.Millisecond

	_, err := q.handleHookCallback(map[string]any{
		"callback_id": "hook_0",
		"input":       map[string]any{},
		"tool_use_id": "tu-1",
	})
	if err == nil {
		t.Fatal("expected a timeout error, got nil")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timeout error message, got: %v", err)
	}

	select {
	case <-observedCancel:
	case <-time.After(time.Second):
		t.Fatal("callback goroutine never observed its context being cancelled")
	}
}

// TestHandleHookCallback_DefaultTimeoutWhenUnset verifies that a callback ID
// with no recorded timeout (e.g. registered without going through
// initialize()) still gets the documented 60s default rather than blocking
// forever, by using a fast-returning callback and asserting success.
func TestHandleHookCallback_DefaultTimeoutWhenUnset(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})

	q.hookCallbacks["hook_0"] = func(ctx context.Context, input HookInput, toolUseID string, hookCtx HookContext) (HookJSONOutput, error) {
		return HookJSONOutput{"decision": "approve"}, nil
	}
	// Intentionally not populating q.hookCallbackTimeouts["hook_0"].

	resp, err := q.handleHookCallback(map[string]any{
		"callback_id": "hook_0",
		"input":       map[string]any{},
		"tool_use_id": "tu-1",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp["decision"] != "approve" {
		t.Fatalf("expected decision=approve, got: %v", resp)
	}
}

// TestHandleHookCallback_SessionCancellationPropagates verifies that when the
// query's own context is cancelled (not just the per-callback timeout), the
// returned error reflects context cancellation rather than a misleading
// "timed out" message.
func TestHandleHookCallback_SessionCancellationPropagates(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})

	started := make(chan struct{})
	q.hookCallbacks["hook_0"] = func(ctx context.Context, input HookInput, toolUseID string, hookCtx HookContext) (HookJSONOutput, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	q.hookCallbackTimeouts["hook_0"] = time.Minute

	done := make(chan error, 1)
	go func() {
		_, err := q.handleHookCallback(map[string]any{
			"callback_id": "hook_0",
			"input":       map[string]any{},
			"tool_use_id": "tu-1",
		})
		done <- err
	}()

	<-started
	q.cancelFn()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected an error from session cancellation")
		}
		if strings.Contains(err.Error(), "timed out") {
			t.Fatalf("expected session-cancellation error, got timeout error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("handleHookCallback never returned after session cancellation")
	}
}

// TestListPermissionRules_FullResponseUnmarshalsAllFields verifies that
// query.listPermissionRules() (the path used by Client.ListPermissionRules)
// sends a list_permission_rules control request, unwraps the response's
// "state" envelope, and unmarshals every nested field — including the
// optional Description, NotInEffect, and Errors fields — into
// PermissionRulesState. Port of TypeScript SDK v0.3.269.
func TestListPermissionRules_FullResponseUnmarshalsAllFields(t *testing.T) {
	mt := newStubResponseTransport(map[string]any{
		"state": map[string]any{
			"rules": []any{
				map[string]any{
					"behavior": "allow",
					"source":   "userSettings",
					"rule":     "Bash(git diff:*)",
					"description": map[string]any{
						"prefix":   "Run ",
						"emphasis": "git diff",
						"suffix":   " commands",
					},
					"editability": "persistent",
				},
				map[string]any{
					"behavior":    "ask",
					"source":      "session",
					"rule":        "Bash(rm:*)",
					"editability": "session",
					"notInEffect": true,
				},
			},
			"workspaceDirectories": []any{
				map[string]any{"path": "/home/user/project", "source": "cliArg"},
			},
			"originalCwd": "/home/user/project",
			"managedOnly": false,
			"errors": []any{
				map[string]any{"message": "bad json", "path": "/home/user/.claude/settings.json"},
			},
		},
	})
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	state, err := q.listPermissionRules()
	if err != nil {
		t.Fatalf("listPermissionRules failed: %v", err)
	}
	if state == nil {
		t.Fatal("expected non-nil state")
	}

	if len(state.Rules) != 2 {
		t.Fatalf("len(Rules) = %d, want 2", len(state.Rules))
	}
	r0 := state.Rules[0]
	if r0.Behavior != PermissionBehaviorAllow {
		t.Errorf("Rules[0].Behavior = %q, want %q", r0.Behavior, PermissionBehaviorAllow)
	}
	if r0.Source != PermissionRuleSourceUserSettings {
		t.Errorf("Rules[0].Source = %q, want %q", r0.Source, PermissionRuleSourceUserSettings)
	}
	if r0.Rule != "Bash(git diff:*)" {
		t.Errorf("Rules[0].Rule = %q, want %q", r0.Rule, "Bash(git diff:*)")
	}
	if r0.Editability != PermissionRuleEditabilityPersistent {
		t.Errorf("Rules[0].Editability = %q, want %q", r0.Editability, PermissionRuleEditabilityPersistent)
	}
	if r0.Description == nil {
		t.Fatal("Rules[0].Description = nil, want non-nil")
	}
	if r0.Description.Prefix != "Run " {
		t.Errorf("Rules[0].Description.Prefix = %q, want %q", r0.Description.Prefix, "Run ")
	}
	if r0.Description.Emphasis == nil || *r0.Description.Emphasis != "git diff" {
		t.Errorf("Rules[0].Description.Emphasis = %v, want %q", r0.Description.Emphasis, "git diff")
	}
	if r0.Description.Suffix == nil || *r0.Description.Suffix != " commands" {
		t.Errorf("Rules[0].Description.Suffix = %v, want %q", r0.Description.Suffix, " commands")
	}
	if r0.NotInEffect != nil {
		t.Errorf("Rules[0].NotInEffect = %v, want nil", r0.NotInEffect)
	}

	r1 := state.Rules[1]
	if r1.Behavior != PermissionBehaviorAsk {
		t.Errorf("Rules[1].Behavior = %q, want %q", r1.Behavior, PermissionBehaviorAsk)
	}
	if r1.Source != PermissionRuleSourceSession {
		t.Errorf("Rules[1].Source = %q, want %q", r1.Source, PermissionRuleSourceSession)
	}
	if r1.Editability != PermissionRuleEditabilitySession {
		t.Errorf("Rules[1].Editability = %q, want %q", r1.Editability, PermissionRuleEditabilitySession)
	}
	if r1.NotInEffect == nil || !*r1.NotInEffect {
		t.Errorf("Rules[1].NotInEffect = %v, want true", r1.NotInEffect)
	}
	if r1.Description != nil {
		t.Errorf("Rules[1].Description = %v, want nil", r1.Description)
	}

	if len(state.WorkspaceDirectories) != 1 {
		t.Fatalf("len(WorkspaceDirectories) = %d, want 1", len(state.WorkspaceDirectories))
	}
	if state.WorkspaceDirectories[0].Path != "/home/user/project" {
		t.Errorf("WorkspaceDirectories[0].Path = %q, want %q", state.WorkspaceDirectories[0].Path, "/home/user/project")
	}
	if state.WorkspaceDirectories[0].Source != "cliArg" {
		t.Errorf("WorkspaceDirectories[0].Source = %q, want %q", state.WorkspaceDirectories[0].Source, "cliArg")
	}

	if state.OriginalCwd != "/home/user/project" {
		t.Errorf("OriginalCwd = %q, want %q", state.OriginalCwd, "/home/user/project")
	}
	if state.ManagedOnly {
		t.Errorf("ManagedOnly = true, want false")
	}
	if len(state.Errors) != 1 {
		t.Fatalf("len(Errors) = %d, want 1", len(state.Errors))
	}
	if state.Errors[0]["message"] != "bad json" {
		t.Errorf("Errors[0][message] = %v, want %q", state.Errors[0]["message"], "bad json")
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()
	found := false
	for _, w := range written {
		if strings.Contains(w, `"list_permission_rules"`) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected a written list_permission_rules control_request, got %v", written)
	}
}

// TestListPermissionRules_MinimalResponseUnmarshalsWithoutError verifies
// that a response omitting every optional field (Description, NotInEffect,
// Errors) and containing an empty rules/workspaceDirectories list still
// unmarshals without error.
func TestListPermissionRules_MinimalResponseUnmarshalsWithoutError(t *testing.T) {
	mt := newStubResponseTransport(map[string]any{
		"state": map[string]any{
			"rules":                []any{},
			"workspaceDirectories": []any{},
			"originalCwd":          "/home/user/project",
			"managedOnly":          true,
		},
	})
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	state, err := q.listPermissionRules()
	if err != nil {
		t.Fatalf("listPermissionRules failed: %v", err)
	}
	if state == nil {
		t.Fatal("expected non-nil state")
	}
	if len(state.Rules) != 0 {
		t.Errorf("len(Rules) = %d, want 0", len(state.Rules))
	}
	if len(state.WorkspaceDirectories) != 0 {
		t.Errorf("len(WorkspaceDirectories) = %d, want 0", len(state.WorkspaceDirectories))
	}
	if state.OriginalCwd != "/home/user/project" {
		t.Errorf("OriginalCwd = %q, want %q", state.OriginalCwd, "/home/user/project")
	}
	if !state.ManagedOnly {
		t.Errorf("ManagedOnly = false, want true")
	}
	if state.Errors != nil {
		t.Errorf("Errors = %v, want nil", state.Errors)
	}
}

// TestListPermissionRules_McpMountSource verifies that a rule whose source
// is "mcpMount" decodes to PermissionRuleSourceMcpMount.
func TestListPermissionRules_McpMountSource(t *testing.T) {
	mt := newStubResponseTransport(map[string]any{
		"state": map[string]any{
			"rules": []any{
				map[string]any{
					"behavior":    "allow",
					"source":      "mcpMount",
					"rule":        "mcp__docs__search",
					"editability": "readonly",
				},
			},
			"workspaceDirectories": []any{},
			"originalCwd":          "/home/user/project",
		},
	})
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	state, err := q.listPermissionRules()
	if err != nil {
		t.Fatalf("listPermissionRules failed: %v", err)
	}
	if len(state.Rules) != 1 || state.Rules[0].Source != PermissionRuleSourceMcpMount {
		t.Errorf("Rules = %+v, want one rule with Source %q", state.Rules, PermissionRuleSourceMcpMount)
	}
}

// TestGetTaskOutput_SendsRequestAndParsesResponse verifies that
// query.getTaskOutput (the path used by Client.GetTaskOutput) sends a
// get_task_output control_request carrying task_id and decodes the response.
// Port of TypeScript SDK v0.3.287.
func TestGetTaskOutput_SendsRequestAndParsesResponse(t *testing.T) {
	mt := newStubResponseTransport(map[string]any{
		"output":      "tail of output\n",
		"total_bytes": float64(20000),
		"truncated":   true,
		"task_id":     "task-1",
	})
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	resp, err := q.getTaskOutput("task-1")
	if err != nil {
		t.Fatalf("getTaskOutput failed: %v", err)
	}
	if resp.Output != "tail of output\n" || resp.TotalBytes != 20000 || !resp.Truncated || resp.TaskID != "task-1" {
		t.Fatalf("response = %+v, unexpected", resp)
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()

	var found map[string]any
	for _, w := range written {
		var msg map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(w)), &msg); err != nil {
			continue
		}
		if msg["type"] != "control_request" {
			continue
		}
		req, ok := msg["request"].(map[string]any)
		if !ok || req["subtype"] != "get_task_output" {
			continue
		}
		found = req
		break
	}
	if found == nil {
		t.Fatalf("expected a written control_request with subtype get_task_output, got %v", written)
	}
	if found["task_id"] != "task-1" {
		t.Fatalf("task_id = %v, want %q", found["task_id"], "task-1")
	}
}

// TestRewindFilesResult_SkippedForFailedBackup verifies that
// RewindFilesResult decodes skippedForFailedBackup alongside skippedLinks, and
// that it stays zero when the CLI leaves it out. Port of TypeScript SDK
// v0.3.347.
func TestRewindFilesResult_SkippedForFailedBackup(t *testing.T) {
	var r RewindFilesResult
	if err := json.Unmarshal([]byte(`{"canRewind":true,"filesChanged":["a.go"],"skippedLinks":3,"skippedForFailedBackup":2}`), &r); err != nil {
		t.Fatal(err)
	}
	if r.SkippedLinks != 3 || r.SkippedForFailedBackup != 2 {
		t.Errorf("got SkippedLinks=%d SkippedForFailedBackup=%d, want 3 and 2", r.SkippedLinks, r.SkippedForFailedBackup)
	}
	var old RewindFilesResult
	if err := json.Unmarshal([]byte(`{"canRewind":true}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.SkippedForFailedBackup != 0 {
		t.Errorf("SkippedForFailedBackup = %d, want 0", old.SkippedForFailedBackup)
	}
}

// TestTaskOutput_TaskIDOptional verifies that TaskOutput.TaskID is read from
// the get_task_output response's task_id and stays empty when an older CLI
// leaves it out. Port of TypeScript SDK v0.3.347.
func TestTaskOutput_TaskIDOptional(t *testing.T) {
	var withID, without TaskOutput
	if err := json.Unmarshal([]byte(`{"output":"x","total_bytes":1,"truncated":false,"task_id":"t-9"}`), &withID); err != nil {
		t.Fatal(err)
	}
	if withID.TaskID != "t-9" {
		t.Errorf("TaskID = %q, want %q", withID.TaskID, "t-9")
	}
	if err := json.Unmarshal([]byte(`{"output":"x","total_bytes":1,"truncated":false}`), &without); err != nil {
		t.Fatal(err)
	}
	if without.TaskID != "" {
		t.Errorf("TaskID = %q, want empty", without.TaskID)
	}
	data, err := json.Marshal(without)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "task_id") {
		t.Errorf("marshalled %s, want no task_id when empty", data)
	}
}

func TestNewQuery_AgentAutoCompactWindow(t *testing.T) {
	window := 50000
	q := newQuery(queryConfig{agents: map[string]AgentDefinition{
		"a": {Description: "d", Prompt: "p", AutoCompactWindow: &window},
		"b": {Description: "d", Prompt: "p"},
	}})
	if got := q.agents["a"]["autoCompactWindow"]; got != window {
		t.Errorf("autoCompactWindow = %v, want %d", got, window)
	}
	if _, ok := q.agents["b"]["autoCompactWindow"]; ok {
		t.Error("autoCompactWindow should be omitted when nil")
	}
}

// TestContextUsage_UnmarshalsCamelCaseResponse verifies ContextUsage decodes
// the CLI's camelCase get_context_usage response, including the stable row
// ids, plugin ids, paths and MCP instruction shares added in TS SDK v0.3.304.
func TestContextUsage_UnmarshalsCamelCaseResponse(t *testing.T) {
	raw := `{"categories":[{"id":"mcp_instructions","name":"MCP instructions","tokens":12,"color":"x","kind":"used"}],
"totalTokens":100,"maxTokens":200,"rawMaxTokens":250,"percentage":50.5,"model":"m",
"mcpInstructions":[{"serverName":"srv","tokens":12}],
"agents":[{"agentType":"a","source":"plugin","pluginId":"p@mk","path":"/x/a.md","tokens":3}],
"skills":{"totalSkills":1,"includedSkills":1,"tokens":4,"skillFrontmatter":[{"name":"s","source":"plugin","pluginName":"p","pluginId":"p@mk","path":"/x/s/SKILL.md","tokens":4}]}}`
	var u ContextUsage
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatal(err)
	}
	if u.TotalTokens != 100 || u.Categories[0].ID != "mcp_instructions" || u.Categories[0].Kind != "used" {
		t.Errorf("unexpected categories/totals: %+v", u)
	}
	if u.MCPInstructions[0].ServerName != "srv" || u.MCPInstructions[0].Tokens != 12 {
		t.Errorf("unexpected mcpInstructions: %+v", u.MCPInstructions)
	}
	if a := u.Agents[0]; a.PluginID != "p@mk" || a.Path != "/x/a.md" {
		t.Errorf("unexpected agent: %+v", a)
	}
	if s := u.Skills.SkillFrontmatter[0]; s.PluginName != "p" || s.PluginID != "p@mk" || s.Path != "/x/s/SKILL.md" {
		t.Errorf("unexpected skill: %+v", s)
	}
}

// TestContextUsage_UnmarshalsRecommendationsAndFix verifies the
// recommendations and fix fields added in TS SDK v0.3.305.
func TestContextUsage_UnmarshalsRecommendationsAndFix(t *testing.T) {
	raw := `{"totalTokens":1,"recommendations":[{"key":"agent","pct":42.5,"title":"Trim agent","detail":"/effort low"}],
"fix":{"keys":["agent"],"messages":["/effort low","do the rest"]}}`
	var u ContextUsage
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatal(err)
	}
	if r := u.Recommendations[0]; r.Key != "agent" || r.Pct != 42.5 || r.Title != "Trim agent" || r.Detail != "/effort low" {
		t.Errorf("unexpected recommendation: %+v", r)
	}
	if u.Fix == nil || len(u.Fix.Messages) != 2 || u.Fix.Keys[0] != "agent" {
		t.Errorf("unexpected fix: %+v", u.Fix)
	}
}

// TestQueryCloseDoesNotRaceTheReader closes a query from another goroutine
// while its reader is still handling messages. Under -race this reported a
// data race on query.closed until the flag became atomic.
// (https://github.com/Flohs/claude-agent-sdk-go/issues/800)
func TestQueryCloseDoesNotRaceTheReader(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	msg := map[string]any{"type": "rate_limit_event", "rate_limit_info": map[string]any{"status": "allowed"}}
	for i := 0; i < 20; i++ {
		mt.messages <- msg
	}
	time.Sleep(20 * time.Millisecond)

	done := make(chan struct{})
	go func() {
		_ = q.close()
		close(done)
	}()
	// One more message lets the reader see closed and stop, unless close
	// has already cancelled it and closed the mock's channel.
	time.Sleep(20 * time.Millisecond)
	mt.sendIfOpen(msg)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("close did not return")
	}
}

// writtenControlRequest returns the request body of the first control_request
// with the given subtype that mt received, or nil.
func writtenControlRequest(mt *stubResponseTransport, subtype string) map[string]any {
	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()
	for _, w := range written {
		var msg map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(w)), &msg); err != nil {
			continue
		}
		if msg["type"] != "control_request" {
			continue
		}
		if req, ok := msg["request"].(map[string]any); ok && req["subtype"] == subtype {
			return req
		}
	}
	return nil
}

// TestCancelAsyncMessage_SendsMessageUUID verifies the cancel carries the
// message under message_uuid, the field the CLI reads, and reports the CLI's
// cancelled answer. Sent under uuid, the CLI answered cancelled:false and
// still ran the message. (https://github.com/Flohs/claude-agent-sdk-go/issues/802)
func TestCancelAsyncMessage_SendsMessageUUID(t *testing.T) {
	mt := newStubResponseTransport(map[string]any{"cancelled": true})
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	cancelled, err := q.cancelAsyncMessage("msg-1")
	if err != nil {
		t.Fatalf("cancelAsyncMessage failed: %v", err)
	}
	if !cancelled {
		t.Fatal("cancelled = false, want the CLI's true")
	}
	req := writtenControlRequest(mt, "cancel_async_message")
	if req == nil {
		t.Fatal("expected a cancel_async_message control_request")
	}
	if req["message_uuid"] != "msg-1" {
		t.Fatalf("message_uuid = %v, want %q", req["message_uuid"], "msg-1")
	}
	if _, ok := req["uuid"]; ok {
		t.Fatalf("request still carries uuid: %v", req)
	}
}

// TestBackgroundTask_SendsToolUseID verifies the background_tasks request
// carries the tool_use_id and reports the CLI's backgrounded answer, a
// missing one counting as true. (https://github.com/Flohs/claude-agent-sdk-go/issues/810)
func TestBackgroundTask_SendsToolUseID(t *testing.T) {
	for _, tc := range []struct {
		name string
		resp map[string]any
		want bool
	}{
		{"backgrounded", map[string]any{"backgrounded": true}, true},
		{"refused", map[string]any{"backgrounded": false}, false},
		{"no answer field", map[string]any{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mt := newStubResponseTransport(tc.resp)
			q := newQuery(queryConfig{transport: mt})
			q.start()
			defer func() { _ = q.close() }()

			got, err := q.backgroundTask("toolu_1")
			if err != nil {
				t.Fatalf("backgroundTask failed: %v", err)
			}
			if got != tc.want {
				t.Fatalf("backgrounded = %v, want %v", got, tc.want)
			}
			req := writtenControlRequest(mt, "background_tasks")
			if req == nil || req["tool_use_id"] != "toolu_1" {
				t.Fatalf("expected a background_tasks request with tool_use_id, got %v", req)
			}
		})
	}
}

// TestListPermissionRules_WithheldUnmarshals verifies the withheld flag of a
// cut answer is decoded, and is false when absent. Port of TypeScript SDK
// v0.3.324.
func TestListPermissionRules_WithheldUnmarshals(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state map[string]any
		want  bool
	}{
		{"cut", map[string]any{
			"rules":                []any{map[string]any{"behavior": "deny", "source": "session", "rule": "*(withheld)", "editability": "session"}},
			"workspaceDirectories": []any{},
			"originalCwd":          "",
			"managedOnly":          false,
			"withheld":             true,
		}, true},
		{"absent", map[string]any{"rules": []any{}, "workspaceDirectories": []any{}, "originalCwd": "/p", "managedOnly": false}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mt := newStubResponseTransport(map[string]any{"state": tc.state})
			q := newQuery(queryConfig{transport: mt})
			q.start()
			defer func() { _ = q.close() }()
			state, err := q.listPermissionRules()
			if err != nil {
				t.Fatalf("listPermissionRules failed: %v", err)
			}
			if state.Withheld != tc.want {
				t.Errorf("Withheld = %v, want %v", state.Withheld, tc.want)
			}
		})
	}
}

// TestParseUsageDataExperimental_RateLimits verifies that the get_usage
// reply's rate_limits, rate_limits_available and subscription_type are
// parsed, including utilization_precise. Port of TypeScript SDK v0.3.335.
func TestParseUsageDataExperimental_RateLimits(t *testing.T) {
	resp := map[string]any{
		"subscription_type":     "max",
		"rate_limits_available": true,
		"rate_limits": map[string]any{
			"five_hour": map[string]any{
				"utilization":         float64(99),
				"utilization_precise": 99.4,
				"resets_at":           "2026-12-03T18:00:00Z",
			},
			"seven_day": map[string]any{
				"utilization": float64(12),
				"resets_at":   nil,
			},
			"seven_day_opus": nil,
			"seven_day_sonnet": map[string]any{
				"utilization":         nil,
				"utilization_precise": nil,
				"resets_at":           nil,
			},
			"model_scoped": []any{
				map[string]any{
					"display_name":        "Fable",
					"utilization":         float64(40),
					"utilization_precise": 40.2,
					"resets_at":           "2026-12-08T00:00:00Z",
				},
			},
			"extra_usage": map[string]any{
				"is_enabled":    true,
				"monthly_limit": float64(5000),
				"used_credits":  float64(120),
				"utilization":   2.4,
				"currency":      "USD",
			},
		},
	}
	got := parseUsageDataExperimental(resp)
	if got.SubscriptionType == nil || *got.SubscriptionType != "max" {
		t.Errorf("SubscriptionType: got %v", got.SubscriptionType)
	}
	if got.RateLimitsAvailable == nil || !*got.RateLimitsAvailable {
		t.Errorf("RateLimitsAvailable: got %v", got.RateLimitsAvailable)
	}
	rl := got.RateLimits
	if rl == nil {
		t.Fatal("RateLimits: got nil")
	}
	fh := rl.FiveHour
	if fh == nil || fh.Utilization == nil || *fh.Utilization != 99 ||
		fh.UtilizationPrecise == nil || *fh.UtilizationPrecise != 99.4 ||
		fh.ResetsAt == nil || *fh.ResetsAt != "2026-12-03T18:00:00Z" {
		t.Errorf("FiveHour: got %+v", fh)
	}
	sd := rl.SevenDay
	if sd == nil || sd.Utilization == nil || *sd.Utilization != 12 ||
		sd.UtilizationPrecise != nil || sd.ResetsAt != nil {
		t.Errorf("SevenDay: got %+v", sd)
	}
	if ss := rl.SevenDaySonnet; ss == nil || ss.Utilization != nil || ss.UtilizationPrecise != nil || ss.ResetsAt != nil {
		t.Errorf("SevenDaySonnet: want window with nil fields, got %+v", ss)
	}
	if rl.SevenDayOpus != nil || rl.SevenDayOAuthApps != nil {
		t.Errorf("expected nil absent windows, got %+v", rl)
	}
	if len(rl.ModelScoped) != 1 {
		t.Fatalf("ModelScoped: got %+v", rl.ModelScoped)
	}
	ms := rl.ModelScoped[0]
	if ms.DisplayName != "Fable" || ms.UtilizationPrecise == nil || *ms.UtilizationPrecise != 40.2 ||
		ms.ResetsAt == nil || *ms.ResetsAt != "2026-12-08T00:00:00Z" {
		t.Errorf("ModelScoped[0]: got %+v", ms)
	}
	eu := rl.ExtraUsage
	if eu == nil || !eu.IsEnabled || eu.MonthlyLimit == nil || *eu.MonthlyLimit != 5000 ||
		eu.UsedCredits == nil || *eu.UsedCredits != 120 || eu.Currency != "USD" {
		t.Errorf("ExtraUsage: got %+v", eu)
	}
}

// TestParseUsageDataExperimental_NoRateLimits verifies that a reply for an
// API key session (rate_limits null) leaves RateLimits nil, and that an
// empty model_scoped array is kept as an empty, non-nil slice.
func TestParseUsageDataExperimental_NoRateLimits(t *testing.T) {
	got := parseUsageDataExperimental(map[string]any{
		"subscription_type":     nil,
		"rate_limits_available": false,
		"rate_limits":           nil,
	})
	if got.SubscriptionType != nil {
		t.Errorf("SubscriptionType: got %v", *got.SubscriptionType)
	}
	if got.RateLimitsAvailable == nil || *got.RateLimitsAvailable {
		t.Errorf("RateLimitsAvailable: got %v", got.RateLimitsAvailable)
	}
	if got.RateLimits != nil {
		t.Errorf("RateLimits: got %+v", got.RateLimits)
	}

	got = parseUsageDataExperimental(map[string]any{
		"rate_limits": map[string]any{"model_scoped": []any{}},
	})
	if got.RateLimits == nil || got.RateLimits.ModelScoped == nil || len(got.RateLimits.ModelScoped) != 0 {
		t.Errorf("ModelScoped: want empty non-nil slice, got %+v", got.RateLimits)
	}
	if got.RateLimits.FiveHour != nil || got.RateLimits.ExtraUsage != nil {
		t.Errorf("expected nil windows, got %+v", got.RateLimits)
	}
}

func TestHandleCanUseTool_PopulatesNonBlocking(t *testing.T) {
	for _, tc := range []struct {
		name string
		val  any
		want bool
	}{
		{"set", true, true},
		{"absent", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mt := newMockTransport()
			var gotCtx ToolPermissionContext
			q := newQuery(queryConfig{
				transport: mt,
				canUseTool: func(ctx context.Context, toolName string, input map[string]any, permCtx ToolPermissionContext) (PermissionResult, error) {
					gotCtx = permCtx
					return PermissionResultDeny{Message: "no"}, nil
				},
			})
			req := map[string]any{
				"subtype":     "can_use_tool",
				"tool_name":   "Bash",
				"tool_use_id": "tu-nb",
				"input":       map[string]any{},
			}
			if tc.val != nil {
				req["non_blocking"] = tc.val
			}
			q.handleControlRequest(map[string]any{"request_id": "req-nb", "request": req})
			if gotCtx.NonBlocking != tc.want {
				t.Errorf("NonBlocking = %v, want %v", gotCtx.NonBlocking, tc.want)
			}
		})
	}
}

func TestUpdateSettings_SendsProjectConfigSource(t *testing.T) {
	mt := newAutoRespondTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	defer func() { _ = q.close() }()

	if err := q.updateSettings("projectConfig", map[string]any{"hasClaudeMdExternalIncludesApproved": "true"}); err != nil {
		t.Fatalf("updateSettings failed: %v", err)
	}

	mt.mu.Lock()
	written := append([]string(nil), mt.written...)
	mt.mu.Unlock()
	for _, w := range written {
		var msg map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(w)), &msg); err != nil {
			continue
		}
		req, _ := msg["request"].(map[string]any)
		if req["subtype"] != "update_settings" {
			continue
		}
		settings, _ := req["settings"].(map[string]any)
		if req["source"] != "projectConfig" || settings["hasClaudeMdExternalIncludesApproved"] != "true" {
			t.Fatalf("request = %v, want source projectConfig with the approval", req)
		}
		return
	}
	t.Fatalf("no update_settings request written: %v", written)
}
