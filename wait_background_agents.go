package claude

import (
	"context"
	"math"
	"os"
	"strconv"
	"sync"
	"time"
)

// runEndCeilingEnv is Claude Code's own wait for background work once its
// input is closed. With Options.WaitForBackgroundAgents, Client.ReceiveResponse
// bounds its wait between turns by the same value.
const runEndCeilingEnv = "CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS"

// defaultRunEndCeiling is Claude Code's default for runEndCeilingEnv.
const defaultRunEndCeiling = 10 * time.Minute

// maxRunEndCeilingMs is the longest ceiling honored (about 24.8 days), as in
// the TypeScript and Python SDKs.
const maxRunEndCeilingMs = math.MaxInt32

// idleResultGrace is how long Client.ReceiveResponse waits for a turn's
// result after an idle that arrived inside that turn (some Claude Code
// versions send idle just before the result), or for its own prompt to start
// a turn after an idle left over from a background turn.
const idleResultGrace = 5 * time.Second

// runEndCeiling reads CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS as Claude Code
// will see it: env (Options.Env) overrides the process environment. limited
// is false for 0 (no limit). Anything that is not a plain non-negative
// integer falls back to the 10-minute default. Port of Python SDK v0.2.194.
func runEndCeiling(env map[string]string) (ceiling time.Duration, limited bool) {
	raw, ok := env[runEndCeilingEnv]
	if !ok {
		raw, ok = os.LookupEnv(runEndCeilingEnv)
	}
	if !ok {
		return defaultRunEndCeiling, true
	}
	ms, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || ms < 0 {
		return defaultRunEndCeiling, true
	}
	if ms == 0 {
		return 0, false
	}
	return time.Duration(min(ms, maxRunEndCeilingMs)) * time.Millisecond, true
}

// isSessionStateFrame reports whether msg is a system/session_state_changed
// frame.
func isSessionStateFrame(msg map[string]any) bool {
	t, _ := msg["type"].(string)
	s, _ := msg["subtype"].(string)
	return t == "system" && s == "session_state_changed"
}

// isHostOnlyFrame reports whether msg is a session_state_changed frame that
// Claude Code sent only because the SDK asked for it
// (CLAUDE_CODE_SDK_READS_SESSION_STATE). The caller did not opt in to it.
func isHostOnlyFrame(msg map[string]any) bool {
	hostOnly, _ := msg["sdk_host_only"].(bool)
	return hostOnly && isSessionStateFrame(msg)
}

// startsMainTurn reports whether a frame shows a main-thread turn under way:
// the system/init frame that opens every turn, or a main-thread assistant or
// stream_event frame in case the init frame was not seen.
func startsMainTurn(msg map[string]any) bool {
	switch t, _ := msg["type"].(string); t {
	case "system":
		s, _ := msg["subtype"].(string)
		return s == "init"
	case "assistant", "stream_event":
		return msg["parent_tool_use_id"] == nil
	}
	return false
}

// isPromptedResult reports whether a result frame ends a turn the app's own
// prompt started: Claude Code stamps a result with the origin of the input
// that began its turn, none for a prompt the app sent and kind "human" for
// one sent with an origin set. Any other kind is a turn Claude Code started
// itself.
func isPromptedResult(msg map[string]any) bool {
	origin, ok := msg["origin"].(map[string]any)
	if !ok {
		return true
	}
	kind, present := origin["kind"]
	return !present || kind == nil || kind == "human"
}

// queuedTurnCount returns how many of the app's prompts were still queued in
// Claude Code when a result was produced; above 0 means at least one more
// turn, with its own result, follows.
func queuedTurnCount(msg map[string]any) int {
	if n, ok := msg["queued_turn_count"].(float64); ok && n == math.Trunc(n) {
		return int(n)
	}
	if n, ok := msg["queued_turn_count"].(int); ok {
		return n
	}
	return 0
}

// pendingPrompt is a prompt written and not yet answered. finished turns true
// when Claude Code reports it is done with the prompt; the entry then goes at
// the next result or idle, answered or not.
type pendingPrompt struct {
	uuid     string
	finished bool
}

// idleTracker keeps, for Options.WaitForBackgroundAgents, the session state
// as of the last frame a reader took off the stream (not the readMessages
// goroutine's position, which runs ahead) and which of the prompts written
// have been answered. Port of Python SDK v0.2.194 (Query.read_until_idle).
type idleTracker struct {
	mu sync.Mutex
	// consumedState is the state of the last session_state_changed frame
	// consumed; empty until one is.
	consumedState SessionStateChangedState
	// pending holds the uuids of prompts written and not yet answered,
	// oldest first.
	pending        []pendingPrompt
	promptsWritten int
	// writtenAtLastAnswer is promptsWritten when the last result that
	// answered a prompt was consumed.
	writtenAtLastAnswer int
	// resultsListPrompts is true once any result has listed the prompts it
	// answered (user_message_uuids); from then on only those lists count.
	resultsListPrompts bool
	// lastResultAnsweredPrompt reports whether the last result consumed
	// answered a prompt.
	lastResultAnsweredPrompt bool
	// interrupted is true when Client.Interrupt has been called since the
	// last result was consumed.
	interrupted bool
	// promptCh is closed, then replaced, whenever a prompt is recorded, so a
	// reader waiting with a stop check can end before the new prompt's turn.
	promptCh chan struct{}
}

func newIdleTracker() *idleTracker {
	return &idleTracker{promptCh: make(chan struct{})}
}

// stampPrompt gives a user message a new uuid unless it has a non-empty
// string one (Claude Code takes it as the client's id for the message), and
// returns the message to write with that uuid. Messages of other types, and
// messages that start no turn (shouldQuery false), are returned unchanged
// with an empty uuid.
func stampPrompt(message map[string]any) (map[string]any, string) {
	if t, _ := message["type"].(string); t != "user" {
		return message, ""
	}
	if sq, ok := message["shouldQuery"].(bool); ok && !sq {
		return message, ""
	}
	if id, _ := message["uuid"].(string); id != "" {
		return message, id
	}
	stamped := make(map[string]any, len(message)+1)
	for k, v := range message {
		stamped[k] = v
	}
	id := generateUUID()
	stamped["uuid"] = id
	return stamped, id
}

// addPrompt records a prompt about to be written as unanswered.
func (t *idleTracker) addPrompt(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pending = append(t.pending, pendingPrompt{uuid: id})
	t.promptsWritten++
	close(t.promptCh)
	t.promptCh = make(chan struct{})
}

// removePrompt takes back a prompt recorded by addPrompt whose write failed.
func (t *idleTracker) removePrompt(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, p := range t.pending {
		if p.uuid == id {
			t.pending = append(t.pending[:i], t.pending[i+1:]...)
			t.promptsWritten--
			return
		}
	}
}

func (t *idleTracker) setInterrupted() {
	t.mu.Lock()
	t.interrupted = true
	t.mu.Unlock()
}

func (t *idleTracker) promptSignal() <-chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.promptCh
}

// unansweredPrompts counts prompts written that no consumed result has
// answered and Claude Code has not dropped.
func (t *idleTracker) unansweredPrompts() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.pending)
}

func (t *idleTracker) state() SessionStateChangedState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.consumedState
}

func (t *idleTracker) lastAnswered() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastResultAnsweredPrompt
}

func (t *idleTracker) wasInterrupted() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.interrupted
}

// consume updates the tracker for a frame a reader has taken off the stream.
func (t *idleTracker) consume(msg map[string]any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	msgType, _ := msg["type"].(string)
	subtype, _ := msg["subtype"].(string)
	switch {
	case isSessionStateFrame(msg):
		state, _ := msg["state"].(string)
		t.consumedState = SessionStateChangedState(state)
		if t.consumedState != SessionStateChangedStateIdle {
			return
		}
		t.dropFinishedPrompts()
		if !t.resultsListPrompts && t.promptsWritten == t.writtenAtLastAnswer {
			// A CLI whose results name no prompts is idle, and no prompt
			// was written after the last answered result was read: take
			// every earlier prompt as answered. (Once results list their
			// prompts, only the lists count.)
			t.pending = nil
		}
	case msgType == "result":
		t.interrupted = false
		t.accountResult(msg)
	case msgType == "command_lifecycle" || (msgType == "system" && subtype == "command_lifecycle"):
		t.noteFinishedPrompt(msg)
	}
}

// accountResult takes the prompts a result answers off pending. Caller
// holds t.mu.
func (t *idleTracker) accountResult(msg map[string]any) {
	var listed []string
	hasList := false
	if raw, ok := msg["user_message_uuids"].([]any); ok {
		hasList = true
		for _, v := range raw {
			if s, ok := v.(string); ok {
				listed = append(listed, s)
			}
		}
	} else if single, ok := msg["user_message_uuid"].(string); ok {
		hasList = true
		listed = []string{single}
	}

	answered := false
	switch {
	case hasList:
		// Every prompt the turn consumed: a batch merged into it and any
		// prompt folded into it mid-turn.
		t.resultsListPrompts = true
		for _, id := range listed {
			for i, p := range t.pending {
				if p.uuid == id {
					t.pending = append(t.pending[:i], t.pending[i+1:]...)
					answered = true
					break
				}
			}
		}
	case t.resultsListPrompts:
		// This CLI names the prompts each turn answers, so a result naming
		// none answers none of ours.
	default:
		// Older CLIs name no prompts; count one per prompted result.
		answered = isPromptedResult(msg)
		if answered && len(t.pending) > 0 {
			t.pending = t.pending[1:]
		}
	}
	t.lastResultAnsweredPrompt = answered
	if answered {
		t.writtenAtLastAnswer = t.promptsWritten
	}
	t.dropFinishedPrompts()
}

// noteFinishedPrompt marks the prompt a command_lifecycle frame says Claude
// Code is done with. No result names a prompt Claude Code drops, such as one
// a UserPromptSubmit hook blocked mid-turn; left pending, it would end every
// later response at its first result. It goes at the next result or idle,
// not here, because the result naming a prompt taken in mid-turn comes after
// this frame. Caller holds t.mu.
func (t *idleTracker) noteFinishedPrompt(msg map[string]any) {
	id, _ := msg["command_uuid"].(string)
	switch state, _ := msg["state"].(string); state {
	case "completed", "cancelled", "discarded":
	default:
		return
	}
	for i := range t.pending {
		if t.pending[i].uuid == id {
			t.pending[i].finished = true
		}
	}
}

// dropFinishedPrompts removes prompts marked finished. Caller holds t.mu.
func (t *idleTracker) dropFinishedPrompts() {
	kept := t.pending[:0]
	for _, p := range t.pending {
		if !p.finished {
			kept = append(kept, p)
		}
	}
	t.pending = kept
}

// receiveFrame takes the next frame off msgCh and records it with the
// tracker. It returns ok false at the end of the stream, when ctx is done,
// once deadline (if not zero) passes with nothing to read (a frame already
// buffered is returned even past it), or as soon as stop returns true,
// before taking another frame.
func (t *idleTracker) receiveFrame(ctx context.Context, msgCh <-chan map[string]any, deadline time.Time, stop func() bool) (map[string]any, bool) {
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		// Taken before the stop check, so a prompt recorded after the
		// check still wakes the wait below.
		signal := t.promptSignal()
		if stop != nil && stop() {
			return nil, false
		}
		select {
		case msg, ok := <-msgCh:
			return t.took(msg, ok)
		default:
		}
		var timeout <-chan time.Time
		if !deadline.IsZero() {
			d := time.Until(deadline)
			if d <= 0 {
				return nil, false
			}
			if timer == nil {
				timer = time.NewTimer(d)
			} else {
				timer.Reset(d)
			}
			timeout = timer.C
		}
		var wake <-chan struct{}
		if stop != nil {
			wake = signal
		}
		select {
		case msg, ok := <-msgCh:
			return t.took(msg, ok)
		case <-timeout:
			timer = nil
			return nil, false
		case <-wake:
			if timer != nil {
				timer.Stop()
			}
		case <-ctx.Done():
			return nil, false
		}
	}
}

func (t *idleTracker) took(msg map[string]any, ok bool) (map[string]any, bool) {
	if !ok {
		return nil, false
	}
	t.consume(msg)
	return msg, true
}

// receiveUntilIdle is Client.ReceiveResponse with
// Options.WaitForBackgroundAgents set. It sends messages to out until one of
// these ends the wait:
//   - the first result, if Claude Code reports no session state;
//   - a result that answers one of this call's prompts while another prompt
//     is unanswered or queued (that one is the next call's);
//   - a result or an idle read between turns, once Claude Code is idle.
//     Other frames never end the wait, even while the state reads idle;
//   - 5 seconds after an idle, if this call's own prompt has not started a
//     turn by then. Its answer is then the next call's to read;
//   - after Client.Interrupt, an idle with no prompt outstanding, even if
//     this call has read no result;
//   - a later prompt sent after this call has read its own answer (or once a
//     result has been read, if the call began with no prompt outstanding);
//   - the end of the stream, or ctx being done;
//   - CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS passing between turns. The clock
//     restarts at each result, at each running and when the last tracked
//     background agent finishes. It is off during a turn, while Claude Code
//     reports requires_action, and while a background agent the SDK saw
//     start is still running.
//
// Port of Python SDK v0.2.194 (ClaudeSDKClient._receive_until_idle).
func (c *Client) receiveUntilIdle(ctx context.Context, t *idleTracker, msgCh <-chan map[string]any, out chan<- Message) {
	ceiling, limited := runEndCeiling(c.options.Env)
	arm := func() time.Time {
		if !limited {
			return time.Time{}
		}
		return time.Now().Add(ceiling)
	}
	armGrace := func() time.Time {
		d := idleResultGrace
		if limited && ceiling < d {
			d = ceiling
		}
		return time.Now().Add(d)
	}
	agentsRunning := c.q.backgroundAgentsRunning

	// waiting: a result was sent and Claude Code still reports it is busy.
	// turnOpen: a turn started after that result and has not ended; its
	// result ends the wait, not an idle ahead of it.
	// answered: this call has sent the result of one of the app's prompts.
	// After that, or if no prompt was outstanding when the call began, a
	// prompt still unanswered is a later call's.
	// heldForAgent: the ceiling is off because a background agent the SDK
	// saw start has not finished yet.
	var waiting, turnOpen, answered, heldForAgent bool
	hadOwnPrompt := t.unansweredPrompts() > 0
	var deadline time.Time

	laterPromptPending := func() bool {
		return (answered || !hadOwnPrompt) && t.unansweredPrompts() > 0
	}
	betweenTurns := func() time.Time {
		heldForAgent = agentsRunning()
		if heldForAgent || t.state() == SessionStateChangedStateRequiresAction {
			return time.Time{}
		}
		return arm()
	}
	send := func(msg map[string]any) (Message, bool) {
		parsed, err := ParseMessage(msg)
		if err != nil || parsed == nil {
			return nil, true
		}
		select {
		case out <- parsed:
			return parsed, true
		case <-ctx.Done():
			return nil, false
		}
	}

	for {
		var stop func() bool
		if waiting {
			stop = laterPromptPending
		}
		data, ok := t.receiveFrame(ctx, msgCh, deadline, stop)
		if !ok {
			if ctx.Err() == nil && !deadline.IsZero() && !time.Now().Before(deadline) && agentsRunning() {
				// A background agent started as the clock ran out: the
				// ceiling does not cut one off.
				deadline, heldForAgent = time.Time{}, true
				continue
			}
			return // end of stream, ceiling passed, or a new prompt was sent
		}

		if isSessionStateFrame(data) {
			if !isHostOnlyFrame(data) {
				if _, ok := send(data); !ok {
					return
				}
			}
			state := t.state()
			switch {
			case waiting:
				switch {
				case state == SessionStateChangedStateIdle && !turnOpen:
					if answered || t.unansweredPrompts() == 0 {
						return
					}
					// This idle is left over from a background turn: this
					// call's own prompt has yet to start its turn.
					deadline = armGrace()
				case state == SessionStateChangedStateIdle:
					// The open turn's result should follow at once.
					deadline = armGrace()
				case state == SessionStateChangedStateRequiresAction:
					// Claude Code waits for a permission answer or an
					// elicitation, which the ceiling must not cut off.
					deadline = time.Time{}
				case !turnOpen:
					deadline = betweenTurns()
				}
			case t.wasInterrupted() && state == SessionStateChangedStateIdle && t.unansweredPrompts() == 0:
				// Interrupt between turns stops the background agents, and
				// Claude Code then goes idle without another result.
				return
			}
			continue
		}

		if _, ok := send(data); !ok {
			return
		}
		switch msgType, _ := data["type"].(string); {
		case msgType == "result":
			answered = answered || t.lastAnswered()
			state := t.state()
			morePrompts := t.unansweredPrompts() > 0 || queuedTurnCount(data) > 0
			if state == "" || (answered && morePrompts) || (state == SessionStateChangedStateIdle && !morePrompts) {
				return
			}
			// Background work is owed a turn, or this call's own prompt is
			// still queued behind the turn that just ended.
			waiting, turnOpen = true, false
			deadline = betweenTurns()
			if state == SessionStateChangedStateIdle && !agentsRunning() {
				deadline = armGrace()
			}
		case waiting && startsMainTurn(data):
			turnOpen, deadline = true, time.Time{}
		case waiting && !turnOpen && heldForAgent != agentsRunning():
			// A background agent started or finished between turns. The
			// ceiling is off while one runs and starts over in full once
			// none is left, so the turn that handles it is not cut short.
			deadline = betweenTurns()
		}
	}
}
