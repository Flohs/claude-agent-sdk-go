package claude

import (
	"slices"
	"testing"
)

func TestBuildCommand_ContinueWithSessionStore(t *testing.T) {
	for _, tc := range []struct {
		name  string
		opts  *Options
		wants bool
	}{
		{"without a store", &Options{ContinueConversation: true}, true},
		{"with a store", &Options{ContinueConversation: true, SessionStore: NewInMemorySessionStore()}, false},
		{"not continuing", &Options{SessionStore: NewInMemorySessionStore()}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := &SubprocessTransport{cliPath: "claude", options: tc.opts}
			if got := slices.Contains(tr.buildCommand(), "--continue"); got != tc.wants {
				t.Errorf("--continue present = %v, want %v", got, tc.wants)
			}
		})
	}
}
