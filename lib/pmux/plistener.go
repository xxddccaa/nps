package pmux

import (
	"net"
	"sync/atomic"
)

type PortListener struct {
	net.Listener
	connCh  chan *PortConn
	addr    net.Addr
	isClose atomic.Bool
	done    chan struct{}
}

func NewPortListener(connCh chan *PortConn, addr net.Addr) *PortListener {
	return &PortListener{
		connCh: connCh,
		addr:   addr,
		done:   make(chan struct{}),
	}
}

// Accept reports a closed listener as net.ErrClosed because the accept loop in
// lib/conn only stops on that error; any other error makes it retry forever.
func (pListener *PortListener) Accept() (net.Conn, error) {
	if pListener.isClose.Load() {
		return nil, net.ErrClosed
	}
	select {
	case <-pListener.done:
		return nil, net.ErrClosed
	case conn := <-pListener.connCh:
		if conn != nil {
			return conn, nil
		}
		return nil, net.ErrClosed
	}
}

func (pListener *PortListener) Close() error {
	if !pListener.isClose.CompareAndSwap(false, true) {
		return net.ErrClosed
	}
	close(pListener.done)
	return nil
}

func (pListener *PortListener) Addr() net.Addr {
	return pListener.addr
}
