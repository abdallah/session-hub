package store

import (
	"context"
	"errors"
	"testing"

	"github.com/abdallah/session-hub/internal/api"
)

func TestSetMachineNet(t *testing.T) {
	e := newControlEnv(t)
	ctx := context.Background()
	n := api.MachineNet{Hostname: "tower", Addrs: []api.MachineAddr{{Iface: "eth0", IP: "192.168.1.9"}}, SSHPorts: []int{22}, WSL: true}
	if err := e.s.SetMachineNet(ctx, e.tower.ID, n); err != nil {
		t.Fatal(err)
	}
	list, err := e.s.ListMachines(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got *api.MachineNet
	for _, m := range list {
		if m.Name == e.tower.Name {
			got = m.Net
		}
	}
	if got == nil || got.Hostname != "tower" || got.Addrs[0].IP != "192.168.1.9" || got.SSHPorts[0] != 22 || !got.WSL || got.At.IsZero() {
		t.Errorf("stored net %+v", got)
	}
	for name, bad := range map[string]api.MachineNet{
		"bad ip":    {Addrs: []api.MachineAddr{{Iface: "eth0", IP: "not-an-ip"}}},
		"bad iface": {Addrs: []api.MachineAddr{{Iface: "eth0; rm", IP: "10.0.0.1"}}},
		"bad port":  {SSHPorts: []int{70000}},
		"bad host":  {Hostname: "a b"},
		"too many":  {SSHPorts: []int{1, 2, 3, 4, 5, 6, 7, 8, 9}},
	} {
		if err := e.s.SetMachineNet(ctx, e.tower.ID, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err %v, want ErrInvalid", name, err)
		}
	}
}
