package common

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestUDPDatagramRejectsMalformedLengths(testingContext *testing.T) {
	oversized := append([]byte{0, 0, 0, ipV4, 127, 0, 0, 1, 0, 80}, make([]byte, PoolSizeUdp)...)
	for name, payload := range map[string][]byte{
		"short-ipv4": {0, 0, 0, ipV4, 127}, "short-ipv6": {0, 0, 0, ipV6, 0},
		"short-domain": {0, 0, 0, domainName, 255}, "oversized-extension": {255, 255, 0, ipV4, 127}, "oversized-standard": oversized,
	} {
		testingContext.Run(name, func(testingContext *testing.T) {
			defer func() {
				if panicValue := recover(); panicValue != nil {
					testingContext.Errorf("malformed datagram panicked: %v", panicValue)
				}
			}()
			if _, err := ReadUDPDatagram(bytes.NewReader(payload)); err == nil {
				testingContext.Error("malformed datagram was accepted")
			}
		})
	}
}

func TestUDPDatagramValidFramesAndStreamingBoundary(testingContext *testing.T) {
	frame := []byte{0, 0, 0, ipV4, 127, 0, 0, 1, 0x1f, 0x90, 'a', 'b', 'c'}
	datagram, err := ReadUDPDatagram(bytes.NewReader(frame))
	if err != nil || datagram.Header.Addr.String() != "127.0.0.1:8080" || string(datagram.Data) != "abc" {
		testingContext.Fatalf("standard frame: %+v, %v", datagram, err)
	}
	binary.BigEndian.PutUint16(frame[:2], 3)
	stream := bytes.NewReader(append(append([]byte{}, frame...), frame...))
	for iteration := 0; iteration < 2; iteration++ {
		datagram, err = ReadUDPDatagram(stream)
		if err != nil || string(datagram.Data) != "abc" {
			testingContext.Fatalf("extended frame: %+v, %v", datagram, err)
		}
	}
	if stream.Len() != 0 {
		testingContext.Fatal("extended frame discarded or retained bytes")
	}
}

func FuzzReadUDPDatagram(fuzzing *testing.F) {
	for _, seed := range [][]byte{{}, {0, 0, 0, ipV4, 127}, {255, 255, 0, ipV4, 0}, {0, 0, 0, domainName, 255}, {0, 0, 0, ipV4, 127, 0, 0, 1, 0, 80}} {
		fuzzing.Add(seed)
	}
	fuzzing.Fuzz(func(testingContext *testing.T, payload []byte) {
		datagram, err := ReadUDPDatagram(bytes.NewReader(payload))
		if err == nil && (datagram == nil || datagram.Header == nil || datagram.Header.Addr == nil || len(datagram.Data) > PoolSizeUdp) {
			testingContext.Fatal("invalid successful datagram")
		}
	})
}
