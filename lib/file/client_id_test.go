package file

import "testing"

func TestNewClientRejectsExistingId(t *testing.T) {
	db := newTestDb(t)
	first := newTestClient()
	if err := db.NewClient(first); err != nil {
		t.Fatal(err)
	}
	intruder := newTestClient()
	intruder.Id = first.Id
	if err := db.NewClient(intruder); err == nil {
		t.Fatal("NewClient accepted an Id that is already in use")
	}
	if got, _ := db.GetClient(first.Id); got != first {
		t.Fatalf("client %d replaced", first.Id)
	}
}
