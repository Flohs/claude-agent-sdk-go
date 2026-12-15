package claude

import (
	"context"
	"testing"
	"time"
)

// TestReceiveResponse_SecondCallGetsLaterMessages verifies that a message
// arriving after one ReceiveResponse has returned reaches the next call. Each
// call used to leave a forwarder goroutine draining the query's messages
// into a channel nobody read, so the second response lost its result.
func TestReceiveResponse_SecondCallGetsLaterMessages(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})
	q.start()
	c := &Client{q: q, transport: mt, options: &Options{}}
	ctx := context.Background()

	for turn := 1; turn <= 3; turn++ {
		mt.messages <- map[string]any{"type": "assistant", "message": map[string]any{"content": []any{}, "model": "m"}}
		mt.messages <- map[string]any{"type": "result", "subtype": "success", "session_id": "s", "num_turns": float64(turn)}
		var got *ResultMessage
		timeout := time.After(time.Second)
		ch := c.ReceiveResponse(ctx)
	loop:
		for {
			select {
			case m, ok := <-ch:
				if !ok {
					break loop
				}
				if r, isResult := m.(*ResultMessage); isResult {
					got = r
				}
			case <-timeout:
				t.Fatalf("turn %d: timed out waiting for the response", turn)
			}
		}
		if got == nil || got.NumTurns != turn {
			t.Fatalf("turn %d: result = %+v, want NumTurns %d", turn, got, turn)
		}
		// Let any leftover reader run before the next turn's messages arrive.
		time.Sleep(20 * time.Millisecond)
	}
}

// TestReceiveMessages_SameChannel verifies that receiveMessages hands every
// caller one shared stream.
func TestReceiveMessages_SameChannel(t *testing.T) {
	mt := newMockTransport()
	q := newQuery(queryConfig{transport: mt})
	first := q.receiveMessages()
	second := q.receiveMessages()
	if first != second {
		t.Fatal("receiveMessages returned different channels")
	}
}
