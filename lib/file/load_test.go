package file

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ehang.io/nps/lib/common"
)

func writeStore(t *testing.T, path string, entries ...string) {
	t.Helper()
	var b strings.Builder
	for _, e := range entries {
		b.WriteString(e + "\n" + common.CONN_DATA_SEQ)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
}

// A single null or malformed record used to panic during startup, and
// records that failed to parse were silently dropped and then overwritten by
// the next periodic save.
func TestLoadToleratesBrokenRecords(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "conf"), 0700); err != nil {
		t.Fatal(err)
	}
	db := NewJsonDb(dir)
	writeStore(t, db.ClientFilePath,
		`{"Id":1,"VerifyKey":"good","Status":true}`,
		`null`,
		`{"Id":2,`,
		`{"Id":3,"VerifyKey":"nocnf","Cnf":null,"Flow":null}`)
	writeStore(t, db.TaskFilePath,
		`{"Id":10,"Mode":"tcp","Port":1,"Client":{"Id":1},"Target":{"TargetStr":"22"}}`,
		`{"Id":11,"Mode":"tcp","Client":null}`,
		`{"Id":12,"Mode":"tcp"}`,
		`null`,
		`{"Id":13,"Mode":"tcp","Client":{"Id":3}}`)
	writeStore(t, db.HostFilePath,
		`{"Id":20,"Host":"a.test","Client":{"Id":1},"Target":{"TargetStr":"80"}}`,
		`{"Id":21,"Host":"b.test","Client":null}`,
		`null`,
		`{"Id":22,"Host":"c.test","Client":{"Id":3}}`)

	db.LoadClientFromJsonFile()
	db.LoadTaskFromJsonFile()
	db.LoadHostFromJsonFile()

	c3, err := db.GetClient(3)
	if err != nil || c3.Cnf == nil || c3.Flow == nil {
		t.Fatalf("client without Cnf/Flow not defaulted: %+v, %v", c3, err)
	}
	if _, ok := db.Clients.Load(1); !ok {
		t.Fatal("valid client lost")
	}
	t13, ok := db.Tasks.Load(13)
	if !ok || t13.(*Tunnel).Target == nil || t13.(*Tunnel).Flow == nil {
		t.Fatalf("task without Target/Flow not defaulted: %+v", t13)
	}
	if _, ok := db.Tasks.Load(10); !ok {
		t.Fatal("valid task lost")
	}
	h22, ok := db.Hosts.Load(22)
	if !ok || h22.(*Host).Target == nil || h22.(*Host).Flow == nil {
		t.Fatalf("host without Target/Flow not defaulted: %+v", h22)
	}
	for _, p := range []string{db.ClientFilePath, db.TaskFilePath, db.HostFilePath} {
		backups, _ := filepath.Glob(p + ".corrupt-*")
		if len(backups) != 1 {
			t.Errorf("%s: %d backups of the unparsable original, want 1", filepath.Base(p), len(backups))
		}
	}
}
