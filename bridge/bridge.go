package bridge

import (
	"crypto/tls"
	_ "crypto/tls"
	"ehang.io/nps/lib/nps_mux"
	"encoding/binary"
	"errors"
	"fmt"
	"html"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/conn"
	"ehang.io/nps/lib/crypt"
	"ehang.io/nps/lib/file"
	"ehang.io/nps/lib/version"
	"ehang.io/nps/server/connection"
	"ehang.io/nps/server/tool"
	"github.com/astaxie/beego"
	"github.com/astaxie/beego/logs"
)

var ServerTlsEnable bool = false

type Client struct {
	mu        sync.Mutex // 保护 signal/tunnel/Version 等字段的并发读写
	tunnel    *nps_mux.Mux
	signal    *conn.Conn
	file      *nps_mux.Mux
	Version   string
	retryTime atomic.Int32 // it will be add 1 when ping not ok until to 3 will close the client
}

func NewClient(t, f *nps_mux.Mux, s *conn.Conn, vs string) *Client {
	return &Client{
		signal:  s,
		tunnel:  t,
		file:    f,
		Version: vs,
	}
}

// OpenTaskRequest asks the server to start a tunnel's listener. Result must
// be buffered so the server never blocks while answering.
type OpenTaskRequest struct {
	Task   *file.Tunnel
	Result chan error
}

type Bridge struct {
	TunnelPort     int //通信隧道端口
	Client         sync.Map
	Register       sync.Map
	tunnelType     string //bridge type kcp or tcp
	OpenTask       chan *OpenTaskRequest
	CloseTask      chan *file.Tunnel
	CloseClient    chan int
	SecretChan     chan *conn.Secret
	runList        *sync.Map //map[int]interface{}
	disconnectTime int
}

func NewTunnel(tunnelPort int, tunnelType string, runList *sync.Map, disconnectTime int) *Bridge {
	return &Bridge{
		TunnelPort:     tunnelPort,
		tunnelType:     tunnelType,
		OpenTask:       make(chan *OpenTaskRequest),
		CloseTask:      make(chan *file.Tunnel),
		CloseClient:    make(chan int),
		SecretChan:     make(chan *conn.Secret),
		runList:        runList,
		disconnectTime: disconnectTime,
	}
}

// openTask hands tl to the server and waits for its answer, so npc is only
// told "ok" once the listener is really bound.
func (s *Bridge) openTask(tl *file.Tunnel) error {
	req := &OpenTaskRequest{Task: tl, Result: make(chan error, 1)}
	s.OpenTask <- req
	return <-req.Result
}

func (s *Bridge) StartTunnel() error {
	go s.ping()
	if s.tunnelType == "kcp" {
		logs.Info("server start, the bridge type is %s, the bridge port is %d", s.tunnelType, s.TunnelPort)
		return conn.NewKcpListenerAndProcess(beego.AppConfig.String("bridge_ip")+":"+beego.AppConfig.String("bridge_port"), func(c net.Conn) {
			s.cliProcess(conn.NewConn(c))
		})
	} else {

		go func() {
			listener, err := connection.GetBridgeListener(s.tunnelType)
			if err != nil {
				logs.Error(err)
				os.Exit(0)
				return
			}
			conn.Accept(listener, func(c net.Conn) {
				s.cliProcess(conn.NewConn(c))
			})
		}()

		// tls
		if ServerTlsEnable {
			go func() {
				// 监听TLS 端口
				tlsBridgePort := beego.AppConfig.DefaultInt("tls_bridge_port", 8025)

				logs.Info("tls server start, the bridge type is %s, the tls bridge port is %d", "tcp", tlsBridgePort)
				tlsListener, tlsErr := net.ListenTCP("tcp", &net.TCPAddr{net.ParseIP(beego.AppConfig.String("bridge_ip")), tlsBridgePort, ""})
				if tlsErr != nil {
					logs.Error(tlsErr)
					os.Exit(0)
					return
				}
				conn.Accept(tlsListener, func(c net.Conn) {
					s.cliProcess(conn.NewConn(tls.Server(c, &tls.Config{Certificates: []tls.Certificate{crypt.GetCert()}})))
				})
			}()
		}
	}
	return nil
}

// requestClientLocalAddr asks the client for private/LAN IPs on the main signal conn.
// New clients reply with WriteLenContent; old clients ignore the flag and we time out.
func (s *Bridge) requestClientLocalAddr(id int, c *conn.Conn) {
	if c == nil || c.Conn == nil {
		return
	}
	if _, err := c.Write([]byte(common.REPORT_LOCAL_IP)); err != nil {
		return
	}
	_ = c.Conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	defer func() {
		// clear deadline so health / later reads are not affected
		_ = c.Conn.SetReadDeadline(time.Time{})
	}()
	b, err := c.GetShortLenContent()
	if err != nil {
		logs.Trace("clientId %d did not report local addr (old client or timeout): %v", id, err)
		return
	}
	localAddr := strings.TrimSpace(string(b))
	if localAddr == "" {
		return
	}
	if client, err := file.GetDb().GetClient(id); err == nil {
		client.Lock()
		client.LocalAddr = html.EscapeString(localAddr)
		client.Unlock()
		logs.Info("clientId %d local addr: %s", id, localAddr)
	}
}

// get health information form client
func (s *Bridge) GetHealthFromClient(id int, c *conn.Conn) {
	for {
		if info, status, err := c.GetHealthInfo(); err != nil {
			break
		} else if !status { //the status is true , return target to the targetArr
			file.GetDb().JsonDb.Tasks.Range(func(key, value interface{}) bool {
				v := value.(*file.Tunnel)
				if v.Client.Id == id && v.Mode == "tcp" && strings.Contains(v.Target.TargetStr, info) {
					v.Lock()
					if v.Target.TargetArr == nil || (len(v.Target.TargetArr) == 0 && len(v.HealthRemoveArr) == 0) {
						v.Target.TargetArr = common.TrimArr(strings.Split(v.Target.TargetStr, "\n"))
					}
					v.Target.TargetArr = common.RemoveArrVal(v.Target.TargetArr, info)
					if v.HealthRemoveArr == nil {
						v.HealthRemoveArr = make([]string, 0)
					}
					v.HealthRemoveArr = append(v.HealthRemoveArr, info)
					v.Unlock()
				}
				return true
			})
			file.GetDb().JsonDb.Hosts.Range(func(key, value interface{}) bool {
				v := value.(*file.Host)
				if v.Client.Id == id && strings.Contains(v.Target.TargetStr, info) {
					v.Lock()
					if v.Target.TargetArr == nil || (len(v.Target.TargetArr) == 0 && len(v.HealthRemoveArr) == 0) {
						v.Target.TargetArr = common.TrimArr(strings.Split(v.Target.TargetStr, "\n"))
					}
					v.Target.TargetArr = common.RemoveArrVal(v.Target.TargetArr, info)
					if v.HealthRemoveArr == nil {
						v.HealthRemoveArr = make([]string, 0)
					}
					v.HealthRemoveArr = append(v.HealthRemoveArr, info)
					v.Unlock()
				}
				return true
			})
		} else { //the status is false,remove target from the targetArr
			file.GetDb().JsonDb.Tasks.Range(func(key, value interface{}) bool {
				v := value.(*file.Tunnel)
				if v.Client.Id == id && v.Mode == "tcp" && common.IsArrContains(v.HealthRemoveArr, info) && !common.IsArrContains(v.Target.TargetArr, info) {
					v.Lock()
					v.Target.TargetArr = append(v.Target.TargetArr, info)
					v.HealthRemoveArr = common.RemoveArrVal(v.HealthRemoveArr, info)
					v.Unlock()
				}
				return true
			})

			file.GetDb().JsonDb.Hosts.Range(func(key, value interface{}) bool {
				v := value.(*file.Host)
				if v.Client.Id == id && common.IsArrContains(v.HealthRemoveArr, info) && !common.IsArrContains(v.Target.TargetArr, info) {
					v.Lock()
					v.Target.TargetArr = append(v.Target.TargetArr, info)
					v.HealthRemoveArr = common.RemoveArrVal(v.HealthRemoveArr, info)
					v.Unlock()
				}
				return true
			})
		}
	}
	s.delClientIfSignal(id, c)
}

// delClientIfSignal removes the client only while c is still its signal
// connection. After npc reconnects, the replaced connection's health loop
// exits as well and must not tear down the new session.
func (s *Bridge) delClientIfSignal(id int, c *conn.Conn) {
	v, ok := s.Client.Load(id)
	if !ok {
		c.Close()
		return
	}
	cl := v.(*Client)
	cl.mu.Lock()
	if cl.signal != nil && cl.signal != c {
		cl.mu.Unlock()
		c.Close()
		return
	}
	cl.signal = nil
	removed := s.Client.CompareAndDelete(id, cl)
	cl.mu.Unlock()
	c.Close()
	if !removed || file.GetDb().IsPubClient(id) {
		return
	}
	if dc, err := file.GetDb().GetClient(id); err == nil {
		s.CloseClient <- dc.Id
	}
}

// 验证失败，返回错误验证flag，并且关闭连接
func (s *Bridge) verifyError(c *conn.Conn) {
	c.Write([]byte(common.VERIFY_EER))
	c.Close()
}

func (s *Bridge) verifySuccess(c *conn.Conn) {
	c.Write([]byte(common.VERIFY_SUCCESS))
}

func (s *Bridge) cliProcess(c *conn.Conn) {
	// 握手 10s 超时：扫描/半开连接不会一直占着 goroutine；成功后清掉
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))

	//read test flag
	if _, err := c.GetShortContent(3); err != nil {
		logs.Info("The client %s connect error", c.Conn.RemoteAddr(), err.Error())
		c.Close()
		return
	}
	//version check（版本不匹配仍兼容放行；读失败则断开）
	if _, err := c.GetShortLenContent(); err != nil {
		c.Close()
		return
	}
	//version get
	var vs []byte
	var err error
	if vs, err = c.GetShortLenContent(); err != nil {
		logs.Info("get client %s version error", err.Error())
		c.Close()
		return
	}
	//write server version to client
	c.Write([]byte(crypt.Md5(version.GetVersion())))
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	var buf []byte
	//get vKey from client
	if buf, err = c.GetShortContent(32); err != nil {
		c.Close()
		return
	}
	//verify
	id, err := file.GetDb().GetIdByVerifyKey(string(buf), c.Conn.RemoteAddr().String())
	if err != nil {
		logs.Info("Current client connection validation error, close this client:", c.Conn.RemoteAddr())
		s.verifyError(c)
		return
	} else {
		s.verifySuccess(c)
	}
	if flag, err := c.ReadFlag(); err == nil {
		// 握手完成，交给 typeDeal 做长连接
		_ = c.SetReadDeadline(time.Time{})
		// The reported version is shown in the admin client list.
		s.typeDeal(flag, c, id, html.EscapeString(string(vs)))
	} else {
		logs.Warn(err, flag)
		c.Close()
	}
	return
}

func (s *Bridge) DelClient(id int) {
	if v, ok := s.Client.Load(id); ok {
		cl := v.(*Client)
		cl.mu.Lock()
		signalToClose := cl.signal
		cl.signal = nil
		cl.mu.Unlock()
		if signalToClose != nil {
			signalToClose.Close()
		}
		s.Client.Delete(id)
		if file.GetDb().IsPubClient(id) {
			return
		}
		if c, err := file.GetDb().GetClient(id); err == nil {
			s.CloseClient <- c.Id
		}
	}
}

// use different
func (s *Bridge) typeDeal(typeVal string, c *conn.Conn, id int, vs string) {
	isPub := file.GetDb().IsPubClient(id)
	switch typeVal {
	case common.WORK_MAIN:
		if isPub {
			c.Close()
			return
		}
		tcpConn, ok := c.Conn.(*net.TCPConn)
		if ok {
			// add tcp keep alive option for signal connection
			_ = tcpConn.SetKeepAlive(true)
			_ = tcpConn.SetKeepAlivePeriod(5 * time.Second)
		}
		//the vKey connect by another ,close the client of before
		if v, ok := s.Client.LoadOrStore(id, NewClient(nil, nil, c, vs)); ok {
			cl := v.(*Client)
			cl.mu.Lock()
			oldSignal := cl.signal
			cl.signal = c
			cl.Version = vs
			cl.mu.Unlock()
			cl.retryTime.Store(0)
			if oldSignal != nil {
				oldSignal.WriteClose()
			}
		}
		// Request private/LAN IPs from client. Old clients ignore the flag; short timeout keeps compatibility.
		s.requestClientLocalAddr(id, c)
		go s.GetHealthFromClient(id, c)
		logs.Info("clientId %d connection succeeded, address:%s ", id, c.Conn.RemoteAddr())
	case common.WORK_CHAN:
		muxConn := nps_mux.NewMux(c.Conn, s.tunnelType, s.disconnectTime)
		if v, ok := s.Client.LoadOrStore(id, NewClient(muxConn, nil, nil, vs)); ok {
			cl := v.(*Client)
			cl.mu.Lock()
			oldTunnel := cl.tunnel
			cl.tunnel = muxConn
			cl.mu.Unlock()
			if oldTunnel != nil {
				oldTunnel.Close()
			}
		}
	case common.WORK_CONFIG:
		client, err := file.GetDb().GetClient(id)
		if err != nil || (!isPub && !client.ConfigConnAllow) {
			c.Close()
			return
		}
		binary.Write(c, binary.LittleEndian, isPub)
		go s.getConfig(c, isPub, client)
	case common.WORK_REGISTER:
		go s.register(c, id, isPub)
	case common.WORK_SECRET:
		if b, err := c.GetShortContent(32); err == nil {
			s.SecretChan <- conn.NewSecret(string(b), c)
		} else {
			logs.Error("secret error, failed to match the key successfully")
		}
	case common.WORK_FILE:
		muxConn := nps_mux.NewMux(c.Conn, s.tunnelType, s.disconnectTime)
		if v, ok := s.Client.LoadOrStore(id, NewClient(nil, muxConn, nil, vs)); ok {
			cl := v.(*Client)
			cl.mu.Lock()
			oldFile := cl.file
			cl.file = muxConn
			cl.mu.Unlock()
			if oldFile != nil {
				oldFile.Close()
			}
		}
	case common.WORK_P2P:
		//read md5 secret
		if b, err := c.GetShortContent(32); err != nil {
			logs.Error("p2p error,", err.Error())
		} else if t := file.GetDb().GetTaskByMd5Password(string(b), "p2p"); t == nil {
			logs.Error("p2p error, failed to match the key successfully")
		} else {
			if v, ok := s.Client.Load(t.Client.Id); !ok {
				return
			} else {
				cl := v.(*Client)
				cl.mu.Lock()
				sig := cl.signal
				cl.mu.Unlock()
				if sig == nil {
					return
				}
				//向密钥对应的客户端发送与服务端udp建立连接信息，地址，密钥
				sig.Write([]byte(common.NEW_UDP_CONN))
				svrAddr := p2pAddr(c.Conn)
				if svrAddr == "" {
					logs.Error("p2p is not available: please set p2p_ip and p2p_port in nps.conf")
				}
				sig.WriteLenContent([]byte(svrAddr))
				sig.WriteLenContent(b)
				//向该请求者发送建立连接请求,服务器地址
				c.WriteLenContent([]byte(svrAddr))
			}
		}
	default:
		// The handshake already cleared the read deadline, so without this the
		// socket of any valid-key holder would stay open indefinitely.
		logs.Warn("unknown work type %q from %v", typeVal, c.RemoteAddr())
		c.Close()
		return
	}
	c.SetAlive(s.tunnelType)
	return
}

// p2pAddr 返回客户端应当使用的 p2p UDP 服务地址。
// 未配置 p2p_ip（或配置为 0.0.0.0 / ::）时，使用客户端实际连接到的本地地址，
// 避免客户端拿到 0.0.0.0 或空地址导致 P2P 完全不可用（#126、#344）。
func p2pAddr(c net.Conn) string {
	port := strings.TrimSpace(beego.AppConfig.String("p2p_port"))
	if port == "" || port == "0" {
		return ""
	}
	ip := strings.TrimSpace(beego.AppConfig.String("p2p_ip"))
	switch ip {
	case "", "0.0.0.0", "::", "[::]":
		if c == nil || c.LocalAddr() == nil {
			return ""
		}
		ip = common.GetIpByAddr(c.LocalAddr().String())
	}
	if ip == "" {
		return ""
	}
	return net.JoinHostPort(ip, port)
}

// register handles `npc register`: it authorises the caller's IP for
// ip_limit for the requested number of hours.
func (s *Bridge) register(c *conn.Conn, clientId int, isPub bool) {
	var hour int32
	if err := binary.Read(c, binary.LittleEndian, &hour); err == nil {
		s.registerIp(clientId, isPub, common.GetIpByAddr(c.Conn.RemoteAddr().String()), hour)
	}
}

// maxRegisterHours keeps time.Duration(hours)*time.Hour from overflowing.
const maxRegisterHours = 24 * 366

// registerIp scopes a client's registration to its own tunnels; registering
// with the public vkey stays global, as `npc register` was documented.
func (s *Bridge) registerIp(clientId int, isPub bool, ip string, hours int32) {
	if hours > maxRegisterHours {
		hours = maxRegisterHours
	}
	if isPub {
		clientId = 0
	}
	s.AllowIp(ip, clientId, time.Now().Add(time.Hour*time.Duration(hours)))
}

// AllowIp authorises ip for ip_limit until the given time: clientId 0 opens
// every client's tunnels (admin web login), otherwise only that client's.
func (s *Bridge) AllowIp(ip string, clientId int, until time.Time) {
	s.Register.Store(strconv.Itoa(clientId)+"|"+ip, until)
}

func (s *Bridge) ipAllowed(clientId int, ip string) bool {
	for _, id := range []int{0, clientId} {
		if v, ok := s.Register.Load(strconv.Itoa(id) + "|" + ip); ok && v.(time.Time).After(time.Now()) {
			return true
		}
	}
	return false
}

func (s *Bridge) SendLinkInfo(clientId int, link *conn.Link, t *file.Tunnel) (target net.Conn, err error) {
	// Dialling from the server itself reaches its own network, so it also
	// requires the global switch, whatever the stored task says.
	if link.LocalProxy && file.GetDb().GetGlobalSettings().AllowLocalProxy {
		target, err = net.Dial("tcp", link.Host)
		return
	}
	if v, ok := s.Client.Load(clientId); ok {
		//If ip is restricted to do ip verification
		if file.GetDb().GetGlobalSettings().IpLimit {
			if ip := common.GetIpByAddr(link.RemoteAddr); !s.ipAllowed(clientId, ip) {
				return nil, errors.New(fmt.Sprintf("The ip %s is not in the validation list or has expired", ip))
			}
		}
		var tunnel *nps_mux.Mux
		cl := v.(*Client)
		cl.mu.Lock()
		if t != nil && t.Mode == "file" {
			tunnel = cl.file
		} else {
			tunnel = cl.tunnel
		}
		cl.mu.Unlock()
		if tunnel == nil {
			err = errors.New("the client connect error")
			return
		}
		if target, err = tunnel.NewConn(); err != nil {
			return
		}
		if t != nil && t.Mode == "file" {
			//TODO if t.mode is file ,not use crypt or compress
			link.Crypt = false
			link.Compress = false
			return
		}
		if _, err = conn.NewConn(target).SendInfo(link, ""); err != nil {
			logs.Info("new connect error ,the target %s refuse to connect", link.Host)
			return
		}
	} else {
		err = errors.New(fmt.Sprintf("the client %d is not connect", clientId))
	}
	return
}

func (s *Bridge) ping() {
	ticker := time.NewTicker(time.Second * 5)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			arr := make([]int, 0)
			s.Client.Range(func(key, value interface{}) bool {
				v := value.(*Client)
				v.mu.Lock()
				tunnel := v.tunnel
				signal := v.signal
				if tunnel == nil || signal == nil {
					v.mu.Unlock()
					if v.retryTime.Add(1) >= 3 {
						arr = append(arr, key.(int))
					}
					return true
				}
				isClose := tunnel.IsClose()
				v.mu.Unlock()
				if isClose {
					arr = append(arr, key.(int))
				}
				return true
			})
			for _, v := range arr {
				logs.Info("the client %d closed", v)
				s.DelClient(v)
			}
		}
	}
}

// get config and add task from client config
// maxPortsPerTask bounds one config-file port range ("1-65535" would open
// 65535 listeners and rewrite tasks.json for each of them).
const maxPortsPerTask = 1000

// reachedTunnelLimit applies the client's MaxTunnelNum (tunnels plus hosts),
// which the web UI enforces on its own add paths.
func reachedTunnelLimit(c *file.Client) bool {
	return c.MaxTunnelNum != 0 && c.GetTunnelNum() >= c.MaxTunnelNum
}

func (s *Bridge) getConfig(c *conn.Conn, isPub bool, client *file.Client) {
	// Runs in its own goroutine: an unrecovered panic on client input would
	// take down the whole server, so only this connection is dropped.
	defer func() {
		if r := recover(); r != nil {
			logs.Error("config connection from %v: %v", c.RemoteAddr(), r)
			c.Close()
		}
	}()
	var fail bool
	// Over a public-vkey connection tasks and hosts may only be added to the
	// client registered by NEW_CONF, never to the shared public client.
	registered := !isPub
loop:
	for {
		flag, err := c.ReadFlag()
		if err != nil {
			break
		}
		switch flag {
		case common.WORK_STATUS:
			if b, err := c.GetShortContent(32); err != nil {
				break loop
			} else {
				var str string
				id, err := file.GetDb().GetClientIdByVkey(string(b))
				if err != nil {
					break loop
				}
				file.GetDb().JsonDb.Hosts.Range(func(key, value interface{}) bool {
					v := value.(*file.Host)
					if v.Client.Id == id {
						str += v.Remark + common.CONN_DATA_SEQ
					}
					return true
				})
				file.GetDb().JsonDb.Tasks.Range(func(key, value interface{}) bool {
					v := value.(*file.Tunnel)
					//if _, ok := s.runList[v.Id]; ok && v.Client.Id == id {
					if _, ok := s.runList.Load(v.Id); ok && v.Client.Id == id {
						str += v.Remark + common.CONN_DATA_SEQ
					}
					return true
				})
				binary.Write(c, binary.LittleEndian, int32(len([]byte(str))))
				binary.Write(c, binary.LittleEndian, []byte(str))
			}
		case common.NEW_CONF:
			// Read the whole frame before refusing so npc gets the fail byte
			// instead of a reset. npc only registers over a public-vkey connection.
			newClient, err := c.GetConfigInfo()
			if err != nil || !isPub || registered {
				fail = true
				c.WriteAddFail()
				break loop
			} else {
				client = newClient
				if err = file.GetDb().NewClient(client); err != nil {
					fail = true
					c.WriteAddFail()
					break loop
				}
				registered = true
				c.WriteAddOk()
				c.Write([]byte(client.VerifyKey))
				s.Client.Store(client.Id, NewClient(nil, nil, nil, ""))
			}
		case common.NEW_HOST:
			h, err := c.GetHostInfo()
			if err != nil || !registered {
				fail = true
				c.WriteAddFail()
				break loop
			}
			h.Client = client
			if h.Location == "" {
				h.Location = "/"
			}
			// npc config files cannot request server-side dialling, and a
			// certificate path would be read from the server's disk.
			h.Target.LocalProxy = false
			h.CertFilePath, h.KeyFilePath = "", ""
			if !client.HasHost(h) {
				if file.GetDb().IsHostExist(h) || reachedTunnelLimit(client) || file.GetDb().HostConflictsWithOtherClient(h) {
					fail = true
					c.WriteAddFail()
					break loop
				} else {
					file.GetDb().NewHost(h)
					c.WriteAddOk()
				}
			} else {
				c.WriteAddOk()
			}
		case common.NEW_TASK:
			if t, err := c.GetTaskInfo(); err != nil || !registered || !file.IsUserTunnelMode(t.Mode) {
				fail = true
				c.WriteAddFail()
				break loop
			} else {
				ports := common.GetPorts(t.Ports)
				targets := common.GetPorts(t.Target.TargetStr)
				if t.Mode == "secret" || t.Mode == "p2p" {
					// These modes have no server port; honouring a sender-supplied
					// range would take the multi-port branch below and index the
					// target list out of range.
					ports = []int{0}
				} else if len(ports) > 1 && (t.Mode == "tcp" || t.Mode == "udp") && (len(ports) != len(targets)) {
					fail = true
					c.WriteAddFail()
					break loop
				}
				if len(ports) == 0 || len(ports) > maxPortsPerTask {
					fail = true
					c.WriteAddFail()
					break loop
				}
				for i := 0; i < len(ports); i++ {
					tl := new(file.Tunnel)
					tl.Mode = t.Mode
					tl.Port = ports[i]
					tl.ServerIp = t.ServerIp
					if len(ports) == 1 {
						tl.Target = t.Target
						tl.Target.LocalProxy = false
						tl.Remark = t.Remark
					} else {
						tl.Remark = t.Remark + "_" + strconv.Itoa(tl.Port)
						tl.Target = new(file.Target)
						if t.TargetAddr != "" {
							tl.Target.TargetStr = t.TargetAddr + ":" + strconv.Itoa(targets[i])
						} else {
							tl.Target.TargetStr = strconv.Itoa(targets[i])
						}
					}
					tl.Status = true
					tl.Flow = new(file.Flow)
					tl.NoStore = true
					tl.Client = client
					tl.Password = t.Password
					tl.LocalPath = t.LocalPath
					tl.StripPre = t.StripPre
					tl.MultiAccount = t.MultiAccount
					if !client.HasTunnel(tl) {
						if reachedTunnelLimit(client) {
							fail = true
							c.WriteAddFail()
							break loop
						}
						if err := file.GetDb().NewTask(tl); err != nil {
							logs.Notice("Add task error ", err.Error())
							fail = true
							c.WriteAddFail()
							break loop
						}
						if b := tool.TestServerPort(tl.Port, tl.Mode); !b && t.Mode != "secret" && t.Mode != "p2p" {
							file.GetDb().DelTask(tl.Id)
							fail = true
							c.WriteAddFail()
							break loop
						}
						if err := s.openTask(tl); err != nil {
							logs.Warn("npc task on port %d not started: %v", tl.Port, err)
							file.GetDb().DelTask(tl.Id)
							fail = true
							c.WriteAddFail()
							break loop
						}
					}
					c.WriteAddOk()
				}
			}
		}
	}
	if fail && client != nil {
		s.DelClient(client.Id)
	}
	c.Close()
}
