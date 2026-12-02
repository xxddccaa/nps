package conn

import (
	"errors"
	"net"
	"strings"
	"sync"

	"github.com/astaxie/beego/logs"
	"github.com/xtaci/kcp-go"
)

// ManagedListener is a TCP listener whose Close may run before or while
// ListenAndProcess creates it: tunnels are started in a goroutine and can be
// stopped right away, and a listener created after Close would stay bound.
type ManagedListener struct {
	mu     sync.Mutex
	l      net.Listener
	closed bool
}

// ListenAndProcess listens on addr and serves connections with f until Close.
func (m *ManagedListener) ListenAndProcess(addr string, f func(c net.Conn)) error {
	return m.ListenAndProcessBound(addr, nil, f)
}

// ListenAndProcessBound is ListenAndProcess that calls bound, if not nil,
// once the listener exists and before the first Accept. It is never called
// when listening fails or Close came first.
func (m *ManagedListener) ListenAndProcessBound(addr string, bound func(), f func(c net.Conn)) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		l.Close()
		return errors.New("listener closed before it started")
	}
	m.l = l
	m.mu.Unlock()
	if bound != nil {
		bound()
	}
	Accept(l, f)
	return nil
}

func (m *ManagedListener) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	if m.l == nil {
		return nil
	}
	return m.l.Close()
}

func NewKcpListenerAndProcess(addr string, f func(c net.Conn)) error {
	kcpListener, err := kcp.ListenWithOptions(addr, nil, 150, 3)
	if err != nil {
		logs.Error(err)
		return err
	}
	for {
		c, err := kcpListener.AcceptKCP()
		SetUdpSession(c)
		if err != nil {
			logs.Warn(err)
			continue
		}
		go f(c)
	}
	return nil
}

func Accept(l net.Listener, f func(c net.Conn)) {
	for {
		c, err := l.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || strings.Contains(err.Error(), "use of closed network connection") {
				break
			}
			if strings.Contains(err.Error(), "the mux has closed") {
				break
			}
			logs.Warn(err)
			continue
		}
		if c == nil {
			logs.Warn("nil connection")
			break
		}
		go f(c)
	}
}
