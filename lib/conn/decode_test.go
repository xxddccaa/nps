package conn

import (
	"bytes"
	"encoding/binary"
	"net"
	"testing"
	"time"
)

// bufConn is a net.Conn that reads from a fixed buffer and discards writes.
type bufConn struct{ *bytes.Reader }

func (bufConn) Write(b []byte) (int, error)      { return len(b), nil }
func (bufConn) Close() error                     { return nil }
func (bufConn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (bufConn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (bufConn) SetDeadline(time.Time) error      { return nil }
func (bufConn) SetReadDeadline(time.Time) error  { return nil }
func (bufConn) SetWriteDeadline(time.Time) error { return nil }

func frame(body []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, int32(len(body)))
	b.Write(body)
	return b.Bytes()
}

func newBufConn(raw []byte) *Conn { return NewConn(bufConn{bytes.NewReader(raw)}) }

var malformedInfo = [][]byte{
	nil,                         // EOF before the length
	{1, 0},                      // truncated length
	frame([]byte("null")),       // decodes to a nil pointer
	frame([]byte("{")),          // invalid JSON
	frame([]byte(`"x"`)),        // wrong JSON type
	frame([]byte("{}")),         // no Target / Cnf / Flow
	frame([]byte(`{"Target":null,"Flow":null,"Cnf":null,"Client":null}`)),
	append(frame([]byte("{}"))[:4], []byte("{")...), // length longer than body
}

// checkDecoded mirrors what bridge.getConfig dereferences after a decode.
func TestInfoDecodersRejectMalformedInput(t *testing.T) {
	for i, raw := range malformedInfo {
		if h, err := newBufConn(raw).GetHostInfo(); err == nil && (h == nil || h.Target == nil || h.Flow == nil) {
			t.Errorf("case %d: GetHostInfo = %+v without error", i, h)
		}
		if tl, err := newBufConn(raw).GetTaskInfo(); err == nil && (tl == nil || tl.Target == nil || tl.Flow == nil) {
			t.Errorf("case %d: GetTaskInfo = %+v without error", i, tl)
		}
		if c, err := newBufConn(raw).GetConfigInfo(); err == nil && (c == nil || c.Cnf == nil || c.Flow == nil) {
			t.Errorf("case %d: GetConfigInfo = %+v without error", i, c)
		}
	}
}

func TestInfoDecodersAcceptValidInput(t *testing.T) {
	h, err := newBufConn(frame([]byte(`{"Host":"a.test","Target":{"TargetStr":"1.2.3.4:80"}}`))).GetHostInfo()
	if err != nil || h.Host != "a.test" || h.Target.TargetStr != "1.2.3.4:80" || !h.NoStore {
		t.Fatalf("GetHostInfo = %+v, %v", h, err)
	}
	tl, err := newBufConn(frame([]byte(`{"Mode":"socks5","Ports":"9000"}`))).GetTaskInfo()
	if err != nil || tl.Mode != "socks5" || tl.Target == nil || !tl.NoStore {
		t.Fatalf("GetTaskInfo = %+v, %v", tl, err)
	}
}

func FuzzInfoDecoders(f *testing.F) {
	for _, raw := range malformedInfo {
		f.Add(raw)
	}
	f.Add(frame([]byte(`{"Mode":"tcp","Ports":"1-2","Target":{"TargetStr":"3-4"}}`)))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if h, err := newBufConn(raw).GetHostInfo(); err == nil && (h == nil || h.Target == nil || h.Flow == nil) {
			t.Fatalf("GetHostInfo = %+v without error", h)
		}
		if tl, err := newBufConn(raw).GetTaskInfo(); err == nil && (tl == nil || tl.Target == nil || tl.Flow == nil) {
			t.Fatalf("GetTaskInfo = %+v without error", tl)
		}
		if c, err := newBufConn(raw).GetConfigInfo(); err == nil && (c == nil || c.Cnf == nil || c.Flow == nil) {
			t.Fatalf("GetConfigInfo = %+v without error", c)
		}
	})
}
