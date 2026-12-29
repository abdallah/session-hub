package store

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/abdallah/session-hub/internal/api"
)

// A place is refused where the machine has no Rex, before anything is
// created, and reaches the target's claim otherwise.
func TestPlace(t *testing.T) {
	e := newControlEnv(t)
	ctx := context.Background()
	e.moveReady(moveSID)
	in := api.StartIn{Dir: "~/Code/app", Place: "rex:work"}

	for _, backends := range [][]string{nil, {api.BackendHerdr}} {
		if backends != nil { // nil: the watcher never reported
			if err := e.s.SetBackends(ctx, e.bluebox.ID, backends); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := e.s.CreateMove(ctx, moveSID, "bluebox", "rex", "web:phone"); !errors.Is(err, ErrNotControllable) {
			t.Errorf("move with backends %v: %v, want ErrNotControllable", backends, err)
		}
		if _, err := e.s.CreateStart(ctx, "bluebox", in, "web:phone"); !errors.Is(err, ErrNotControllable) {
			t.Errorf("start with backends %v: %v, want ErrNotControllable", backends, err)
		}
	}
	if err := e.s.SetBackends(ctx, e.bluebox.ID, []string{api.BackendHerdr, api.BackendRex}); err != nil {
		t.Fatal(err)
	}
	list, err := e.s.ListMachines(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range list {
		if m.Name == "bluebox" && !slices.Equal(m.Backends, []string{api.BackendHerdr, api.BackendRex}) {
			t.Errorf("listed backends %v", m.Backends)
		}
	}
	for _, c := range [][2]string{{"bluebox", "tmux"}, {"bluebox", "rex:"}, {api.MoveCloud, "rex"}} {
		if _, err := e.s.CreateMove(ctx, moveSID, c[0], c[1], "web:phone"); !errors.Is(err, ErrInvalid) {
			t.Errorf("move to %s at %q: %v, want ErrInvalid", c[0], c[1], err)
		}
	}
	if _, err := e.s.CreateStart(ctx, "bluebox", in, "web:phone"); err != nil {
		t.Fatal(err)
	}
	if cl, ok, err := e.s.ClaimStart(ctx, e.bluebox.ID); err != nil || !ok || cl.Start.Place != "rex:work" {
		t.Errorf("start claim %+v, %v, %v", cl.Start, ok, err)
	}
	mv, err := e.s.CreateMove(ctx, moveSID, "bluebox", "rex:work", "web:phone")
	if err != nil || mv.Place != "rex:work" {
		t.Fatalf("move %+v, %v", mv, err)
	}
	if cl, ok, err := e.s.ClaimMove(ctx, e.tower.ID); err != nil || !ok || cl.Move.Place != "rex:work" {
		t.Errorf("move claim %+v, %v, %v", cl.Move, ok, err)
	}
}
