package lua

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
)

type frame struct {
	name           string
	what           string
	chunk          string
	line           int
	cl             *Closure
	extraargs      int
	lastLine       int
	forceLine      bool
	returned       bool
	env            *Env
	base           *Env
	gfn            *GoFunction
	temps          []Value
	transfer       []Value
	transferReturn bool
	transferCall   bool
	istail         bool
}

// State holds the global environment and the call stack.
type State struct {
	globals         *Table
	stringMeta      *Table
	callStack       []frame
	curChunk        string
	curLine         int
	stripInfo       bool
	currentCo       *Coroutine
	mainCo          *Coroutine
	dumps           map[uint64]dumpEntry
	dumpSeq         int
	shortPtrs       map[string]uintptr
	nextPtr         uintptr
	rngState        [4]uint64
	memKB           float64
	decComma        bool
	upvalueIDs      map[uintptr]*Userdata
	stmtIdx         int
	typeMetas       map[string]*Table
	closingCo       *Coroutine
	nonYield        int
	hook            Value
	hookMask        string
	inHook          bool
	closeDepth      int
	inMethod        int
	errFrames       []frame
	cStack          []string
	inGo            int
	origins         []bool
	gcMode          string
	gcParams        map[string]int64
	pendingName     string
	pendingWhat     string
	gcStepAcc       int64
	gcCount         float64
	gcFake          float64
	closeNesting    int
	resumeNesting   int
	curEnv          *Env
	stmtTicks       int
	lastWeakSweep   int
	gcStopped       bool
	finalizerList   []Value
	finalizerSet    map[any]bool
	collecting      bool
	lastAuto        uint64
	lastAutoStmt    int
	hookFrame       bool
	hookCount       int
	hookTick        int
	pendingTail     bool
	pendingTransfer []Value
	registry        *Table
	weakTables      []*Table

	// Embedding support (Unity / native hosts).  These fields are harmless
	// for the CLI build; the C API only exists under the openlua_capi tag.
	apiMu       sync.Mutex
	corosMu     sync.Mutex
	coros       map[*Coroutine]struct{}
	embeddedMu  sync.Mutex
	embeddedOut strings.Builder
}

var luaAllocCount uint64

func noteLuaAlloc() { atomic.AddUint64(&luaAllocCount, 1) }

func NewState() *State {
	st := &State{globals: NewTable()}
	st.mainCo = &Coroutine{impl: &coroutineImpl{status: coRunning}}
	st.shortPtrs = make(map[string]uintptr)
	st.nextPtr = 0x1000
	st.memKB = 100
	st.finalizerSet = make(map[any]bool)
	st.coros = make(map[*Coroutine]struct{})
	st.registry = NewTable()
	hookKey := NewTable()
	hkMeta := NewTable()
	hkMeta.RawSet("__mode", "k")
	hookKey.meta = hkMeta
	hookKey.weakKeys = true
	st.registerWeakTable(hookKey)
	st.registry.RawSet("_HOOKKEY", hookKey)
	return st
}

func (st *State) registerCoroutine(co *Coroutine) {
	st.corosMu.Lock()
	if st.coros == nil {
		st.coros = make(map[*Coroutine]struct{})
	}
	st.coros[co] = struct{}{}
	st.corosMu.Unlock()
}

func (st *State) unregisterCoroutine(co *Coroutine) {
	st.corosMu.Lock()
	delete(st.coros, co)
	st.corosMu.Unlock()
}

const maxTagLoop = 2000

func (st *State) position() string {
	if st.stripInfo {
		return "?:?: "
	}
	return fmt.Sprintf("%s:%d: ", chunkID(st.curChunk), st.curLine)
}

func (st *State) rtError(format string, args ...any) {
	if st.errFrames != nil {
		panic(&LuaError{Value: "error in error handling"})
	}
	msg := fmt.Sprintf(format, args...)
	panic(&LuaError{Value: st.position() + msg, Frames: append([]frame(nil), st.callStack...)})
}

func frameTraceLine(f frame, line int) string {
	name := f.name
	if f.cl != nil && (name == "" || name == "?") {
		return fmt.Sprintf("%s:%d: in function <%s:%d>", chunkID(f.chunk), line, chunkID(f.chunk), f.cl.Proto.Line)
	}
	if name == "" {
		name = "?"
	}
	if f.what == "hook" {
		return fmt.Sprintf("%s:%d: in hook '%s'", chunkID(f.chunk), line, name)
	}
	return fmt.Sprintf("%s:%d: in function '%s'", chunkID(f.chunk), line, name)
}

func (st *State) coroutineTraceback(co *Coroutine, level int, msg string) string {
	var lines []string
	if co.impl != nil && co.impl.status == coSuspended {
		lines = append(lines, "[C]: in function 'yield'")
	}
	if co.impl != nil {
		for i := len(co.impl.stack) - 1; i >= 0; i-- {
			f := co.impl.stack[i]
			lines = append(lines, frameTraceLine(f, f.line))
		}
	}
	if level > 0 {
		if level >= len(lines) {
			lines = nil
		} else {
			lines = lines[level:]
		}
	}
	if len(lines) == 0 {
		return msg
	}
	var b strings.Builder
	if msg != "" {
		b.WriteString(msg)
		b.WriteString("\n")
	}
	b.WriteString("stack traceback:")
	for _, l := range lines {
		b.WriteString("\n\t")
		b.WriteString(l)
	}
	return b.String()
}

func (st *State) tracebackFrom(level int) string {
	frames := st.callStack
	if st.errFrames != nil {
		frames = st.errFrames
	}
	var entries []string
	skip := 0
	if st.errFrames == nil && level > 1 {
		skip = level - 1
	}
	for i := len(frames) - 1; i >= skip; i-- {
		f := frames[i]
		line := f.line
		if st.errFrames == nil && level <= 1 && i == len(frames)-1 {
			line = st.curLine
		}
		entries = append(entries, frameTraceLine(f, line))
	}
	var b strings.Builder
	b.WriteString("stack traceback:")
	if st.errFrames == nil {
		if level <= 0 {
			b.WriteString("\n\t[C]: in function 'traceback'")
		}
		inCo := st.currentCo != nil && st.currentCo != st.mainCo
		if !inCo {
			for i := len(st.cStack) - 1; i >= 0; i-- {
				if st.cStack[i] == "traceback" {
					continue
				}
				fmt.Fprintf(&b, "\n\t[C]: in function '%s'", st.cStack[i])
			}
		}
	}
	if len(entries) > 21 {
		for _, e := range entries[:10] {
			b.WriteString("\n\t")
			b.WriteString(e)
		}
		fmt.Fprintf(&b, "\n\t...\t(skip %d levels)", len(entries)-21)
		for _, e := range entries[len(entries)-11:] {
			b.WriteString("\n\t")
			b.WriteString(e)
		}
	} else {
		for _, e := range entries {
			b.WriteString("\n\t")
			b.WriteString(e)
		}
	}
	return b.String()
}

func (st *State) traceback() string {
	frames := st.callStack
	if st.errFrames != nil {
		frames = st.errFrames
	}
	var b strings.Builder
	b.WriteString("stack traceback:")
	for i := len(frames) - 1; i >= 0; i-- {
		f := frames[i]
		line := f.line
		if st.errFrames == nil && i == len(frames)-1 {
			line = st.curLine
		}
		fmt.Fprintf(&b, "\n\t%s", frameTraceLine(f, line))
	}
	return b.String()
}

// ------------------------------------------------------------- value helpers

func isTableValue(v Value) bool {
	switch v.(type) {
	case *Table, *varargTableBox:
		return true
	}
	return false
}

func isFunction(v Value) bool {
	switch v.(type) {
	case *Closure, *GoFunction:
		return true
	}
	return false
}

func truthy(v Value) bool {
	if v == nil {
		return false
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return true
}

func (st *State) metaOf(v Value) *Table {
	switch x := v.(type) {
	case *Table:
		return x.meta
	case *Userdata:
		return x.Meta
	case string:
		return st.stringMeta
	}
	if st.typeMetas != nil {
		return st.typeMetas[typeName(v)]
	}
	return nil
}

func (st *State) getMetafield(v Value, name string) Value {
	mt := st.metaOf(v)
	if mt == nil {
		return nil
	}
	return mt.RawGet(name)
}

// ---------------------------------------------------------------- call logic

const maxCCMT = 15

func (st *State) callMM(mm string, fn Value, args []Value) []Value {
	st.pendingName = strings.TrimPrefix(mm, "__")
	st.pendingWhat = "metamethod"
	return st.call(fn, args)
}

func (st *State) call(fn Value, args []Value) []Value {
	for loop := 0; loop <= maxCCMT; loop++ {
		switch f := fn.(type) {
		case *Closure:
			return st.callClosure(f, args)
		case *GoFunction:
			if f.Fn == nil {
				return nil
			}
			transfer := st.pendingTransfer
			st.pendingTransfer = nil
			st.callStack = append(st.callStack, frame{name: f.Name, chunk: "=[C]", gfn: f, transfer: transfer})
			st.fireHook("call")
			st.callStack = st.callStack[:len(st.callStack)-1]
			st.cStack = append(st.cStack, f.Name)
			st.origins = append(st.origins, st.inGo == 0)
			st.inGo++
			res := func() (out []Value) {
				defer func() {
					st.inGo--
					st.origins = st.origins[:len(st.origins)-1]
					st.cStack = st.cStack[:len(st.cStack)-1]
				}()
				return f.Fn(st, args)
			}()
			st.pendingName, st.pendingWhat = "", ""
			st.callStack = append(st.callStack, frame{name: f.Name, chunk: "=[C]", gfn: f, transfer: res, transferReturn: true})
			st.fireHook("return")
			st.callStack = st.callStack[:len(st.callStack)-1]
			return res
		}
		if loop == maxCCMT {
			st.rtError("'__call' chain too long")
		}
		h := st.getMetafield(fn, "__call")
		if h == nil {
			st.rtError("attempt to call a %s value", typeName(fn))
		}
		args = append([]Value{fn}, args...)
		fn = h
		st.pendingName, st.pendingWhat = "call", "metamethod"
	}
	st.rtError("'__call' chain too long")
	return nil
}

const maxCallDepth = 1000

func (st *State) newClosure(p *FuncProto, env *Env) *Closure {
	cl := &Closure{Proto: p, Env: env, UpNames: p.UpvalNames, Name: p.Name}
	for _, n := range p.UpvalNames {
		if c, ok := env.lookup(n); ok {
			cl.Upvals = append(cl.Upvals, c)
		} else {
			cell := new(Value)
			cl.Upvals = append(cl.Upvals, cell)
		}
	}
	return cl
}

func (st *State) currentHook() (Value, string) {
	if st.currentCo != nil && st.currentCo.impl != nil {
		return st.currentCo.impl.hook, st.currentCo.impl.hookMask
	}
	if st.currentCo == nil {
		return st.hook, st.hookMask
	}
	return nil, ""
}

func (st *State) tickHook() {
	if st.inHook || st.hookCount <= 0 || st.hook == nil {
		return
	}
	st.hookTick++
	if st.hookTick < st.hookCount {
		return
	}
	st.hookTick = 0
	st.inHook = true
	defer func() { st.inHook = false }()
	st.hookFrame = true
	st.call(st.hook, []Value{"count"})
}

func (st *State) fireLineEvent(line int, force bool) {
	if len(st.callStack) == 0 {
		return
	}
	fr := &st.callStack[len(st.callStack)-1]
	if fr.forceLine {
		fr.forceLine = false
		force = true
	}
	if !force && fr.lastLine == line {
		return
	}
	fr.lastLine = line
	hook, mask := st.currentHook()
	if hook == nil || st.inHook || !strings.Contains(mask, "l") {
		return
	}
	st.inHook = true
	defer func() { st.inHook = false }()
	st.hookFrame = true
	var larg Value = int64(line)
	if st.stripInfo {
		larg = nil
	}
	st.call(hook, []Value{"line", larg})
}

func (st *State) fireHook(event string) {
	hook, mask := st.currentHook()
	if hook == nil || st.inHook {
		return
	}
	switch event {
	case "call", "tail call":
		if !strings.Contains(mask, "c") {
			return
		}
	case "return":
		if !strings.Contains(mask, "r") {
			return
		}
	case "line":
		if !strings.Contains(mask, "l") {
			return
		}
	}
	st.inHook = true
	defer func() { st.inHook = false }()
	st.hookFrame = true
	args := []Value{event}
	st.call(hook, args)
}

func (st *State) callClosure(cl *Closure, args []Value) (results []Value) {
	savedChunk, savedLine := st.curChunk, st.curLine
	savedStrip := st.stripInfo
	defer func() {
		st.curChunk, st.curLine = savedChunk, savedLine
		st.stripInfo = savedStrip
	}()
	for {
		if len(st.callStack) >= maxCallDepth {
			st.rtError("C stack overflow")
		}
		st.curChunk = cl.Proto.Chunk
		st.stripInfo = cl.Proto.Strip
		res, tail := st.runFrame(cl, args, savedLine)
		if tail == nil {
			return res
		}
		if next, ok := tail.fn.(*Closure); ok {
			cl = next
			args = tail.args
			st.pendingTransfer = tail.args
			st.pendingTail = true
			continue
		}
		st.pendingTransfer = tail.args
		return st.call(tail.fn, tail.args)
	}
}

func (st *State) runFrame(cl *Closure, args []Value, line int) (results []Value, tail *ctrlTail) {
	extra := len(args) - len(cl.Proto.Params)
	if extra < 0 {
		extra = 0
	}
	transfer := st.pendingTransfer
	st.pendingTransfer = nil
	istail := st.pendingTail
	st.pendingTail = false
	if len(transfer) > len(cl.Proto.Params) {
		transfer = transfer[:len(cl.Proto.Params)]
	}
	name := st.pendingName
	what := st.pendingWhat
	st.pendingName, st.pendingWhat = "", ""
	if st.hookFrame {
		st.hookFrame = false
		what = "hook"
	}
	if name == "" {
		name = closureName(cl)
	}
	st.callStack = append(st.callStack, frame{name: name, what: what, chunk: cl.Proto.Chunk, line: line, cl: cl, extraargs: extra, env: cl.Env, transfer: transfer, transferCall: true, istail: istail})
	defer func() {
		st.callStack = st.callStack[:len(st.callStack)-1]
	}()
	callEvent := "call"
	if istail {
		callEvent = "tail call"
	}
	st.fireHook(callEvent)
	savedGo := st.inGo
	st.inGo = 0
	defer func() { st.inGo = savedGo }()
	res, tail := st.runClosureBody(cl, args)
	if tail != nil {
		return res, tail
	}
	lastIsReturn := false
	if b := cl.Proto.Body; b != nil && len(b.Stmts) > 0 {
		if _, ok := b.Stmts[len(b.Stmts)-1].(*ReturnStmt); ok {
			lastIsReturn = true
		}
	}
	explicitRet := false
	if n := len(st.callStack); n > 0 {
		explicitRet = st.callStack[n-1].returned
	}
	if cl.Proto.LastLine > 0 && !lastIsReturn && !explicitRet {
		st.fireLineEvent(cl.Proto.LastLine, false)
	}
	fr := &st.callStack[len(st.callStack)-1]
	if st.closeDepth > 0 {
		fr.name = "close"
	}
	fr.transfer = res
	fr.transferReturn = true
	fr.istail = false
	st.fireHook("return")
	return res, nil
}

func (st *State) runClosureBody(cl *Closure, args []Value) (results []Value, tail *ctrlTail) {
	p := cl.Proto
	env := cl.Env
	for i, name := range cl.UpNames {
		if i < len(cl.Upvals) {
			env = env.bindCell(name, cl.Upvals[i])
		}
	}
	if n := len(st.callStack); n > 0 {
		st.callStack[n-1].base = env
	}
	n := len(p.Params)
	for i, name := range p.Params {
		var v Value
		if i < len(args) {
			v = args[i]
		}
		env = env.bind(name, v)
	}
	if p.IsVararg {
		var rest []Value
		if len(args) > n {
			rest = args[n:]
		}
		if p.VarargName != "" {
			box := &varargTableBox{args: rest}
			env = env.bind(p.VarargName, box)
			env = env.bind(hiddenVararg, box)
		} else {
			env = env.bind(hiddenVararg, &varargBox{vals: rest})
		}
	}
	if n := len(st.callStack); n > 0 {
		st.callStack[n-1].transferCall = false
	}
	defer func() {
		if r := recover(); r != nil {
			switch x := r.(type) {
			case *ctrlReturn:
				results = x.vals
			case *ctrlTail:
				tail = x
			default:
				panic(r)
			}
		}
	}()
	st.execBlock(env, p.Body)
	return nil, nil
}

const hiddenVararg = "\x00va"

type varargBox struct{ vals []Value }

type varargTableBox struct {
	args []Value
	tbl  *Table
}

func (b *varargTableBox) materialize() *Table {
	if b.tbl == nil {
		b.tbl = varargTable(b.args)
	}
	return b.tbl
}

func (b *varargTableBox) get(key Value) Value {
	if b.tbl != nil {
		return b.tbl.RawGet(key)
	}
	if k, ok := key.(int64); ok && k >= 1 && k <= int64(len(b.args)) {
		return b.args[k-1]
	}
	if s, ok := key.(string); ok && s == "n" {
		return int64(len(b.args))
	}
	return nil
}

func varargTable(vals []Value) *Table {
	t := NewTable()
	for i, v := range vals {
		t.Set(int64(i+1), v)
	}
	t.Set("n", int64(len(vals)))
	return t
}

func (st *State) callMeta(v Value, name string, args []Value) []Value {
	h := st.getMetafield(v, name)
	if h == nil {
		st.rtError("attempt to call a %s value", typeName(v))
	}
	return st.call(h, args)
}

// Environment table (_ENV) access.

func (st *State) envTable(env *Env) *Table {
	cell, ok := env.lookup("_ENV")
	if !ok {
		st.rtError("_ENV is not defined")
	}
	if box, ok := (*cell).(*varargTableBox); ok {
		return box.materialize()
	}
	t, ok := (*cell).(*Table)
	if !ok {
		st.rtError("attempt to index a %s value (upvalue '_ENV')", typeName(*cell))
	}
	return t
}

func (st *State) globalGet(env *Env, name string) Value {
	return st.index(st.envTable(env), name)
}

func (st *State) globalSet(env *Env, name string, v Value) {
	st.setIndex(st.envTable(env), name, v)
}

type dumpEntry struct {
	proto *FuncProto
	strip bool
}

func (st *State) markFinalizable(v Value) {
	if v == nil {
		return
	}
	if st.finalizerSet == nil {
		st.finalizerSet = make(map[any]bool)
	}
	if st.finalizerSet[v] {
		return
	}
	st.finalizerSet[v] = true
	st.finalizerList = append(st.finalizerList, v)
}

func (st *State) collectNow() {
	if st.collecting {
		return
	}
	st.collecting = true
	defer func() { st.collecting = false }()
	m := st.markRoots()
	st.sweepWeakTables(m, 0)
	if len(st.finalizerList) > 0 {
		remaining := st.finalizerList[:0]
		for _, obj := range st.finalizerList {
			if m.seen[obj] {
				remaining = append(remaining, obj)
				continue
			}
			delete(st.finalizerSet, obj)
			h := st.getMetafield(obj, "__gc")
			if h == nil {
				continue
			}
			func() {
				defer func() { _ = recover() }()
				st.pendingName, st.pendingWhat = "__gc", "metamethod"
				st.call(h, []Value{obj})
			}()
		}
		st.finalizerList = remaining
	}
	st.sweepWeakTables(m, 1)
	st.lastAuto = atomic.LoadUint64(&luaAllocCount)
	st.lastAutoStmt = st.stmtTicks
	runtime.GC()
}

func (st *State) pollFinalizers() {
	if st.collecting || st.gcStopped {
		return
	}
	if len(st.finalizerList) == 0 && len(st.weakTables) == 0 {
		return
	}
	ad := atomic.LoadUint64(&luaAllocCount) - st.lastAuto
	sd := st.stmtTicks - st.lastAutoStmt
	if ad < 128 && sd < 1000 {
		return
	}
	st.collectNow()
}

func (st *State) runPendingFinalizers() {
	if len(st.finalizerList) == 0 && len(st.weakTables) == 0 {
		runtime.GC()
		return
	}
	st.collectNow()
}
