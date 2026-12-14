package lua

import (
	"sync"
	"testing"
)

func newWeakValueState() (*State, *Table, *Table) {
	st := NewState()
	w := NewTable()
	meta := NewTable()
	meta.RawSet("__mode", "v")
	w.meta = meta
	st.applyWeakness(w)

	v := NewTable()
	w.RawSet(int64(1), v)
	st.globals.RawSet("w", w)
	st.globals.RawSet("v", v)
	return st, w, v
}

// TestWeakTablesArePerState verifies that collecting one State does not sweep
// weak tables owned by another State.  Before weakTables moved into State,
// State A's marker did not see State B's roots and could clear B's live values.
func TestWeakTablesArePerState(t *testing.T) {
	a, wa, _ := newWeakValueState()
	b, wb, _ := newWeakValueState()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			a.collectNow()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			b.collectNow()
		}
	}()
	wg.Wait()

	if wa.RawGet(int64(1)) == nil {
		t.Fatal("state A's weak value was cleared")
	}
	if wb.RawGet(int64(1)) == nil {
		t.Fatal("state B's weak value was cleared")
	}
}
