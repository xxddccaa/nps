package bridge

import (
	"strconv"
	"strings"
	"testing"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/file"
)

func TestConfigChannelRegistersClientHostAndTask(t *testing.T) {
	tb := newTestBridge(t)
	pub := newPubClient(t, "cfg-pub-key-1")
	npc := tb.startConfig(t, true, pub)

	created := npc.registerClient(&file.Client{Remark: "cfg", Cnf: &file.Config{}})
	if !created.NoStore {
		t.Fatalf("config client not stored as temporary: %+v", created)
	}

	npc.send(common.NEW_HOST, &file.Host{Host: "cfg1.example.test", Target: &file.Target{TargetStr: "127.0.0.1:80"}})
	npc.mustReply(true)
	if !created.HasHost(&file.Host{Host: "cfg1.example.test", Location: "/"}) {
		t.Fatal("host not attached to the config client")
	}

	port := freePort(t)
	npc.send(common.NEW_TASK, &file.Tunnel{Mode: "tcp", Ports: strconv.Itoa(port), Target: &file.Target{TargetStr: "127.0.0.1:22"}})
	npc.mustReply(true)
	opened := tb.waitOpened(t, 1)
	if len(opened) != 1 || opened[0].Port != port || opened[0].Client != created {
		t.Fatalf("opened tasks = %+v", opened)
	}
}

func TestConfigChannelExistingClientAddsTask(t *testing.T) {
	tb := newTestBridge(t)
	owner := newDbClient(t, "cfg-owner-1", true)
	npc := tb.startConfig(t, false, owner)

	port := freePort(t)
	npc.send(common.NEW_TASK, &file.Tunnel{Mode: "tcp", Ports: strconv.Itoa(port), Target: &file.Target{TargetStr: "127.0.0.1:22"}})
	npc.mustReply(true)
	if opened := tb.waitOpened(t, 1); len(opened) != 1 || opened[0].Client != owner {
		t.Fatalf("opened tasks = %+v", opened)
	}
}

func TestConfigChannelRejectsPortTargetCountMismatch(t *testing.T) {
	tb := newTestBridge(t)
	owner := newDbClient(t, "cfg-owner-2", true)
	npc := tb.startConfig(t, false, owner)

	p := freePort(t)
	npc.send(common.NEW_TASK, &file.Tunnel{Mode: "tcp", Ports: strconv.Itoa(p) + "-" + strconv.Itoa(p+1), Target: &file.Target{TargetStr: "22"}})
	npc.mustReply(false)
	if opened := tb.openedTasks(); len(opened) != 0 {
		t.Fatalf("mismatched range opened %d tasks", len(opened))
	}
}

// NEW_CONF used to unmarshal a whole Client, keeping the sender's Id, so a
// public-vkey holder could replace any existing client and grant itself
// admin-only fields.
func TestConfigChannelCannotOverwriteExistingClient(t *testing.T) {
	tb := newTestBridge(t)
	pub := newPubClient(t, "cfg-pub-key-2")
	victim := newDbClient(t, "victim-vkey-0001", false)
	npc := tb.startConfig(t, true, pub)

	created := npc.registerClient(&file.Client{
		Id: victim.Id, VerifyKey: "victim-vkey-0001", Remark: "x", Cnf: &file.Config{U: "u", P: "p"},
		ConfigConnAllow: true, MaxTunnelNum: 999, IpWhite: true, ExpireTime: "", NoDisplay: true,
		BlackIpList: []string{"1.2.3.4"}, Flow: &file.Flow{FlowLimit: 7, InletFlow: -100},
	})

	got, err := file.GetDb().GetClient(victim.Id)
	if err != nil || got != victim || got.VerifyKey != "victim-vkey-0001" {
		t.Fatalf("victim client replaced: %+v, %v", got, err)
	}
	if created.VerifyKey == victim.VerifyKey || created.Id == victim.Id || created.ConfigConnAllow || created.MaxTunnelNum != file.DefaultConfigModeMaxTunnelNum || created.IpWhite ||
		created.NoDisplay || len(created.BlackIpList) != 0 || created.Flow.InletFlow != 0 {
		t.Fatalf("privileged fields accepted: %+v", created)
	}
	if created.Cnf.U != "u" || created.Cnf.P != "p" || created.Flow.FlowLimit != 7 || created.Remark != "x" {
		t.Fatalf("npc config fields dropped: %+v cnf=%+v flow=%+v", created, created.Cnf, created.Flow)
	}
}

func TestConfigChannelNewConfRequiresPublicKey(t *testing.T) {
	tb := newTestBridge(t)
	owner := newDbClient(t, "cfg-owner-3", true)
	npc := tb.startConfig(t, false, owner)
	before := countClients()
	npc.send(common.NEW_CONF, &file.Client{Cnf: &file.Config{}})
	npc.mustReply(false)
	if countClients() != before {
		t.Fatal("non-public connection registered a new client")
	}
}

func TestConfigChannelPublicKeyMustRegisterBeforeTasks(t *testing.T) {
	tb := newTestBridge(t)
	pub := newPubClient(t, "cfg-pub-key-3")
	npc := tb.startConfig(t, true, pub)
	npc.send(common.NEW_TASK, &file.Tunnel{Mode: "tcp", Ports: strconv.Itoa(freePort(t)), Target: &file.Target{TargetStr: "22"}})
	npc.mustReply(false)
	if pub.GetTunnelNum() != 0 || len(tb.openedTasks()) != 0 {
		t.Fatal("task attached to the shared public client")
	}
}

// httpHostServer/webServer are internal singletons; starting a second one
// fails to bind and calls os.Exit, so npc must not be able to request them.
func TestConfigChannelRejectsInternalTunnelModes(t *testing.T) {
	for _, mode := range []string{"httpHostServer", "webServer", "tcpTrans", "bogus"} {
		t.Run(mode, func(t *testing.T) {
			tb := newTestBridge(t)
			owner := newDbClient(t, "cfg-mode-"+mode, true)
			npc := tb.startConfig(t, false, owner)
			npc.send(common.NEW_TASK, &file.Tunnel{Mode: mode, Ports: strconv.Itoa(freePort(t)), Target: &file.Target{TargetStr: "22"}})
			npc.mustReply(false)
			if n := len(tb.openedTasks()); n != 0 || owner.GetTunnelNum() != 0 {
				t.Fatalf("mode %q accepted (opened %d)", mode, n)
			}
		})
	}
}

// getConfig runs in its own goroutine; any panic there kills the whole nps
// process, so malformed frames from a client must only close its connection.
func TestConfigChannelSurvivesMalformedFrames(t *testing.T) {
	cases := map[string]func(*fakeNpc){
		"host null":       func(n *fakeNpc) { n.sendRaw(common.NEW_HOST, 4, []byte("null")) },
		"task null":       func(n *fakeNpc) { n.sendRaw(common.NEW_TASK, 4, []byte("null")) },
		"task no target":  func(n *fakeNpc) { n.sendRaw(common.NEW_TASK, 13, []byte(`{"Mode":"tcp"}`)) },
		"task bad json":   func(n *fakeNpc) { n.sendRaw(common.NEW_TASK, 1, []byte("{")) },
		"host then close": func(n *fakeNpc) { n.sendRaw(common.NEW_HOST, 0, nil); n.raw.Close() },
		"zero length":     func(n *fakeNpc) { n.sendRaw(common.NEW_TASK, 0, nil) },
		"negative length": func(n *fakeNpc) { n.sendRaw(common.NEW_TASK, -5, nil) },
		"huge length":     func(n *fakeNpc) { n.sendRaw(common.NEW_TASK, 1<<30, nil) },
		"status short":    func(n *fakeNpc) { n.raw.Write([]byte(common.WORK_STATUS + "x")); n.raw.Close() },
	}
	for name, send := range cases {
		t.Run(name, func(t *testing.T) {
			tb := newTestBridge(t)
			owner := newDbClient(t, "cfg-bad-"+name, true)
			npc := tb.startConfig(t, false, owner)
			send(npc)
			_, _ = npc.reply()
			npc.raw.Close()
			npc.wait()
			if len(tb.openedTasks()) != 0 {
				t.Fatal("malformed frame opened a task")
			}
		})
	}
}

// MaxTunnelNum was only enforced by the web UI; config-file npc could open
// any number of tunnels and hosts.
func TestConfigChannelEnforcesMaxTunnelNum(t *testing.T) {
	tb := newTestBridge(t)
	owner := newDbClient(t, "cfg-max-1", true)
	owner.MaxTunnelNum = 2
	npc := tb.startConfig(t, false, owner)

	npc.send(common.NEW_TASK, &file.Tunnel{Mode: "tcp", Ports: strconv.Itoa(freePort(t)), Target: &file.Target{TargetStr: "22"}})
	npc.mustReply(true)
	npc.send(common.NEW_HOST, &file.Host{Host: "max1.example.test", Target: &file.Target{TargetStr: "127.0.0.1:80"}})
	npc.mustReply(true)
	npc.send(common.NEW_TASK, &file.Tunnel{Mode: "tcp", Ports: strconv.Itoa(freePort(t)), Target: &file.Target{TargetStr: "23"}})
	npc.mustReply(false)
	if n := owner.GetTunnelNum(); n != 2 {
		t.Fatalf("client has %d tunnels+hosts, limit 2", n)
	}

	npc2 := tb.startConfig(t, false, owner)
	npc2.send(common.NEW_HOST, &file.Host{Host: "max2.example.test", Target: &file.Target{TargetStr: "127.0.0.1:80"}})
	npc2.mustReply(false)
}

func TestConfigChannelRejectsHugePortRange(t *testing.T) {
	tb := newTestBridge(t)
	owner := newDbClient(t, "cfg-range-1", true)
	npc := tb.startConfig(t, false, owner)
	npc.send(common.NEW_TASK, &file.Tunnel{Mode: "tcp", Ports: "1-65535", Target: &file.Target{TargetStr: "1-65535"}})
	npc.mustReply(false)
	if owner.GetTunnelNum() != 0 || len(tb.openedTasks()) != 0 {
		t.Fatal("huge port range was accepted")
	}
}

func TestConfigChannelCannotTakeOverAnotherClientsHost(t *testing.T) {
	tb := newTestBridge(t)
	victim := newDbClient(t, "cfg-host-victim", false)
	vh := &file.Host{Host: "app.cfg-owner.test", Location: "/", Scheme: "all", Client: victim, Flow: &file.Flow{}, Target: &file.Target{TargetStr: "127.0.0.1:80"}}
	if err := file.GetDb().NewHost(vh); err != nil {
		t.Fatal(err)
	}
	owner := newDbClient(t, "cfg-host-attacker", true)
	npc := tb.startConfig(t, false, owner)
	npc.send(common.NEW_HOST, &file.Host{Host: "*.cfg-owner.test", Location: "/login", Target: &file.Target{TargetStr: "127.0.0.1:81"}})
	npc.mustReply(false)
}

func TestConfigChannelDropsCertificatePaths(t *testing.T) {
	tb := newTestBridge(t)
	owner := newDbClient(t, "cfg-cert-path", true)
	npc := tb.startConfig(t, false, owner)
	npc.send(common.NEW_HOST, &file.Host{Host: "cert.cfg-path.test", CertFilePath: "/dev/zero", KeyFilePath: "/dev/zero", Target: &file.Target{TargetStr: "127.0.0.1:80"}})
	npc.mustReply(true)
	file.GetDb().JsonDb.Hosts.Range(func(_, v interface{}) bool {
		if h := v.(*file.Host); h.Host == "cert.cfg-path.test" && (h.CertFilePath != "" || h.KeyFilePath != "") {
			t.Errorf("config host kept certificate paths %q %q", h.CertFilePath, h.KeyFilePath)
		}
		return true
	})
}

// A config-channel client must not be able to name the Id of an existing host:
// the Host table is keyed by Id and the duplicate checks skip the same Id, so a
// forged Id would silently replace another client's domain.
func TestConfigChannelHostIgnoresForgedId(t *testing.T) {
	tb := newTestBridge(t)
	victim := newDbClient(t, "cfg-forged-victim", false)
	vh := &file.Host{Host: "victim.cfg-forged.test", Location: "/", Scheme: "all", Client: victim, Flow: &file.Flow{}, Target: &file.Target{TargetStr: "127.0.0.1:80"}}
	if err := file.GetDb().NewHost(vh); err != nil {
		t.Fatal(err)
	}
	victimId := vh.Id
	for name, host := range map[string]string{
		"different name": "evil.cfg-forged.test",
		"same name":      "victim.cfg-forged.test",
	} {
		t.Run(name, func(t *testing.T) {
			attacker := newDbClient(t, "cfg-forged-attacker-"+strings.ReplaceAll(name, " ", "-"), true)
			npc := tb.startConfig(t, false, attacker)
			npc.send(common.NEW_HOST, &file.Host{Id: victimId, Host: host, Target: &file.Target{TargetStr: "203.0.113.9:80"}})
			// Accepted or refused both leave the victim untouched; only the reply
			// guarantees the server has processed the request.
			if _, err := npc.reply(); err != nil {
				t.Fatal(err)
			}

			v, ok := file.GetDb().JsonDb.Hosts.Load(victimId)
			if !ok {
				t.Fatal("victim host was deleted")
			}
			got := v.(*file.Host)
			if got.Client.Id != victim.Id || got.Host != "victim.cfg-forged.test" || got.Target.TargetStr != "127.0.0.1:80" {
				t.Fatalf("victim host overwritten: client=%d host=%q target=%q", got.Client.Id, got.Host, got.Target.TargetStr)
			}
		})
	}
}

// A client self-registered over the public vkey has no admin-set quota, so
// MaxTunnelNum=0 ("unlimited") would let one channel open listeners without
// bound by sending the per-request port range repeatedly.
func TestConfigChannelRegisteredClientHasDefaultTunnelLimit(t *testing.T) {
	tb := newTestBridge(t)
	pub := newPubClient(t, "cfg-pub-quota")
	npc := tb.startConfig(t, true, pub)
	created := npc.registerClient(&file.Client{Remark: "quota", Cnf: &file.Config{}, Flow: &file.Flow{}, MaxTunnelNum: 0})
	if created.MaxTunnelNum != file.DefaultConfigModeMaxTunnelNum || created.MaxTunnelNum <= 0 {
		t.Fatalf("registered client MaxTunnelNum = %d, want %d", created.MaxTunnelNum, file.DefaultConfigModeMaxTunnelNum)
	}

	created.MaxTunnelNum = 2
	for i := 0; i < 2; i++ {
		npc.send(common.NEW_HOST, &file.Host{Host: "quota" + strconv.Itoa(i) + ".example.test", Target: &file.Target{TargetStr: "127.0.0.1:80"}})
		npc.mustReply(true)
	}
	npc.send(common.NEW_HOST, &file.Host{Host: "quota-extra.example.test", Target: &file.Target{TargetStr: "127.0.0.1:80"}})
	npc.mustReply(false)
}

// secret and p2p tunnels have no server port. A sender that supplies Ports
// anyway used to push the loop into the multi-port branch, which indexes the
// target list by port and ran off its end.
func TestConfigChannelSecretTaskIgnoresServerPorts(t *testing.T) {
	tb := newTestBridge(t)
	for _, mode := range []string{"secret", "p2p"} {
		t.Run(mode, func(t *testing.T) {
			owner := newDbClient(t, "cfg-secret-ports-"+mode, true)
			npc := tb.startConfig(t, false, owner)
			npc.send(common.NEW_TASK, &file.Tunnel{
				Mode: mode, Ports: "20001,20002", Password: "pw-" + mode,
				Target: &file.Target{TargetStr: "127.0.0.1:22"},
			})
			npc.mustReply(true)
			var got []*file.Tunnel
			file.GetDb().JsonDb.Tasks.Range(func(_, v interface{}) bool {
				if tl := v.(*file.Tunnel); tl.Client == owner {
					got = append(got, tl)
				}
				return true
			})
			if len(got) != 1 || got[0].Port != 0 || got[0].Target.TargetStr != "127.0.0.1:22" {
				t.Fatalf("expected one port-less %s tunnel, got %d: %+v", mode, len(got), got)
			}
		})
	}
}
