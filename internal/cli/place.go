package cli

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/abdallah/session-hub/internal/api"
)

// placeFlag is --rex or --rex=SESSION as an api.ParsePlace value.
type placeFlag string

func (p *placeFlag) String() string   { return string(*p) }
func (p *placeFlag) IsBoolFlag() bool { return true } // --rex needs no value

func (p *placeFlag) Set(v string) error {
	place := api.BackendRex
	if v != "true" { // what the flag package passes for a bare --rex
		place += ":" + v
	}
	if _, _, err := api.ParsePlace(place); err != nil {
		return err
	}
	*p = placeFlag(place)
	return nil
}

// checkPlace refuses --rex for a machine the server doesn't list with Rex.
// An older server lists no backends, and would ignore the place and use herdr.
func (e *env) checkPlace(ctx context.Context, machine string, place placeFlag) error {
	if place == "" {
		return nil
	}
	list, err := e.machines.ListMachines(ctx)
	if err != nil {
		return fmt.Errorf("%s", errText(err))
	}
	i := slices.IndexFunc(list, func(m api.Machine) bool { return m.Name == machine })
	switch {
	case i < 0:
		return fmt.Errorf("--rex: no machine named %s", clean(machine, 0))
	case !slices.Contains(list[i].Backends, api.BackendRex):
		have := "no terminal backends"
		if len(list[i].Backends) > 0 {
			have = "only " + clean(strings.Join(list[i].Backends, ", "), 0)
		}
		return fmt.Errorf("--rex: the server lists %s for %s; start Rex there and wait a minute, or upgrade sessionhub on the server and on %s",
			have, clean(machine, 0), clean(machine, 0))
	}
	return nil
}
