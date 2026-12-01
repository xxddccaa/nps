package tests

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"time"

	"ehang.io/nps/lib/common"
	"ehang.io/nps/lib/conn"
	"ehang.io/nps/lib/crypt"
	"ehang.io/nps/lib/version"
)

var errBridgeAuth = errors.New("bridge rejected the verify key")

const bridgeIOTimeout = 10 * time.Second

// bridgeHello performs the version exchange that opens every npc connection
// (see client.newConnContext), using the real lib/conn frame helpers.
func bridgeHello(nc net.Conn) (*conn.Conn, error) {
	nc.SetDeadline(time.Now().Add(bridgeIOTimeout))
	c := conn.NewConn(nc)
	if _, err := c.Write([]byte(common.CONN_TEST)); err != nil {
		return nil, err
	}
	if err := c.WriteLenContent([]byte(version.GetVersion())); err != nil {
		return nil, err
	}
	if err := c.WriteLenContent([]byte(version.VERSION)); err != nil {
		return nil, err
	}
	if _, err := c.GetShortContent(32); err != nil {
		return nil, err
	}
	return c, nil
}

// bridgeHandshakeDigest completes the handshake with an explicit 32-byte
// digest, so tests can send digests that no real npc would compute.
func bridgeHandshakeDigest(addr, digest, workType string) (*conn.Conn, error) {
	nc, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return nil, err
	}
	c, err := bridgeHello(nc)
	if err == nil {
		_, err = c.Write([]byte(digest))
	}
	var flag string
	if err == nil {
		flag, err = c.ReadFlag()
	}
	if err == nil && flag == common.VERIFY_EER {
		err = errBridgeAuth
	} else if err == nil && flag != common.VERIFY_SUCCESS {
		err = fmt.Errorf("unexpected authentication reply %q", flag)
	}
	if err == nil {
		_, err = c.Write([]byte(workType))
	}
	if err != nil {
		nc.Close()
		return nil, err
	}
	return c, nil
}

func bridgeHandshake(addr, vkey, workType string) (*conn.Conn, error) {
	return bridgeHandshakeDigest(addr, crypt.Md5(vkey), workType)
}

// bridgeResponsive proves the accept loop and a handshake goroutine are alive
// without needing any valid key.
func bridgeResponsive(addr string) error {
	nc, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return err
	}
	defer nc.Close()
	_, err = bridgeHello(nc)
	return err
}

// configChannel is the WORK_CONFIG connection npc uses for config-file mode.
type configChannel struct {
	c     *conn.Conn
	isPub bool
}

func openConfigChannel(addr, vkey string) (*configChannel, error) {
	c, err := bridgeHandshake(addr, vkey, common.WORK_CONFIG)
	if err != nil {
		return nil, err
	}
	ch := &configChannel{c: c}
	ch.arm()
	if err = binary.Read(c, binary.LittleEndian, &ch.isPub); err != nil {
		c.Close()
		return nil, fmt.Errorf("config channel refused: %w", err)
	}
	return ch, nil
}

func (ch *configChannel) arm() { ch.c.SetDeadline(time.Now().Add(bridgeIOTimeout)) }

func (ch *configChannel) close() { ch.c.Close() }

// newConf sends NEW_CONF and returns the vkey issued by the server.
func (ch *configChannel) newConf(payload any) (vkey string, ok bool) {
	ch.arm()
	if _, err := ch.c.SendInfo(payload, common.NEW_CONF); err != nil || !ch.c.GetAddStatus() {
		return "", false
	}
	b, err := ch.c.GetShortContent(16)
	if err != nil {
		return "", false
	}
	return string(b), true
}

func (ch *configChannel) newHost(payload any) bool {
	ch.arm()
	_, err := ch.c.SendInfo(payload, common.NEW_HOST)
	return err == nil && ch.c.GetAddStatus()
}

func (ch *configChannel) newTask(payload any) bool {
	ch.arm()
	_, err := ch.c.SendInfo(payload, common.NEW_TASK)
	return err == nil && ch.c.GetAddStatus()
}

// sendRaw writes bytes that are not a well-formed frame.
func (ch *configChannel) sendRaw(b []byte) error {
	ch.arm()
	_, err := ch.c.Write(b)
	return err
}

// rawFrame builds flag + int32 length + body with an arbitrary declared length.
func rawFrame(flag string, declared int32, body []byte) []byte {
	b := []byte(flag)
	b = binary.LittleEndian.AppendUint32(b, uint32(declared))
	return append(b, body...)
}

// closedByServer reports whether the server ends the connection within d.
func (ch *configChannel) closedByServer(d time.Duration) bool {
	ch.c.SetReadDeadline(time.Now().Add(d))
	buf := make([]byte, 64)
	for {
		if _, err := ch.c.Read(buf); err != nil {
			var ne net.Error
			return !(errors.As(err, &ne) && ne.Timeout())
		}
	}
}
