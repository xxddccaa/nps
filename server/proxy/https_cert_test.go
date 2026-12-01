package proxy

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ehang.io/nps/lib/file"
)

func selfSignedPEM(t *testing.T) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"test"}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDer, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDer}))
}

func newTestHttpsServer(t *testing.T) *HttpsServer {
	t.Helper()
	parent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { parent.Close() })
	return NewHttpsServer(parent, failingBridge{}, false, 0)
}

func storeTLSHost(t *testing.T, id int) *file.Host {
	t.Helper()
	cl := file.NewClient("tls-host", true, true)
	h := &file.Host{Id: id, Host: "tls.test", Client: cl, Flow: &file.Flow{}, Target: &file.Target{}}
	file.GetDb().JsonDb.Hosts.Store(id, h)
	t.Cleanup(func() { file.GetDb().JsonDb.Hosts.Delete(id) })
	return h
}

// handOff runs cert() and fails if it blocks: an unbuffered hand-off to a TLS
// server that never started used to leak the goroutine and the connection.
func handOff(t *testing.T, https *HttpsServer, h *file.Host, cert, key string) {
	t.Helper()
	cli, srv := net.Pipe()
	defer cli.Close()
	done := make(chan interface{}, 1)
	go func() {
		defer func() { done <- recover() }()
		https.cert(h, srv, nil, cert, key)
	}()
	select {
	case p := <-done:
		if p != nil {
			t.Fatalf("cert() panicked: %v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cert() blocked")
	}
}

func TestCertWithInvalidPemDoesNotBlock(t *testing.T) {
	https := newTestHttpsServer(t)
	handOff(t, https, storeTLSHost(t, -8001), "not a cert", "not a key")
}

// Hosts sharing one certificate used to share one listener; deleting one host
// closed and dropped it, and the next TLS connection to the other host hit a
// nil listener.
func TestCertSharedByHostsSurvivesDeletingOne(t *testing.T) {
	https := newTestHttpsServer(t)
	cert, key := selfSignedPEM(t)
	a, b := storeTLSHost(t, -8002), storeTLSHost(t, -8003)
	handOff(t, https, a, cert, key)
	handOff(t, https, b, cert, key)
	file.GetDb().JsonDb.Hosts.Delete(a.Id)
	handOff(t, https, b, cert, key)
	handOff(t, https, b, cert, key)
}

func TestReadCertFileLimits(t *testing.T) {
	dir := t.TempDir()
	ok := filepath.Join(dir, "ok.pem")
	if err := os.WriteFile(ok, []byte("-----BEGIN CERTIFICATE-----"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCertFile(ok); err != nil {
		t.Fatalf("regular file rejected: %v", err)
	}
	big := filepath.Join(dir, "big.pem")
	if err := os.WriteFile(big, make([]byte, maxCertFileSize+1), 0600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{big, dir, "/dev/zero", filepath.Join(dir, "missing")} {
		if _, err := readCertFile(p); err == nil {
			t.Errorf("readCertFile(%q) accepted", p)
		}
	}
}
