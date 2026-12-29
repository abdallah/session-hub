package resume

import (
	"context"
	"testing"

	"github.com/abdallah/session-hub/internal/herdr"
)

// A new pane's shell can still be loading when Claude is started in it.
func TestStartInNewPaneWaitsForShell(t *testing.T) {
	for name, tc := range map[string]struct {
		busy  int    // refusals with code before herdr accepts
		code  string // the refusal
		ok    bool
		calls int // 0: more than one
	}{
		"shell ready":        {0, "", true, 1},
		"shell loads slowly": {3, "agent_pane_busy", true, 4},
		"never ready":        {1 << 30, "agent_pane_busy", false, 0},
		"another error":      {1 << 30, "internal_error", false, 1},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			f := newFakeHerdr(t, func(m string, _ map[string]any) (any, string) {
				calls++
				if calls <= tc.busy {
					return nil, tc.code
				}
				return map[string]any{"type": "agent_started"}, ""
			})
			h, err := herdr.Dial(f.path)
			if err != nil {
				t.Fatal(err)
			}
			err = startInNewPane(context.Background(), h, herdr.AgentStartParams{Kind: "claude", PaneID: "w9:p1"}, fastControl(f.path))
			if (err == nil) != tc.ok || tc.calls > 0 && calls != tc.calls || tc.calls == 0 && calls < 2 {
				t.Errorf("%d calls, error %v", calls, err)
			}
		})
	}
}
