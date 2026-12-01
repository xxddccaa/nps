package nps_mux

import (
	"sync"
)

type connMap struct {
	cMap map[int32]*conn
	//closeCh chan struct{}
	sync.RWMutex
}

func NewConnMap() *connMap {
	cMap := &connMap{
		cMap: make(map[int32]*conn),
	}
	return cMap
}

func (s *connMap) Size() (n int) {
	s.RLock()
	n = len(s.cMap)
	s.RUnlock()
	return
}

func (s *connMap) Get(id int32) (*conn, bool) {
	s.RLock()
	v, ok := s.cMap[id]
	s.RUnlock()
	if ok && v != nil {
		return v, true
	}
	return nil, false
}

func (s *connMap) Set(id int32, v *conn) {
	s.Lock()
	s.cMap[id] = v
	s.Unlock()
}

func (s *connMap) Close() {
	// Snapshot under the lock: readSession may still Set while the mux closes,
	// and conn.Close calls Delete, so closing cannot happen while holding it.
	s.RLock()
	conns := make([]*conn, 0, len(s.cMap))
	for _, v := range s.cMap {
		conns = append(conns, v)
	}
	s.RUnlock()
	for _, v := range conns {
		_ = v.Close()
	}
}

func (s *connMap) Delete(id int32) {
	s.Lock()
	delete(s.cMap, id)
	s.Unlock()
}
