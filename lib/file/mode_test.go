package file

import "testing"

func TestIsUserTunnelMode(t *testing.T) {
	for _, m := range []string{"tcp", "udp", "httpProxy", "socks5", "secret", "p2p", "file"} {
		if !IsUserTunnelMode(m) {
			t.Errorf("%q should be allowed", m)
		}
	}
	// webServer/httpHostServer are internal singletons that os.Exit when their
	// port is taken; tcpTrans is not offered by the web UI or npc.
	for _, m := range []string{"webServer", "httpHostServer", "tcpTrans", "", "TCP", "tcp ", "unix"} {
		if IsUserTunnelMode(m) {
			t.Errorf("%q should be rejected", m)
		}
	}
}
