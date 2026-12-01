package client

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"ehang.io/nps/lib/nps_mux"
	"github.com/pires/go-proxyproto"

	"github.com/astaxie/beego/logs"
	"github.com/xtaci/kcp-go"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/config"
	"ehang.io/nps/lib/conn"
	"ehang.io/nps/lib/crypt"
)

type TRPClient struct {
	svrAddr           string
	bridgeConnType    string
	proxyUrl          string
	vKey              string
	p2pAddr           map[string]string
	tunnel            *nps_mux.Mux
	signal            *conn.Conn
	cnf               *config.Config
	disconnectTime    int
	once              sync.Once
	closeCh           chan struct{} // closed when client is shutting down; stops ping
	logger            Logger        // 每客户端独立的 logger，未设置时使用全局 logger
	mu                sync.RWMutex
	tlsEnabled        bool
	connectionCtx     context.Context
	cancel            context.CancelFunc
	state             ConnectionState
	lastError         error
	stopOnAuthFailure bool
}

type ConnectionState string

const (
	StateStopped       ConnectionState = "stopped"
	StateConnecting    ConnectionState = "connecting"
	StateConnected     ConnectionState = "connected"
	StateAuthFailed    ConnectionState = "auth_failed"
	StateNetworkFailed ConnectionState = "network_failed"
)

// Logger 客户端日志接口，GUI / CLI 均可注入实现
type Logger interface {
	Info(format string, v ...interface{})
	Error(format string, v ...interface{})
	Warn(format string, v ...interface{})
	Trace(format string, v ...interface{})
}

// new client
func NewRPClient(svraddr string, vKey string, bridgeConnType string, proxyUrl string, cnf *config.Config, disconnectTime int) *TRPClient {
	tlsEnabled := GetTlsEnable()
	if cnf != nil && cnf.CommonConfig != nil {
		tlsEnabled = cnf.CommonConfig.TlsEnable
	}
	connectionContext, cancel := context.WithCancel(context.Background())
	return &TRPClient{
		connectionCtx:  connectionContext,
		cancel:         cancel,
		state:          StateStopped,
		tlsEnabled:     tlsEnabled,
		svrAddr:        svraddr,
		p2pAddr:        make(map[string]string, 0),
		vKey:           vKey,
		bridgeConnType: bridgeConnType,
		proxyUrl:       proxyUrl,
		cnf:            cnf,
		disconnectTime: disconnectTime,
		once:           sync.Once{},
		closeCh:        make(chan struct{}),
		logger:         nil, // 默认使用全局 logger，可通过 SetLogger 设置
	}
}

// SetLogger 设置客户端的独立 logger
func (s *TRPClient) SetLogger(logger Logger) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logger = logger
}

func (s *TRPClient) SetTlsEnable(enabled bool) {
	s.mu.Lock()
	s.tlsEnabled = enabled
	s.mu.Unlock()
}

func (s *TRPClient) newConn(connectionType string) (*conn.Conn, error) {
	s.mu.RLock()
	tlsEnabled := s.tlsEnabled
	s.mu.RUnlock()
	return newConnContext(s.connectionCtx, s.bridgeConnType, s.vKey, s.svrAddr, connectionType, s.proxyUrl, tlsEnabled)
}

func (s *TRPClient) SetStopOnAuthFailure(enabled bool) {
	s.mu.Lock()
	s.stopOnAuthFailure = enabled
	s.mu.Unlock()
}

func (s *TRPClient) ConnectionStatus() (ConnectionState, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state, s.lastError
}

func (s *TRPClient) recordError(err error) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isClosed() {
		return false
	}
	s.lastError = err
	s.state = StateNetworkFailed
	if errors.Is(err, ErrAuthFailed) {
		s.state = StateAuthFailed
		return s.stopOnAuthFailure
	}
	return false
}

func (s *TRPClient) stopWithError(err error) {
	s.recordError(err)
	s.once.Do(s.closing)
}

func (s *TRPClient) getLogger() Logger {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.logger
}

func (s *TRPClient) redactLog(format string, values ...interface{}) string {
	secrets := []string{s.vKey, s.proxyUrl}
	if s.cnf != nil && s.cnf.CommonConfig != nil && s.cnf.CommonConfig.Client != nil {
		configuration := s.cnf.CommonConfig.Client
		secrets = append(secrets, configuration.WebPassword)
		if configuration.Cnf != nil {
			secrets = append(secrets, configuration.Cnf.P)
		}
	}
	return common.RedactSecrets(fmt.Sprintf(format, values...), secrets...)
}

// log 辅助方法：如果设置了独立 logger 就使用，否则使用全局 logger
func (s *TRPClient) logInfo(format string, v ...interface{}) {
	message := s.redactLog(format, v...)
	if logger := s.getLogger(); logger != nil {
		logger.Info("%s", message)
	} else {
		logs.Info("%s", message)
	}
}

func (s *TRPClient) logError(format string, v ...interface{}) {
	message := s.redactLog(format, v...)
	if logger := s.getLogger(); logger != nil {
		logger.Error("%s", message)
	} else {
		logs.Error("%s", message)
	}
}

func (s *TRPClient) logWarn(format string, v ...interface{}) {
	message := s.redactLog(format, v...)
	if logger := s.getLogger(); logger != nil {
		logger.Warn("%s", message)
	} else {
		logs.Warn("%s", message)
	}
}

func (s *TRPClient) logTrace(format string, v ...interface{}) {
	message := s.redactLog(format, v...)
	if logger := s.getLogger(); logger != nil {
		logger.Trace("%s", message)
	} else {
		logs.Trace("%s", message)
	}
}

// IsConnected 返回客户端是否已成功连接到服务器
func (s *TRPClient) IsConnected() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.signal != nil && s.tunnel != nil && !s.isClosed()
}

func (s *TRPClient) isClosed() bool {
	select {
	case <-s.closeCh:
		return true
	default:
		return false
	}
}

func (s *TRPClient) waitRetry() bool {
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-s.closeCh:
		return false
	case <-timer.C:
		return true
	}
}

// start
func (s *TRPClient) Start() {
retry:
	if s.isClosed() {
		return
	}
	s.mu.Lock()
	if !s.isClosed() {
		s.state, s.lastError = StateConnecting, nil
	}
	s.mu.Unlock()
	c, err := s.newConn(common.WORK_MAIN)
	if err != nil {
		if s.isClosed() {
			return
		}
		s.logError("The connection server failed and will be reconnected in five seconds, error: %v", err)
		if s.recordError(err) {
			s.once.Do(s.closing)
			return
		}
		if s.waitRetry() {
			goto retry
		}
		return
	}
	if c == nil {
		s.recordError(errors.New("invalid server response"))
		s.logError("Error data from server, and will be reconnected in five seconds")
		if s.waitRetry() {
			goto retry
		}
		return
	}
	s.logInfo("Successful connection with server %s", s.svrAddr)
	//monitor the connection
	s.mu.Lock()
	if s.isClosed() {
		s.mu.Unlock()
		c.Close()
		return
	}
	s.signal = c
	s.mu.Unlock()
	go s.ping()
	//start a channel connection
	go s.newChan()
	//start health check if the it's open
	if s.cnf != nil && len(s.cnf.Healths) > 0 {
		go heathCheck(s.cnf.Healths, c)
	}
	//msg connection, eg udp
	s.handleMain()
}

// handle main connection
func (s *TRPClient) handleMain() {
	s.mu.RLock()
	signal := s.signal
	s.mu.RUnlock()
	if signal == nil {
		return
	}
	var mainError error
mainLoop:
	for {
		flags, err := signal.ReadFlag()
		if err != nil {
			s.logError("Accept server data error %s, end this service", err.Error())
			mainError = err
			break
		}
		switch flags {
		case common.REPORT_LOCAL_IP:
			// server requests private/LAN IPs (new nps); ignore failures so main loop continues
			localIPs := common.GetLocalIPs(signal.Conn)
			if err := signal.WriteLenContent([]byte(localIPs)); err != nil {
				s.logWarn("report local ip failed: %s", err.Error())
			} else {
				s.logInfo("reported local addr: %s", localIPs)
			}
		case common.NEW_UDP_CONN:
			//read server udp addr and password
			if lAddr, err := signal.GetShortLenContent(); err != nil {
				s.logWarn("%v", err)
				break mainLoop
			} else if pwd, err := signal.GetShortLenContent(); err == nil {
				var localAddr string
				//The local port remains unchanged for a certain period of time
				if v, ok := s.p2pAddr[crypt.Md5(string(pwd)+strconv.Itoa(int(time.Now().Unix()/100)))]; !ok {
					tmpConn, err := common.GetLocalUdpAddr()
					if err != nil {
						s.logError("%v", err)
						break mainLoop
					}
					localAddr = tmpConn.LocalAddr().String()
				} else {
					localAddr = v
				}
				go s.newUdpConn(localAddr, string(lAddr), string(pwd))
			}
		}
	}
	if mainError == nil {
		mainError = net.ErrClosed
	}
	s.stopWithError(mainError)
}

func (s *TRPClient) newUdpConn(localAddr, rAddr string, md5Password string) {
	var localConn net.PacketConn
	var err error
	var remoteAddress string
	if remoteAddress, localConn, err = handleP2PUdp(localAddr, rAddr, md5Password, common.WORK_P2P_PROVIDER); err != nil {
		s.logError("%v", err)
		return
	}
	l, err := kcp.ServeConn(nil, 150, 3, localConn)
	if err != nil {
		s.logError("%v", err)
		return
	}
	s.logTrace("start local p2p udp listen, local address %s", localConn.LocalAddr().String())
	for {
		udpTunnel, err := l.AcceptKCP()
		if err != nil {
			s.logError("%v", err)
			l.Close()
			return
		}
		if udpTunnel.RemoteAddr().String() == string(remoteAddress) {
			conn.SetUdpSession(udpTunnel)
			s.logTrace("successful connection with client ,address %s", udpTunnel.RemoteAddr().String())
			//read link info from remote
			conn.Accept(nps_mux.NewMux(udpTunnel, s.bridgeConnType, s.disconnectTime), func(c net.Conn) {
				go s.handleChan(c)
			})
			break
		}
	}
}

// pmux tunnel
func (s *TRPClient) newChan() {
	tunnel, err := s.newConn(common.WORK_CHAN)
	if err != nil {
		// WORK_MAIN may already be up; without Close the client stays half-connected
		// (handleMain blocks, outer reconnect loop never runs). See #115.
		s.logError("connect to %s error: %v, client will reconnect", s.svrAddr, err)
		s.stopWithError(err)
		return
	}
	multiplexer := nps_mux.NewMux(tunnel.Conn, s.bridgeConnType, s.disconnectTime)
	s.mu.Lock()
	if s.isClosed() {
		s.mu.Unlock()
		multiplexer.Close()
		return
	}
	s.tunnel = multiplexer
	s.state, s.lastError = StateConnected, nil
	s.mu.Unlock()
	for {
		src, err := multiplexer.Accept()
		if err != nil {
			s.logWarn("%v", err)
			s.stopWithError(err)
			break
		}
		go s.handleChan(src)
	}
}

func (s *TRPClient) handleChan(src net.Conn) {
	lk, err := conn.NewConn(src).GetLinkInfo()
	if err != nil || lk == nil {
		src.Close()
		s.logError("get connection info from server error %v", err)
		return
	}
	switch lk.ConnType {
	case "tcp", "udp", "http", "udp5":
	default:
		s.logWarn("unsupported link connection type %q", lk.ConnType)
		src.Close()
		return
	}
	var remoteAddress *net.TCPAddr
	if (lk.ProtoVersion == "V1" || lk.ProtoVersion == "V2") && lk.RemoteAddr != "" {
		host, portText, addressErr := net.SplitHostPort(lk.RemoteAddr)
		port, portErr := strconv.Atoi(portText)
		address := net.ParseIP(host)
		if addressErr != nil || portErr != nil || address == nil || port < 1 || port > 65535 {
			s.logWarn("invalid PROXY protocol source address %q", lk.RemoteAddr)
			src.Close()
			return
		}
		remoteAddress = &net.TCPAddr{IP: address, Port: port}
	}
	//host for target processing
	lk.Host = common.FormatAddress(lk.Host)
	//if Conn type is http, read the request and log
	if lk.ConnType == "http" {
		if targetConn, err := net.DialTimeout(common.CONN_TCP, lk.Host, lk.Option.Timeout); err != nil {
			s.logWarn("connect to %s error %s", lk.Host, err.Error())
			src.Close()
		} else {
			srcConn := conn.GetConn(src, lk.Crypt, lk.Compress, nil, false)
			go func() {
				common.CopyBuffer(srcConn, targetConn)
				srcConn.Close()
				targetConn.Close()
			}()
			br := bufio.NewReader(srcConn)
			for {
				if r, err := http.ReadRequest(br); err != nil {
					srcConn.Close()
					targetConn.Close()
					break
				} else {
					remoteAddr := strings.TrimSpace(r.Header.Get("X-Forwarded-For"))
					if len(remoteAddr) == 0 {
						remoteAddr = r.RemoteAddr
					}
					s.logTrace("http request, method %s, host %s, url %s, remote address %s", r.Method, r.Host, r.URL.Path, remoteAddr)
					r.Write(targetConn)
				}
			}
		}
		return
	}
	if lk.ConnType == "udp5" {
		s.logTrace("new %s connection with the goal of %s, remote address:%s", lk.ConnType, lk.Host, lk.RemoteAddr)
		s.handleUdp(src)
		return
	}
	//connect to target if conn type is tcp or udp
	if targetConn, err := net.DialTimeout(lk.ConnType, lk.Host, lk.Option.Timeout); err != nil {
		s.logWarn("connect to %s error %s", lk.Host, err.Error())
		src.Close()
	} else {
		s.logTrace("new %s connection with the goal of %s, remote address:%s", lk.ConnType, lk.Host, lk.RemoteAddr)

		if lk.ProtoVersion == "V1" || lk.ProtoVersion == "V2" {
			var addr = targetConn.RemoteAddr()
			if remoteAddress != nil {
				addr = remoteAddress
			}

			var version byte

			if lk.ProtoVersion == "V1" {
				version = 1
			} else if lk.ProtoVersion == "V2" {
				version = 2
			}

			transportProtocol := proxyproto.TCPv4
			if strings.Contains(addr.String(), ".") {
				transportProtocol = proxyproto.TCPv4
			} else {
				transportProtocol = proxyproto.TCPv6
			}

			header := &proxyproto.Header{
				Command:           proxyproto.PROXY,
				SourceAddr:        addr,
				DestinationAddr:   targetConn.RemoteAddr(),
				Version:           version,
				TransportProtocol: transportProtocol,
			}

			_, err2 := header.WriteTo(targetConn)
			if err2 != nil {
				s.logError("%v", err2)
			}
		}

		conn.CopyWaitGroup(src, targetConn, lk.Crypt, lk.Compress, nil, nil, false, nil, nil, nil)
	}
}

func (s *TRPClient) handleUdp(serverConn net.Conn) {
	// bind a local udp port
	local, err := net.ListenUDP("udp", nil)
	defer serverConn.Close()
	if err != nil {
		s.logError("bind local udp port error %s", err.Error())
		return
	}
	defer local.Close()
	go func() {
		defer serverConn.Close()
		b := common.BufPoolUdp.Get().([]byte)
		defer common.BufPoolUdp.Put(b)
		var buf bytes.Buffer
		for {
			n, raddr, err := local.ReadFrom(b)
			if err != nil {
				s.logError("read data from remote server error %s", err.Error())
				return
			}
			buf.Reset()
			dgram := common.NewUDPDatagram(common.NewUDPHeader(0, 0, common.ToSocksAddr(raddr)), b[:n])
			dgram.Write(&buf)
			data, err := conn.GetLenBytes(buf.Bytes())
			if err != nil {
				s.logWarn("get len bytes error %s", err.Error())
				continue
			}
			if _, err := serverConn.Write(data); err != nil {
				s.logError("write data to remote  error %s", err.Error())
				return
			}
		}
	}()
	b := common.BufPoolUdp.Get().([]byte)
	defer common.BufPoolUdp.Put(b)
	for {
		n, err := serverConn.Read(b)
		if err != nil {
			s.logError("read udp data from server error %s", err.Error())
			return
		}

		udpData, err := common.ReadUDPDatagram(bytes.NewReader(b[:n]))
		if err != nil {
			s.logError("unpack data error %s", err.Error())
			return
		}
		raddr, err := net.ResolveUDPAddr("udp", udpData.Header.Addr.String())
		if err != nil {
			s.logError("build remote addr err %s", err.Error())
			continue // drop silently
		}
		_, err = local.WriteTo(udpData.Data, raddr)
		if err != nil {
			s.logError("write data to remote %s error %s", raddr.String(), err.Error())
			return
		}
	}
}

// Whether the monitor channel is closed
func (s *TRPClient) ping() {
	ticker := time.NewTicker(time.Second * 5)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			// tunnel still nil: newChan failed or still connecting; if Close already ran, closeCh fires.
			// tunnel established then closed: tear down so outer loop can reconnect.
			s.mu.RLock()
			tunnel := s.tunnel
			s.mu.RUnlock()
			if tunnel != nil && tunnel.IsClose() {
				s.stopWithError(net.ErrClosed)
				return
			}
		case <-s.closeCh:
			return
		}
	}
}

func (s *TRPClient) Close() {
	s.once.Do(s.closing)
	s.mu.Lock()
	s.state, s.lastError = StateStopped, nil
	s.mu.Unlock()
}

func (s *TRPClient) closing() {
	s.cancel()
	// unblock ping; safe: closing runs only once via once.Do
	select {
	case <-s.closeCh:
	default:
		close(s.closeCh)
	}
	s.mu.Lock()
	tunnel, signal := s.tunnel, s.signal
	s.tunnel, s.signal = nil, nil
	s.mu.Unlock()
	if tunnel != nil {
		_ = tunnel.Close()
	}
	if signal != nil {
		_ = signal.Close()
	}
}
