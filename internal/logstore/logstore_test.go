package logstore

import (
	"testing"
	"time"
)

func TestAddSequenceAndList(t *testing.T) {
	store := New(5)
	base := time.Unix(1_700_000_000, 0).UTC()
	for i := 0; i < 3; i++ {
		entry := store.Add(Entry{Domain: "example.test", QType: "A", Cache: OutcomeMiss, Time: base.Add(time.Duration(i) * time.Second)})
		if entry.Seq != uint64(i+1) {
			t.Errorf("entry %d seq = %d, want %d", i, entry.Seq, i+1)
		}
	}
	if store.Len() != 3 || store.LastSeq() != 3 {
		t.Fatalf("len=%d lastSeq=%d", store.Len(), store.LastSeq())
	}
	list := store.List()
	if len(list) != 3 || list[0].Seq != 1 || list[2].Seq != 3 {
		t.Fatalf("unexpected list order: %+v", list)
	}
	// A zero Time gets filled automatically.
	entry := store.Add(Entry{Domain: "time.test"})
	if entry.Time.IsZero() {
		t.Error("Add did not assign a timestamp")
	}
	if entry.Seq != 4 {
		t.Errorf("next seq = %d, want 4", entry.Seq)
	}
}

func TestRingEvictionPreservesOrder(t *testing.T) {
	store := New(3)
	for i := 1; i <= 5; i++ {
		store.Add(Entry{Domain: string(rune('a' + i - 1))})
	}
	list := store.List()
	if len(list) != 3 {
		t.Fatalf("len = %d, want 3", len(list))
	}
	for i, wantSeq := range []uint64{3, 4, 5} {
		if list[i].Seq != wantSeq {
			t.Errorf("list[%d].Seq = %d, want %d (domains=%v)", i, list[i].Seq, wantSeq, domains(list))
		}
	}
	// Wrap around again so the backing array start moves through zero.
	for i := 6; i <= 9; i++ {
		store.Add(Entry{Domain: "wrap"})
	}
	list = store.List()
	for i, wantSeq := range []uint64{7, 8, 9} {
		if list[i].Seq != wantSeq {
			t.Errorf("after wrap list[%d].Seq = %d, want %d", i, list[i].Seq, wantSeq)
		}
	}
}

func domains(list []Entry) []string {
	out := make([]string, len(list))
	for i, e := range list {
		out[i] = e.Domain
	}
	return out
}

func TestSinceAndClear(t *testing.T) {
	store := New(10)
	for i := 0; i < 5; i++ {
		store.Add(Entry{Domain: "x"})
	}
	if got := store.Since(2); len(got) != 3 || got[0].Seq != 3 || got[2].Seq != 5 {
		t.Fatalf("Since(2) = %+v", got)
	}
	if got := store.Since(5); len(got) != 0 {
		t.Errorf("Since(5) = %+v, want empty", got)
	}
	last := store.Clear()
	if last != 5 {
		t.Errorf("Clear lastSeq = %d, want 5", last)
	}
	if store.Len() != 0 || len(store.List()) != 0 || len(store.Since(0)) != 0 {
		t.Errorf("store not empty after Clear")
	}
	next := store.Add(Entry{Domain: "after-clear"})
	if next.Seq != 6 {
		t.Errorf("sequence after clear = %d, want 6 (must stay monotonic)", next.Seq)
	}
	got := store.Since(5)
	if len(got) != 1 || got[0].Domain != "after-clear" {
		t.Errorf("Since(5) after clear = %+v", got)
	}
	if store.Since(0)[0].Seq != 6 {
		t.Errorf("Since(0) after clear = %+v", store.Since(0))
	}
}

func TestDefaultsAndCapacity(t *testing.T) {
	store := New(0)
	if store.Capacity() != 2000 {
		t.Errorf("default capacity = %d, want 2000", store.Capacity())
	}
	small := New(2)
	small.Add(Entry{Domain: "one"})
	if small.Len() != 1 {
		t.Errorf("len = %d", small.Len())
	}
}
