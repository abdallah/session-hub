package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/abdallah/session-hub/internal/api"
)

// rexMachines: tower runs Rex, bluebox reported herdr only, and old is on a
// server or watcher that reports nothing.
var rexMachines = fakeMachines{
	{Name: "tower", Backends: []string{api.BackendHerdr, api.BackendRex}},
	{Name: "bluebox", Backends: []string{api.BackendHerdr}},
	{Name: "old"},
}

func TestRexOption(t *testing.T) {
	id := session().ID
	for _, c := range []struct {
		args        []string
		move, start string // what is created, "" for a refusal
	}{
		{[]string{"tower", "--rex"}, id + " tower rex", "tower|/d||rex"},
		{[]string{"--rex", "tower"}, id + " tower rex", "tower|/d||rex"},
		{[]string{"tower", "--rex=quiet-valley"}, id + " tower rex:quiet-valley", "tower|/d||rex:quiet-valley"},
		{[]string{"tower"}, id + " tower", "tower|/d|"},
		{[]string{"tower", "--rex="}, "", ""},
		{[]string{"bluebox", "--rex"}, "", ""},
		{[]string{"old", "--rex"}, "", ""},
		{[]string{"nosuch", "--rex"}, "", ""},
		{[]string{"cloud", "--rex"}, "", ""},
	} {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			m := &fakeMoves{detail: session(), states: []api.Move{state(api.MoveDone, nil)}}
			_, err := runMove(t, m, append([]string{"3f2a"}, c.args...)...)
			if got := strings.Join(m.created, ","); got != c.move || (err != nil) != (c.move == "") {
				t.Errorf("move created %q, err %v; want %q", got, err, c.move)
			}
			s := &fakeStarts{states: []api.StartRequest{startState(api.ControlDone, nil)}}
			_, err = runStart(t, s, append(slices.Clone(c.args), "--dir", "/d")...)
			if got := strings.Join(s.created, ","); got != c.start || (err != nil) != (c.start == "") {
				t.Errorf("start created %q, err %v; want %q", got, err, c.start)
			}
		})
	}
}
