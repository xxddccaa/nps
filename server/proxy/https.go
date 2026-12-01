package proxy

import (
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"ehang.io/nps/lib/cache"
	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/conn"
	"ehang.io/nps/lib/crypt"
	"ehang.io/nps/lib/file"
	"github.com/astaxie/beego/logs"
	"github.com/pkg/errors"
)

type HttpsServer struct {
	httpServer
	listener net.Listener
	// hostListeners maps a host id to its *hostTLS. Each host gets its own
	// TLS server, so deleting one host never stops another sharing its cert.
	hostListeners sync.Map
	certMu        sync.Mutex
}

type hostTLS struct {
	cert, key string
	l         *HttpsListener
}

func NewHttpsServer(l net.Listener, bridge NetBridge, useCache bool, cacheLen int) *HttpsServer {
	https := &HttpsServer{listener: l}
	https.bridge = bridge
	https.useCache = useCache
	if useCache {
		https.cache = cache.New(cacheLen)
	}
	return https
}

// start https server
func (https *HttpsServer) Start() error {

	conn.Accept(https.listener, func(c net.Conn) {
		_ = c.SetReadDeadline(time.Now().Add(handshakeTimeout))
		serverName, rb := GetServerNameFromClientHello(c)
		_ = c.SetReadDeadline(time.Time{})
		if serverName == "" {
			serverName = getFallbackServerName()
			logs.Debug("https fallback server name result, remote addr %s, server name %q", c.RemoteAddr().String(), serverName)
		}
		r := buildHttpsRequest(serverName)
		if host, err := file.GetDb().GetInfoByHost(serverName, r); err != nil {
			c.Close()
			logs.Debug("https host lookup failed, server name %q, remote addr %s, error %v", serverName, c.RemoteAddr().String(), err)
			return
		} else {
			if host.CertFilePath == "" || host.KeyFilePath == "" {
				logs.Debug("加载客户端本地证书")
				https.handleHttps2(c, serverName, rb, r)
			} else {
				logs.Debug("使用上传证书")

				// 判断是路径还是证书，-----BEGIN 开头的为证书
				if strings.Contains(host.CertFilePath, "-----BEGIN") || strings.Contains(host.KeyFilePath, "-----BEGIN") {
					logs.Debug("通过上传文件加载证书")
					https.cert(host, c, rb, host.CertFilePath, host.KeyFilePath)
				} else {
					logs.Debug("通过路径加载证书")
					if !common.FileExists(host.CertFilePath) || !common.FileExists(host.KeyFilePath) {
						c.Close()
						logs.Error("证书或秘钥文件不存在", host.KeyFilePath, host.CertFilePath)
						return
					}

					cert, err := readCertFile(host.CertFilePath)
					if err != nil {
						c.Close()
						logs.Error("加载证书失败", err)
						return
					}
					key, err := readCertFile(host.KeyFilePath)
					if err != nil {
						c.Close()
						logs.Error("加载证书秘钥失败", err)
						return
					}

					https.cert(host, c, rb, string(cert), string(key))

				}

			}
		}
	})

	//var err error
	//if https.errorContent, err = common.ReadAllFromFile(filepath.Join(common.GetRunPath(), "web", "static", "page", "error.html")); err != nil {
	//	https.errorContent = []byte("nps 404")
	//}
	//if b, err := beego.AppConfig.Bool("https_just_proxy"); err == nil && b {
	//	conn.Accept(https.listener, func(c net.Conn) {
	//		https.handleHttps(c)
	//	})
	//} else {
	//	//start the default listener
	//	certFile := beego.AppConfig.String("https_default_cert_file")
	//	keyFile := beego.AppConfig.String("https_default_key_file")
	//	if common.FileExists(certFile) && common.FileExists(keyFile) {
	//		l := NewHttpsListener(https.listener)
	//		https.NewHttps(l, certFile, keyFile)
	//		https.httpsListenerMap.Store("default", l)
	//	}
	//	conn.Accept(https.listener, func(c net.Conn) {
	//		serverName, rb := GetServerNameFromClientHello(c)
	//		//if the clientHello does not contains sni ,use the default ssl certificate
	//		if serverName == "" {
	//			serverName = "default"
	//		}
	//		var l *HttpsListener
	//		if v, ok := https.httpsListenerMap.Load(serverName); ok {
	//			l = v.(*HttpsListener)
	//		} else {
	//			r := buildHttpsRequest(serverName)
	//			if host, err := file.GetDb().GetInfoByHost(serverName, r); err != nil {
	//				c.Close()
	//				logs.Notice("the url %s can't be parsed!,remote addr %s", serverName, c.RemoteAddr().String())
	//				return
	//			} else {
	//				if !common.FileExists(host.CertFilePath) || !common.FileExists(host.KeyFilePath) {
	//					//if the host cert file or key file is not set ,use the default file
	//					if v, ok := https.httpsListenerMap.Load("default"); ok {
	//						l = v.(*HttpsListener)
	//					} else {
	//						c.Close()
	//						logs.Error("the key %s cert %s file is not exist", host.KeyFilePath, host.CertFilePath)
	//						return
	//					}
	//				} else {
	//					l = NewHttpsListener(https.listener)
	//					https.NewHttps(l, host.CertFilePath, host.KeyFilePath)
	//					https.httpsListenerMap.Store(serverName, l)
	//				}
	//			}
	//		}
	//		acceptConn := conn.NewConn(c)
	//		acceptConn.Rb = rb
	//		l.acceptConn <- acceptConn
	//	})
	//}
	return nil
}

func getFallbackServerName() string {
	global := file.GetDb().GetGlobal()
	if global == nil {
		return ""
	}
	serverName := strings.TrimSpace(global.ServerUrl)
	if serverName == "" {
		return ""
	}
	if strings.Contains(serverName, "://") {
		if u, err := url.Parse(serverName); err == nil && u.Host != "" {
			serverName = u.Host
		}
	}
	if i := strings.Index(serverName, "/"); i >= 0 {
		serverName = serverName[:i]
	}
	serverName = common.GetIpByAddr(serverName)
	serverName = strings.TrimSpace(serverName)
	if serverName == "" {
		return ""
	}
	ip := net.ParseIP(serverName)
	if ip != nil && ip.IsUnspecified() {
		return ""
	}
	return serverName
}

func (https *HttpsServer) cert(host *file.Host, c net.Conn, rb []byte, certPEM string, keyPEM string) {
	https.releaseDeletedHosts()
	l, err := https.hostListener(host.Id, certPEM, keyPEM)
	if err != nil {
		logs.Error("host %d certificate error: %v", host.Id, err)
		c.Close()
		return
	}
	acceptConn := conn.NewConn(c)
	acceptConn.Rb = rb
	if !l.deliver(acceptConn) {
		c.Close()
	}
}

// releaseDeletedHosts stops the TLS servers of hosts that no longer exist.
func (https *HttpsServer) releaseDeletedHosts() {
	https.hostListeners.Range(func(key, value interface{}) bool {
		if _, err := file.GetDb().GetHostById(key.(int)); err != nil {
			value.(*hostTLS).l.Close()
			https.hostListeners.Delete(key)
		}
		return true
	})
}

// hostListener returns the running TLS server for a host, starting a new one
// when the certificate changed. The pair is validated first: a server that
// fails to start would leave connections waiting on it forever.
func (https *HttpsServer) hostListener(id int, certPEM, keyPEM string) (*HttpsListener, error) {
	https.certMu.Lock()
	defer https.certMu.Unlock()
	var old *HttpsListener
	if v, ok := https.hostListeners.Load(id); ok {
		ht := v.(*hostTLS)
		if ht.cert == certPEM && ht.key == keyPEM && !ht.l.closed() {
			return ht.l, nil
		}
		old = ht.l
	}
	if _, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM)); err != nil {
		return nil, err
	}
	l := NewHttpsListener(https.listener)
	https.NewHttps(l, certPEM, keyPEM)
	https.hostListeners.Store(id, &hostTLS{cert: certPEM, key: keyPEM, l: l})
	if old != nil {
		old.Close()
	}
	return l, nil
}

// maxCertFileSize bounds certificate files read from the server's disk.
const maxCertFileSize = 1 << 20

// readCertFile reads a certificate or key stored as a path; only small regular
// files qualify, so a path such as /dev/zero cannot exhaust memory.
func readCertFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxCertFileSize {
		return nil, fmt.Errorf("%s is not a certificate file", path)
	}
	return io.ReadAll(io.LimitReader(f, maxCertFileSize))
}

// handle the https which is just proxy to other client
func (https *HttpsServer) handleHttps2(c net.Conn, hostName string, rb []byte, r *http.Request) {
	var targetAddr string
	var host *file.Host
	var err error
	if host, err = file.GetDb().GetInfoByHost(hostName, r); err != nil {
		c.Close()
		logs.Debug("the url %s can't be parsed!", hostName)
		return
	}
	if err := https.CheckFlowAndConnNum(host.Client); err != nil {
		logs.Debug("client id %d, host id %d, error %s, when https connection", host.Client.Id, host.Id, err.Error())
		c.Close()
		return
	}
	defer host.Client.AddConn()
	if err = https.auth(r, conn.NewConn(c), host.Client.Cnf.U, host.Client.Cnf.P); err != nil {
		logs.Warn("auth error", err, r.RemoteAddr)
		return
	}
	if targetAddr, err = host.Target.GetRandomTarget(); err != nil {
		logs.Warn(err.Error())
	}
	logs.Info("new https connection,clientId %d,host %s,remote address %s", host.Client.Id, r.Host, c.RemoteAddr().String())
	https.DealClient(conn.NewConn(c), host.Client, targetAddr, rb, common.CONN_TCP, nil, host.Client.Flow, host.Target.LocalProxy, nil, host)
}

// close
func (https *HttpsServer) Close() error {
	return https.listener.Close()
}

// new https server by cert and key file
func (https *HttpsServer) NewHttps(l *HttpsListener, certFile string, keyFile string) {
	go func() {
		// Once the server stops, pending and later hand-offs must fail fast.
		defer l.Close()
		logs.Error(https.NewServerWithTls(0, "https", l, certFile, keyFile))
	}()
}

// handle the https which is just proxy to other client
func (https *HttpsServer) handleHttps(c net.Conn) {
	hostName, rb := GetServerNameFromClientHello(c)
	var targetAddr string
	r := buildHttpsRequest(hostName)
	var host *file.Host
	var err error
	if host, err = file.GetDb().GetInfoByHost(hostName, r); err != nil {
		c.Close()
		logs.Notice("the url %s can't be parsed!", hostName)
		return
	}
	if err := https.CheckFlowAndConnNum(host.Client); err != nil {
		logs.Warn("client id %d, host id %d, error %s, when https connection", host.Client.Id, host.Id, err.Error())
		c.Close()
		return
	}
	defer host.Client.AddConn()
	if err = https.auth(r, conn.NewConn(c), host.Client.Cnf.U, host.Client.Cnf.P); err != nil {
		logs.Warn("auth error", err, r.RemoteAddr)
		return
	}
	if targetAddr, err = host.Target.GetRandomTarget(); err != nil {
		logs.Warn(err.Error())
	}
	logs.Trace("new https connection,clientId %d,host %s,remote address %s", host.Client.Id, r.Host, c.RemoteAddr().String())
	https.DealClient(conn.NewConn(c), host.Client, targetAddr, rb, common.CONN_TCP, nil, host.Client.Flow, host.Target.LocalProxy, nil, host)
}

type HttpsListener struct {
	acceptConn     chan *conn.Conn
	parentListener net.Listener
	stop           chan struct{}
	stopOnce       sync.Once
}

// https listener
func NewHttpsListener(l net.Listener) *HttpsListener {
	return &HttpsListener{parentListener: l, acceptConn: make(chan *conn.Conn), stop: make(chan struct{})}
}

// accept
func (httpsListener *HttpsListener) Accept() (net.Conn, error) {
	select {
	case httpsConn := <-httpsListener.acceptConn:
		if httpsConn == nil {
			return nil, errors.New("get connection error")
		}
		return httpsConn, nil
	case <-httpsListener.stop:
		return nil, net.ErrClosed
	}
}

// deliver hands a connection to the TLS server; it fails once that server
// has stopped instead of blocking forever.
func (httpsListener *HttpsListener) deliver(c *conn.Conn) bool {
	select {
	case httpsListener.acceptConn <- c:
		return true
	case <-httpsListener.stop:
		return false
	}
}

func (httpsListener *HttpsListener) closed() bool {
	select {
	case <-httpsListener.stop:
		return true
	default:
		return false
	}
}

// close stops the TLS server serving this listener; the parent stays open.
func (httpsListener *HttpsListener) Close() error {
	httpsListener.stopOnce.Do(func() { close(httpsListener.stop) })
	return nil
}

// addr
func (httpsListener *HttpsListener) Addr() net.Addr {
	return httpsListener.parentListener.Addr()
}

// get server name from connection by read full client hello bytes
func GetServerNameFromClientHello(c net.Conn) (string, []byte) {
	header := make([]byte, 5)
	headerN, err := io.ReadFull(c, header)
	if err != nil {
		return "", header[:headerN]
	}
	if header[0] != 0x16 {
		return "", header
	}
	recordLen := int(header[3])<<8 | int(header[4])
	if recordLen <= 0 || recordLen > 16384 {
		return "", header
	}

	body := make([]byte, recordLen)
	bodyN, err := io.ReadFull(c, body)
	if err != nil {
		return "", append(header, body[:bodyN]...)
	}

	rawBytes := append(header, body...)
	clientHello := new(crypt.ClientHelloMsg)
	if !clientHello.Unmarshal(body) {
		return "", rawBytes
	}
	return clientHello.GetServerName(), rawBytes
}

// build https request for SNI-based host lookup.
// RequestURI is set to "*" to skip Location filtering in GetInfoByHost,
// because at TLS handshake stage the actual HTTP request path is unknown.
func buildHttpsRequest(hostName string) *http.Request {
	r := new(http.Request)
	r.RequestURI = "*"
	r.URL = new(url.URL)
	r.URL.Scheme = "https"
	r.Host = hostName
	return r
}
