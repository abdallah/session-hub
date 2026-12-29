package netinfo

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSSHDPorts(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sshd_config")
	os.WriteFile(p, []byte("# Port 1\nPort 2200\nport 22\nPermitRootLogin no\n"), 0o600)
	if got := sshdPorts(p); !slices.Equal(got, []int{22, 2200, 2222}) {
		t.Errorf("ports %v", got)
	}
}

// serve answers every connection with banner and returns the port.
func serve(t *testing.T, banner string) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Write([]byte(banner))
			c.Close()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func TestListening(t *testing.T) {
	if !listening(serve(t, "SSH-2.0-test\r\n")) {
		t.Error("an SSH banner is not listening")
	}
	if listening(serve(t, "HTTP/1.1 400\r\n")) {
		t.Error("a non-SSH server counts as sshd")
	}
}

func TestCollect(t *testing.T) {
	n := Collect()
	if n.Hostname == "" || n.Addrs == nil || n.SSHPorts == nil {
		t.Errorf("Collect() = %+v", n)
	}
}

// The server takes interface names like host names; Windows has others.
func TestIfaceName(t *testing.T) {
	for in, want := range map[string]string{
		"eth0": "eth0", "br0.12": "br0.12", "Wi-Fi": "Wi-Fi",
		"Local Area Connection* 2":                    "Local-Area-Connection-2",
		"vEthernet (WSL (Hyper-V firewall)) extended": "vEthernet-WSL-Hyper-V-firewall-e",
		"以太网": "net",
	} {
		if got := ifaceName(in); got != want {
			t.Errorf("ifaceName(%q) = %q, want %q", in, got, want)
		}
	}
}
