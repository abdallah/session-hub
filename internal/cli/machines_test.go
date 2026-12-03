package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/abdallah/session-hub/internal/api"
)

type fakeMachines []api.Machine

func (f fakeMachines) ListMachines(context.Context) ([]api.Machine, error) { return f, nil }

func TestMachines(t *testing.T) {
	list := fakeMachines{
		{Name: "blu", SSHHost: "wsl.deeb.me", Online: true, Net: &api.MachineNet{Hostname: "blu", WSL: true,
			Addrs: []api.MachineAddr{{Iface: "eth2", IP: "192.168.1.125"}}, SSHPorts: []int{22}, At: now.Add(-2 * time.Minute)}},
		{Name: "mac", SSHHost: "192.168.1.131"},
	}
	var out bytes.Buffer
	e := &env{machines: list, out: &out, now: func() time.Time { return now }}
	if err := e.machinesCmd(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"blu (WSL)", "eth2 192.168.1.125", "wsl.deeb.me", "2m ago", "never"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	out.Reset()
	if err := e.machinesCmd(context.Background(), []string{"--json"}); err != nil || !strings.Contains(out.String(), `"ssh_ports":[22]`) {
		t.Errorf("json: %v %s", err, out.String())
	}
}
