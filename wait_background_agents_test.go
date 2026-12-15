package claude

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// newIdleTestClient returns a connected-looking Client whose query reads
// until idle (Options.WaitForBackgroundAgents), fed by mt.
func newIdleTestClient(t *testing.T, env map[string]string) (*Client, *mockTransport) {
	t.Helper()
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt, readUntilIdle: true})
	q.start()
	return &Client{q: q, transport: mt, options: &Options{WaitForBackgroundAgents: true, Env: env}}, mt
}

// lastPromptUUID returns the uuid of the last user message written.
func lastPromptUUID(t *testing.T, mt *mockTransport) string {
	t.Helper()
	mt.mu.Lock()
	defer mt.mu.Unlock()
	for i := len(mt.written) - 1; i >= 0; i-- {
		var msg map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(mt.written[i])), &msg); err != nil {
			continue
		}
		if msg["type"] == "user" {
			id, _ := msg["uuid"].(string)
			return id
		}
	}
	t.Fatal("no user message written")
	return ""
}

// collect reads a response to its end, failing after timeout.
func collect(t *testing.T, ch <-chan Message, timeout time.Duration) []Message {
	t.Helper()
	var got []Message
	deadline := time.After(timeout)
	for {
		select {
		case m, ok := <-ch:
			if !ok {
				return got
			}
			got = append(got, m)
		case <-deadline:
			t.Fatalf("response did not end within %v; got %d messages", timeout, len(got))
		}
	}
}

func countResults(msgs []Message) int {
	n := 0
	for _, m := range msgs {
		if _, ok := m.(*ResultMessage); ok {
			n++
		}
	}
	return n
}

func hostState(state string) map[string]any {
	return map[string]any{"type": "system", "subtype": "session_state_changed", "state": state, "sdk_host_only": true}
}

func resultFor(uuids ...string) map[string]any {
	msg := map[string]any{"type": "result", "subtype": "success", "session_id": "s"}
	if len(uuids) > 0 {
		list := make([]any, len(uuids))
		for i, u := range uuids {
			list[i] = u
		}
		msg["user_message_uuids"] = list
		msg["user_message_uuid"] = uuids[len(uuids)-1]
	}
	return msg
}

func initFrame() map[string]any {
	return map[string]any{"type": "system", "subtype": "init", "session_id": "s"}
}

// TestWaitForBackgroundAgents_ReadsThroughBackgroundTurn verifies that
// ReceiveResponse goes on past the result of the app's prompt while a
// background agent runs, delivers the turn Claude runs when it finishes, and
// ends at idle, without delivering the SDK's own session-state frames.
func TestWaitForBackgroundAgents_ReadsThroughBackgroundTurn(t *testing.T) {
	c, mt := newIdleTestClient(t, nil)
	if err := c.SendQuery(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	id := lastPromptUUID(t, mt)
	if id == "" {
		t.Fatal("prompt was written without a uuid")
	}

	mt.messages <- hostState("running")
	mt.messages <- initFrame()
	mt.messages <- map[string]any{"type": "system", "subtype": "task_started", "task_id": "a1", "task_type": "local_agent"}
	mt.messages <- resultFor(id)
	mt.messages <- map[string]any{"type": "system", "subtype": "task_notification", "task_id": "a1", "status": "completed"}
	mt.messages <- initFrame()
	bg := resultFor()
	bg["origin"] = map[string]any{"kind": "task-notification"}
	mt.messages <- bg
	mt.messages <- hostState("idle")

	got := collect(t, c.ReceiveResponse(context.Background()), 2*time.Second)
	if n := countResults(got); n != 2 {
		t.Fatalf("got %d results, want 2 (the prompt's and the background turn's)", n)
	}
	for _, m := range got {
		if _, ok := m.(*SessionStateChangedMessage); ok {
			t.Fatalf("host-only session state frame was delivered: %+v", m)
		}
	}
	if n := c.q.idle.unansweredPrompts(); n != 0 {
		t.Fatalf("unanswered prompts = %d, want 0", n)
	}
}

// TestWaitForBackgroundAgents_NoSessionStateEndsAtResult verifies that a CLI
// that reports no session state ends the response at the first result.
func TestWaitForBackgroundAgents_NoSessionStateEndsAtResult(t *testing.T) {
	c, mt := newIdleTestClient(t, nil)
	if err := c.SendQuery(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	mt.messages <- resultFor(lastPromptUUID(t, mt))
	got := collect(t, c.ReceiveResponse(context.Background()), time.Second)
	if n := countResults(got); n != 1 {
		t.Fatalf("got %d results, want 1", n)
	}
}

// TestWaitForBackgroundAgents_IdleAtResultEnds verifies that a result read
// while Claude Code already reports idle ends the response.
func TestWaitForBackgroundAgents_IdleAtResultEnds(t *testing.T) {
	c, mt := newIdleTestClient(t, nil)
	if err := c.SendQuery(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	mt.messages <- hostState("running")
	mt.messages <- hostState("idle")
	mt.messages <- resultFor(lastPromptUUID(t, mt))
	got := collect(t, c.ReceiveResponse(context.Background()), time.Second)
	if n := countResults(got); n != 1 {
		t.Fatalf("got %d results, want 1", n)
	}
}

// TestWaitForBackgroundAgents_CeilingEndsWait verifies that
// CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS from Options.Env ends a wait between
// turns when no background agent is tracked.
func TestWaitForBackgroundAgents_CeilingEndsWait(t *testing.T) {
	c, mt := newIdleTestClient(t, map[string]string{runEndCeilingEnv: "50"})
	if err := c.SendQuery(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	mt.messages <- hostState("running")
	mt.messages <- resultFor(lastPromptUUID(t, mt))
	start := time.Now()
	got := collect(t, c.ReceiveResponse(context.Background()), 2*time.Second)
	if n := countResults(got); n != 1 {
		t.Fatalf("got %d results, want 1", n)
	}
	if time.Since(start) < 40*time.Millisecond {
		t.Fatalf("response ended after %v, before the 50ms ceiling", time.Since(start))
	}
}

// TestWaitForBackgroundAgents_AgentHoldsCeiling verifies that the ceiling
// does not end the wait while a background agent the SDK saw start is still
// running, and that the response then ends at idle.
func TestWaitForBackgroundAgents_AgentHoldsCeiling(t *testing.T) {
	c, mt := newIdleTestClient(t, map[string]string{runEndCeilingEnv: "20"})
	if err := c.SendQuery(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	mt.messages <- hostState("running")
	mt.messages <- map[string]any{"type": "system", "subtype": "task_started", "task_id": "a1", "task_type": "local_agent"}
	mt.messages <- resultFor(lastPromptUUID(t, mt))

	ch := c.ReceiveResponse(context.Background())
	go func() {
		time.Sleep(150 * time.Millisecond)
		mt.messages <- map[string]any{"type": "system", "subtype": "task_notification", "task_id": "a1", "status": "completed"}
		mt.messages <- initFrame()
		mt.messages <- resultFor()
		mt.messages <- hostState("idle")
	}()
	got := collect(t, ch, 2*time.Second)
	if n := countResults(got); n != 2 {
		t.Fatalf("got %d results, want 2: the ceiling cut the wait short while an agent ran", n)
	}
}

// TestWaitForBackgroundAgents_LaterPromptEndsWait verifies that sending
// another prompt after this call has its answer ends the wait, leaving the
// rest to the next call.
func TestWaitForBackgroundAgents_LaterPromptEndsWait(t *testing.T) {
	c, mt := newIdleTestClient(t, map[string]string{runEndCeilingEnv: "0"})
	ctx := context.Background()
	if err := c.SendQuery(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	mt.messages <- hostState("running")
	mt.messages <- resultFor(lastPromptUUID(t, mt))

	ch := c.ReceiveResponse(ctx)
	var first []Message
	select {
	case m := <-ch:
		first = append(first, m)
	case <-time.After(time.Second):
		t.Fatal("no result delivered")
	}
	if err := c.SendQuery(ctx, "second"); err != nil {
		t.Fatal(err)
	}
	first = append(first, collect(t, ch, time.Second)...)
	if n := countResults(first); n != 1 {
		t.Fatalf("first response held %d results, want 1", n)
	}

	second := lastPromptUUID(t, mt)
	mt.messages <- resultFor(second)
	mt.messages <- hostState("idle")
	got := collect(t, c.ReceiveResponse(ctx), time.Second)
	if n := countResults(got); n != 1 {
		t.Fatalf("second response held %d results, want 1", n)
	}
}

// TestWaitForBackgroundAgents_InterruptEndsAtIdle verifies that after an
// interrupt between turns, an idle with no prompt outstanding ends a
// response that has read no result.
func TestWaitForBackgroundAgents_InterruptEndsAtIdle(t *testing.T) {
	c, mt := newIdleTestClient(t, nil)
	c.q.idle.setInterrupted()
	mt.messages <- hostState("running")
	mt.messages <- hostState("idle")
	got := collect(t, c.ReceiveResponse(context.Background()), time.Second)
	if n := countResults(got); n != 0 {
		t.Fatalf("got %d results, want 0", n)
	}
}

// TestWaitForBackgroundAgents_OlderCLICountsPromptedResults verifies that
// with results that name no prompts, a prompted result answers the oldest
// pending prompt and a result of a turn Claude Code started does not.
func TestWaitForBackgroundAgents_OlderCLICountsPromptedResults(t *testing.T) {
	tr := newIdleTracker()
	tr.addPrompt("p1")
	bg := resultFor()
	bg["origin"] = map[string]any{"kind": "task-notification"}
	tr.consume(bg)
	if tr.unansweredPrompts() != 1 || tr.lastAnswered() {
		t.Fatalf("background result answered a prompt")
	}
	human := resultFor()
	human["origin"] = map[string]any{"kind": "human"}
	tr.consume(human)
	if tr.unansweredPrompts() != 0 || !tr.lastAnswered() {
		t.Fatalf("prompted result did not answer the prompt")
	}
}

// TestIdleTracker_ListedResultsOnlyCount verifies that once a result has
// listed its prompts, a result naming none answers none.
func TestIdleTracker_ListedResultsOnlyCount(t *testing.T) {
	tr := newIdleTracker()
	tr.addPrompt("p1")
	tr.addPrompt("p2")
	tr.consume(resultFor("p1"))
	if tr.unansweredPrompts() != 1 {
		t.Fatalf("unanswered = %d, want 1", tr.unansweredPrompts())
	}
	tr.consume(resultFor())
	if tr.unansweredPrompts() != 1 || tr.lastAnswered() {
		t.Fatal("an unlisted result answered a prompt after results began listing them")
	}
}

// TestIdleTracker_DroppedPromptGoesAtIdle verifies that a prompt Claude Code
// reports done with (command_lifecycle) but no result names is removed at
// the next idle.
func TestIdleTracker_DroppedPromptGoesAtIdle(t *testing.T) {
	tr := newIdleTracker()
	tr.addPrompt("p1")
	tr.consume(resultFor("other"))
	tr.consume(map[string]any{"type": "command_lifecycle", "command_uuid": "p1", "state": "discarded"})
	if tr.unansweredPrompts() != 1 {
		t.Fatal("prompt removed before the next result or idle")
	}
	tr.consume(map[string]any{"type": "system", "subtype": "session_state_changed", "state": "idle"})
	if tr.unansweredPrompts() != 0 {
		t.Fatalf("unanswered = %d, want 0 after idle", tr.unansweredPrompts())
	}
}

// TestStampPrompt verifies that a prompt keeps a uuid the caller set, gets a
// new one otherwise, and that messages starting no turn are left alone.
func TestStampPrompt(t *testing.T) {
	msg, id := stampPrompt(map[string]any{"type": "user", "uuid": "mine"})
	if id != "mine" || msg["uuid"] != "mine" {
		t.Fatalf("caller's uuid not kept: %v %q", msg, id)
	}
	orig := map[string]any{"type": "user"}
	msg, id = stampPrompt(orig)
	if id == "" || msg["uuid"] != id {
		t.Fatalf("no uuid stamped: %v %q", msg, id)
	}
	if _, mutated := orig["uuid"]; mutated {
		t.Fatal("stampPrompt changed the caller's map")
	}
	if _, id = stampPrompt(map[string]any{"type": "user", "shouldQuery": false}); id != "" {
		t.Fatal("a message with shouldQuery false was tracked")
	}
}

// TestSendQuery_NoUUIDWithoutWait verifies prompts are written unchanged
// when WaitForBackgroundAgents is off.
func TestSendQuery_NoUUIDWithoutWait(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})
	c := &Client{q: q, transport: mt, options: &Options{}}
	if err := c.SendQuery(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if id := lastPromptUUID(t, mt); id != "" {
		t.Fatalf("prompt got uuid %q without WaitForBackgroundAgents", id)
	}
}

// TestReceiveMessages_HidesHostOnlyWithWait verifies ReceiveMessages hides
// host-only frames that WaitForBackgroundAgents keeps on the stream.
func TestReceiveMessages_HidesHostOnlyWithWait(t *testing.T) {
	c, mt := newIdleTestClient(t, nil)
	mt.messages <- hostState("running")
	mt.messages <- resultFor()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	select {
	case m := <-c.ReceiveMessages(ctx):
		if _, ok := m.(*ResultMessage); !ok {
			t.Fatalf("first message = %T, want the result", m)
		}
	case <-time.After(time.Second):
		t.Fatal("no message delivered")
	}
	if c.q.idle.state() != SessionStateChangedStateRunning {
		t.Fatalf("consumed state = %q, want running", c.q.idle.state())
	}
}

// TestRunEndCeiling verifies CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS parsing.
func TestRunEndCeiling(t *testing.T) {
	t.Setenv(runEndCeilingEnv, "1234")
	cases := []struct {
		env     map[string]string
		want    time.Duration
		limited bool
	}{
		{nil, 1234 * time.Millisecond, true},
		{map[string]string{runEndCeilingEnv: "0"}, 0, false},
		{map[string]string{runEndCeilingEnv: "5"}, 5 * time.Millisecond, true},
		{map[string]string{runEndCeilingEnv: "-1"}, defaultRunEndCeiling, true},
		{map[string]string{runEndCeilingEnv: "1e6"}, defaultRunEndCeiling, true},
		{map[string]string{runEndCeilingEnv: "99999999999"}, maxRunEndCeilingMs * time.Millisecond, true},
	}
	for _, tc := range cases {
		got, limited := runEndCeiling(tc.env)
		if got != tc.want || limited != tc.limited {
			t.Errorf("runEndCeiling(%v) = %v, %v; want %v, %v", tc.env, got, limited, tc.want, tc.limited)
		}
	}
}
