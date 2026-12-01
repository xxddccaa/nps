package controllers_test

import (
	"net"
	"strconv"
	"sync"
	"testing"

	"ehang.io/nps/server"
)

type bindOnCloseService struct {
	address  string
	mutex    sync.Mutex
	listener net.Listener
}

func (service *bindOnCloseService) Start() error { return nil }

func (service *bindOnCloseService) Close() error {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if service.listener != nil {
		return nil
	}
	listener, err := net.Listen("tcp", service.address)
	service.listener = listener
	return err
}

func TestTunnelRestartFailureIsReported(t *testing.T) {
	tunnel := newPausedTunnel(t)
	tunnel.Status = true
	service := &bindOnCloseService{address: net.JoinHostPort("0.0.0.0", strconv.Itoa(tunnel.Port))}
	server.RunList.Store(tunnel.Id, service)
	t.Cleanup(func() {
		service.mutex.Lock()
		defer service.mutex.Unlock()
		if service.listener != nil {
			service.listener.Close()
		}
	})
	result := ajax(t, loginAdmin(t), "/index/edit", tunnelEditForm(tunnel))
	if result.Status(t) != 0 {
		t.Fatalf("restart failure reported success: %s", result.Body)
	}
	if tunnel.Status {
		t.Fatal("failed restart left the tunnel marked as running")
	}
	if _, running := server.RunList.Load(tunnel.Id); running {
		t.Fatal("failed restart left a running service")
	}
}
