package file

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Saving a store must not copy the sync.Map: a copy races with concurrent
// writers and with the map's lazy initialisation (run with -race).
func TestStoreToJsonFileWhileWriting(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "conf"), 0755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		db := NewJsonDb(dir)
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(4)
		go func() { defer wg.Done(); <-start; db.Clients.Store(i, &Client{Id: i, Cnf: &Config{}, Flow: &Flow{}}) }()
		go func() { defer wg.Done(); <-start; db.StoreClientsToJsonFile() }()
		go func() {
			defer wg.Done()
			<-start
			db.Tasks.Store(i, &Tunnel{Id: i, Client: &Client{Id: i}, Flow: &Flow{}, Target: &Target{}})
		}()
		go func() { defer wg.Done(); <-start; db.StoreTasksToJsonFile() }()
		close(start)
		wg.Wait()
	}
}
