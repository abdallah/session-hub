// Package netinfo collects how to reach this machine: its hostname, its
// IPv4 addresses, and the sshd ports that accept a connection.
package netinfo

import (
	"bufio"
	"io"
	"net"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/abdallah/session-hub/internal/api"
)

// skipIface matches container and VM bridge interfaces, whose addresses
// reach nothing outside the machine.
func skipIface(name string) bool {
	for _, p := range []string{"docker", "br-", "veth", "virbr", "cni", "flannel", "vmnet", "utun", "awdl", "llw"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

var notIface = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// ifaceName is name in the characters and length the server takes. Windows
// has names such as "Local Area Connection* 2".
func ifaceName(name string) string {
	name = strings.Trim(notIface.ReplaceAllString(name, "-"), "-._")
	if name == "" {
		return "net"
	}
	return name[:min(len(name), 32)]
}

// Collect reads the machine's network facts. Failures leave fields empty.
func Collect() api.MachineNet {
	n := api.MachineNet{Addrs: []api.MachineAddr{}, SSHPorts: []int{}}
	if h, err := os.Hostname(); err == nil {
		n.Hostname = h
	}
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || skipIface(ifc.Name) {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLinkLocalUnicast() {
				n.Addrs = append(n.Addrs, api.MachineAddr{Iface: ifaceName(ifc.Name), IP: ipn.IP.String()})
			}
		}
	}
	if len(n.Addrs) > 16 {
		n.Addrs = n.Addrs[:16]
	}
	for _, p := range sshdPorts("/etc/ssh/sshd_config") {
		if listening(p) {
			n.SSHPorts = append(n.SSHPorts, p)
		}
	}
	if b, err := os.ReadFile("/proc/version"); err == nil {
		n.WSL = strings.Contains(strings.ToLower(string(b)), "microsoft")
	}
	return n
}

// sshdPorts is the Port lines of sshd_config at path, plus 22 and 2222,
// the ports this setup uses. shortcut: Include files are not read; add
// them if a machine moves its Port line into sshd_config.d.
func sshdPorts(path string) []int {
	ports := []int{22, 2222}
	if f, err := os.Open(path); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fs := strings.Fields(sc.Text())
			if len(fs) == 2 && strings.EqualFold(fs[0], "Port") {
				if p, err := strconv.Atoi(fs[1]); err == nil && p > 0 && p < 65536 {
					ports = append(ports, p)
				}
			}
		}
	}
	slices.Sort(ports)
	ports = slices.Compact(ports)
	if len(ports) > 8 {
		ports = ports[:8]
	}
	return ports
}

// listening reports whether port answers with an SSH banner on localhost.
func listening(port int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
	if err != nil {
		return false
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	b := make([]byte, 4)
	_, err = io.ReadFull(c, b)
	return err == nil && string(b) == "SSH-"
}
