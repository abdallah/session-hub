package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/abdallah/session-hub/internal/api"
	"github.com/abdallah/session-hub/internal/client"
)

const machinesUsage = `usage: sessionhub machines [--json]`

type machinesAPI interface {
	ListMachines(ctx context.Context) ([]api.Machine, error)
}

var _ machinesAPI = (*client.Client)(nil)

// RunMachines implements `sessionhub machines`: each machine and how to reach
// it, as its watcher last reported.
func RunMachines(ctx context.Context, args []string) error {
	e, err := defaultEnv()
	if err != nil {
		return err
	}
	return e.machinesCmd(ctx, args)
}

func (e *env) machinesCmd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("sessionhub machines", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "print the machines as JSON")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return fmt.Errorf("machines: unexpected arguments\n%s", machinesUsage)
	}
	list, err := e.machines.ListMachines(ctx)
	if err != nil {
		return fmt.Errorf("machines: %w", err)
	}
	if *asJSON {
		b, err := json.Marshal(list)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(e.out, "%s\n", b)
		return err
	}
	tw := tabwriter.NewWriter(e.out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "MACHINE\tONLINE\tSSH HOST\tHOSTNAME\tADDRESSES\tSSHD\tREPORTED")
	for _, m := range list {
		online := "no"
		if m.Online {
			online = "yes"
		}
		host, addrs, ports, reported := "-", "-", "-", "never"
		if n := m.Net; n != nil {
			host = clean(n.Hostname, 40)
			if n.WSL {
				host += " (WSL)"
			}
			var as []string
			for _, a := range n.Addrs {
				as = append(as, clean(a.Iface, 16)+" "+clean(a.IP, 40))
			}
			if len(as) > 0 {
				addrs = strings.Join(as, ", ")
			}
			var ps []string
			for _, p := range n.SSHPorts {
				ps = append(ps, strconv.Itoa(p))
			}
			if len(ps) > 0 {
				ports = strings.Join(ps, ",")
			} else {
				ports = "none"
			}
			reported = age(e.now(), n.At) + " ago"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", clean(m.Name, 40), online, clean(m.SSHHost, 60), host, addrs, ports, reported)
	}
	return tw.Flush()
}
