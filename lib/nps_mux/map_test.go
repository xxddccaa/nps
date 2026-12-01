package nps_mux

import (
	"sync"
	"testing"
)

// Mux.Close closes every stream while readSession may still register new
// ones; ranging over the map without the lock is a fatal concurrent map
// iteration and write. Run with -race.
func TestConnMapCloseWhileSetting(t *testing.T) {
	m := &Mux{bw: NewBandwidth(nil)}
	m.isClose.Store(true)
	for round := 0; round < 50; round++ {
		cm := NewConnMap()
		m.connMap = cm
		for i := int32(0); i < 50; i++ {
			cm.Set(i, NewConn(i, m))
		}
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			for i := int32(50); i < 200; i++ {
				cm.Set(i, NewConn(i, m))
			}
		}()
		go func() { defer wg.Done(); cm.Close() }()
		wg.Wait()
	}
}
