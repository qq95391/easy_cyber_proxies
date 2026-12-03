package reqtrace

import (
	"testing"
)

func TestStoreRecordsPhasesAndFirstByte(t *testing.T) {
	s := New(8)
	id := s.Add(Record{
		User: "alice", Target: "example.test:443", Network: "tcp", Node: "node-1",
		Result: "ok", SelectMS: 0.4, DialMS: 120, WaitMS: 0,
		Attempts: []Attempt{{Node: "node-1", SelectMS: 0.4, DialMS: 120, Result: "ok"}},
	})
	if id == 0 {
		t.Fatal("Add must return a non-zero id")
	}
	recs := s.Snapshot(10)
	if len(recs) != 1 || recs[0].FirstByteMS != -1 {
		t.Fatalf("pending record wrong: %+v", recs)
	}
	if recs[0].At == "" {
		t.Fatal("timestamp must be filled")
	}

	s.MarkFirstByte(id, 320.5)
	recs = s.Snapshot(1)
	if recs[0].FirstByteMS != 320.5 || recs[0].TotalMS != 320.5 {
		t.Fatalf("first byte not recorded: %+v", recs[0])
	}
	// Later bytes must not overwrite the first-byte timestamp.
	s.MarkFirstByte(id, 999)
	if recs = s.Snapshot(1); recs[0].FirstByteMS != 320.5 {
		t.Fatalf("first byte overwritten: %+v", recs[0])
	}
}

func TestStoreCloseWithoutFirstByte(t *testing.T) {
	s := New(4)
	id := s.Add(Record{Target: "example.test:80", Result: "ok", FirstByteMS: -1})
	s.Close(id, 500)
	rec := s.Snapshot(1)[0]
	if rec.Result != "closed" || rec.TotalMS != 500 {
		t.Fatalf("closed record wrong: %+v", rec)
	}
	// A late byte after close must not flip the record back to ok.
	s.MarkFirstByte(id, 600)
	if rec = s.Snapshot(1)[0]; rec.FirstByteMS >= 0 {
		t.Fatalf("late first byte applied after close: %+v", rec)
	}
}

func TestStoreRingKeepsNewest(t *testing.T) {
	s := New(2)
	s.Add(Record{Target: "a"})
	s.Add(Record{Target: "b"})
	s.Add(Record{Target: "c"})
	recs := s.Snapshot(10)
	if len(recs) != 2 || recs[0].Target != "c" || recs[1].Target != "b" {
		t.Fatalf("ring snapshot = %+v, want c,b", recs)
	}
	if got := s.Snapshot(1); len(got) != 1 || got[0].Target != "c" {
		t.Fatalf("limit = %+v", got)
	}
}

func TestSnapshotCopiesAttempts(t *testing.T) {
	s := New(2)
	attempts := []Attempt{{Node: "n1", Result: "ok"}}
	s.Add(Record{Target: "a", Attempts: attempts})
	attempts[0].Node = "mutated"
	if got := s.Snapshot(1)[0].Attempts[0].Node; got != "n1" {
		t.Fatalf("snapshot shares the caller slice: %q", got)
	}
}
