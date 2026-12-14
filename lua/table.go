package lua

import (
	"hash/fnv"
	"math"
	"reflect"
)

type deadKey struct {
	kind byte // 0: num/bool, 1: string hash, 2: pointer identity
	num  Value
	h    uint64
	slen int
	ptr  uintptr
	idx  int
}

func strHash(s string) (uint64, int) {
	h := fnv.New64a()
	h.Write([]byte(s))
	return h.Sum64(), len(s)
}

func keyPointer(v Value) (uintptr, bool) {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Ptr, reflect.Chan, reflect.Func, reflect.Map, reflect.UnsafePointer:
		return rv.Pointer(), true
	}
	return 0, false
}

func makeDeadKey(k any, idx int) deadKey {
	d := deadKey{idx: idx}
	switch x := k.(type) {
	case string:
		d.kind = 1
		d.h, d.slen = strHash(x)
	case int64, float64, bool:
		d.kind = 0
		d.num = x
	default:
		if p, ok := keyPointer(x); ok {
			d.kind = 2
			d.ptr = p
		} else {
			d.kind = 0
			d.num = x
		}
	}
	return d
}

func (d deadKey) matches(k Value) bool {
	switch d.kind {
	case 1:
		s, ok := k.(string)
		if !ok {
			return false
		}
		h, l := strHash(s)
		return h == d.h && l == d.slen
	case 2:
		p, ok := keyPointer(k)
		return ok && p == d.ptr
	default:
		nk, ok := normKey(k)
		if !ok {
			return false
		}
		return d.num == nk
	}
}

// Table is Lua's table: an array part for 1..n plus a hash part. Insertion
// order of hash keys is preserved so that pairs() is deterministic (Lua
// leaves the order unspecified, so any order is valid).
//
// Weak tables keep their entries in the ordinary array/hash. Lua-level
// reachability (gcmark.go) is the only authority for entry liveness; the
// collector sweeps dead weak entries, so weak maps never rely on Go's GC.
type Table struct {
	arr      []Value
	hash     map[any]Value
	keys     []any
	meta     *Table
	weakKeys bool
	weakVals bool
	weakReg  bool
	deadKeys []deadKey
}

func (st *State) registerWeakTable(t *Table) {
	if t.weakReg {
		return
	}
	t.weakReg = true
	st.weakTables = append(st.weakTables, t)
}

func NewTable() *Table {
	noteLuaAlloc()
	return &Table{hash: make(map[any]Value)}
}

func normKey(k Value) (any, bool) {
	switch v := k.(type) {
	case nil:
		return nil, false
	case float64:
		if math.IsNaN(v) {
			return nil, false
		}
		if i, ok := floatToIntExact(v); ok {
			return i, true
		}
		return v, true
	default:
		return v, true
	}
}

func (t *Table) Get(k Value) (Value, bool) {
	if i, ok := k.(int64); ok && i >= 1 && i <= int64(len(t.arr)) {
		v := t.arr[i-1]
		return v, v != nil
	}
	nk, ok := normKey(k)
	if !ok {
		return nil, false
	}
	v, ok := t.hash[nk]
	return v, ok
}

func (t *Table) RawGet(k Value) Value {
	v, _ := t.Get(k)
	return v
}

func (t *Table) Set(k, v Value) {
	if i, ok := k.(int64); ok && i >= 1 {
		if i <= int64(len(t.arr)) {
			t.arr[i-1] = v
			return
		}
		if i == int64(len(t.arr))+1 && v != nil {
			t.arr = append(t.arr, v)
			for {
				nk := int64(len(t.arr)) + 1
				hv, ok := t.hash[nk]
				if !ok || hv == nil {
					break
				}
				delete(t.hash, nk)
				t.arr = append(t.arr, hv)
			}
			return
		}
	}
	nk, ok := normKey(k)
	if !ok {
		panic(&LuaError{Value: "table index is nil"})
	}
	if v == nil {
		if _, ok := t.hash[nk]; ok {
			delete(t.hash, nk)
			for i, key := range t.keys {
				if key == nk {
					t.deadKeys = append(t.deadKeys, makeDeadKey(nk, i))
					if len(t.deadKeys) > 64 {
						copy(t.deadKeys, t.deadKeys[len(t.deadKeys)-64:])
						t.deadKeys = t.deadKeys[:64]
					}
					last := len(t.keys) - 1
					copy(t.keys[i:], t.keys[i+1:])
					t.keys[last] = nil
					t.keys = t.keys[:last]
					break
				}
			}
		}
		return
	}
	if _, exists := t.hash[nk]; !exists {
		t.keys = append(t.keys, nk)
	}
	t.hash[nk] = v
}

func (t *Table) RawSet(k, v Value) { t.Set(k, v) }

func (st *State) applyWeakness(t *Table) {
	mode := ""
	if t.meta != nil {
		if m, ok := t.meta.RawGet("__mode").(string); ok {
			mode = m
		}
	}
	wk, wv := false, false
	for i := 0; i < len(mode); i++ {
		switch mode[i] {
		case 'k':
			wk = true
		case 'v':
			wv = true
		}
	}
	t.weakKeys, t.weakVals = wk, wv
	if wk || wv {
		st.registerWeakTable(t)
	}
}

func (st *State) sweepWeakTables(m *gcMarker, phase int) {
	if m == nil {
		return
	}
	kept := st.weakTables[:0]
	for _, t := range st.weakTables {
		if phase == 0 {
			if !m.seen[t] {
				t.arr = nil
				t.hash = make(map[any]Value)
				t.keys = nil
				continue
			}
			t.sweepWeakValues(m)
		} else {
			t.sweepWeakKeys(m)
		}
		kept = append(kept, t)
	}
	st.weakTables = kept
}

// sweepWeakValues removes entries whose weak values are not marked. Run before
// finalizers (Lua clears weak values before calling __gc).
func (t *Table) sweepWeakValues(m *gcMarker) {
	if !t.weakVals || m == nil {
		return
	}
	for i, v := range t.arr {
		if v != nil && collectableValue(v) && !m.seen[v] {
			t.arr[i] = nil
		}
	}
	kept := t.keys[:0]
	for _, key := range t.keys {
		v, ok := t.hash[key]
		if !ok || v == nil {
			continue
		}
		if collectableValue(v) && !m.seen[v] {
			delete(t.hash, key)
			continue
		}
		kept = append(kept, key)
	}
	for i := len(kept); i < len(t.keys); i++ {
		t.keys[i] = nil
	}
	t.keys = kept
}

// sweepWeakKeys removes entries whose weak keys are not marked. Run after
// finalizers (Lua keeps weak keys until finalization completes).
func (t *Table) sweepWeakKeys(m *gcMarker) {
	if !t.weakKeys || m == nil {
		return
	}
	kept := t.keys[:0]
	for _, key := range t.keys {
		v, ok := t.hash[key]
		if !ok || v == nil {
			continue
		}
		if collectableValue(key) && !m.seen[key] {
			delete(t.hash, key)
			continue
		}
		kept = append(kept, key)
	}
	t.keys = kept
}

// Len implements the '#' operator's border search for the common cases.
func (t *Table) Len() int64 {
	n := int64(len(t.arr))
	if n > 0 && t.arr[n-1] == nil {
		// Binary search for an index with a nil next to a non-nil.
		lo, hi := int64(0), n
		for hi-lo > 1 {
			mid := (lo + hi) / 2
			if t.arr[mid-1] == nil {
				hi = mid
			} else {
				lo = mid
			}
		}
		return lo
	}
	for {
		v, ok := t.Get(n + 1)
		if !ok || v == nil {
			return n
		}
		n++
	}
}

// Next implements the raw iteration used by next/pairs.
func (t *Table) Next(k Value) (Value, Value, bool, bool) {
	startArr := int64(0)
	hashStart := false
	if k != nil {
		if i, ok := k.(int64); ok && i >= 1 {
			if i <= int64(len(t.arr)) {
				startArr = i
			} else {
				hashStart = true
			}
		} else {
			hashStart = true
		}
	}
	if !hashStart {
		for i := startArr + 1; i <= int64(len(t.arr)); i++ {
			if t.arr[i-1] != nil {
				return i, t.arr[i-1], true, false
			}
		}
	}
	start := 0
	if hashStart && k != nil {
		nk, ok := normKey(k)
		if !ok {
			return nil, nil, false, true
		}
		found := false
		for idx, key := range t.keys {
			if key == nk {
				start = idx + 1
				found = true
				break
			}
		}
		if !found {
			idx2 := -1
			for di := len(t.deadKeys) - 1; di >= 0; di-- {
				if t.deadKeys[di].matches(k) {
					idx2 = t.deadKeys[di].idx
					break
				}
			}
			if idx2 < 0 {
				return nil, nil, false, true
			}
			start = idx2
			if start > len(t.keys) {
				start = len(t.keys)
			}
		}
	}
	for idx := start; idx < len(t.keys); idx++ {
		key := t.keys[idx]
		v, ok := t.hash[key]
		if !ok || v == nil {
			continue
		}
		return key, v, true, false
	}
	return nil, nil, false, false
}
