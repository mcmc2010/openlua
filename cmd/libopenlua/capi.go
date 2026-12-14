//go:build cgo && openlua_capi

package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"fmt"
	"math"
	"runtime/cgo"
	"sync"
	"unsafe"

	"openlua/lua"
)

// This file is the embeddable native library for Unity/mobile.  It imports
// only the core package: io/os extensions are not linked unless the host
// imports them explicitly.
//
//   go build -tags openlua_capi -buildmode=c-shared -o libopenlua.so ./cmd/libopenlua

func main() {}

type stateBox struct {
	st *lua.State
	mu sync.Mutex
}

//export OpenLua_NewState
func OpenLua_NewState() C.uintptr_t {
	st := lua.NewState()
	st.OpenLibs()
	st.EnableEmbeddedMode()
	return C.uintptr_t(cgo.NewHandle(&stateBox{st: st}))
}

//export OpenLua_CloseState
func OpenLua_CloseState(h C.uintptr_t) {
	box, ok := stateFromHandle(h)
	if !ok {
		return
	}
	box.mu.Lock()
	box.st.CloseCoroutines()
	box.mu.Unlock()
	func() {
		defer func() { _ = recover() }()
		cgo.Handle(h).Delete()
	}()
}

//export OpenLua_DoString
func OpenLua_DoString(h C.uintptr_t, code *C.char, name *C.char) *C.char {
	box, ok := stateFromHandle(h)
	if !ok {
		return C.CString("invalid Lua state handle")
	}
	box.mu.Lock()
	defer box.mu.Unlock()
	chunk := cString(name)
	if chunk == "" {
		chunk = "=unity"
	}
	if errMsg := runString(box.st, chunk, cString(code)); errMsg != "" {
		return C.CString(errMsg)
	}
	return nil
}

//export OpenLua_GetOutput
func OpenLua_GetOutput(h C.uintptr_t) *C.char {
	box, ok := stateFromHandle(h)
	if !ok {
		return nil
	}
	box.mu.Lock()
	defer box.mu.Unlock()
	out := box.st.TakeOutput()
	if out == "" {
		return nil
	}
	return C.CString(out)
}

//export OpenLua_Free
func OpenLua_Free(p *C.char) {
	C.free(unsafe.Pointer(p))
}

//export OpenLua_SetGlobalString
func OpenLua_SetGlobalString(h C.uintptr_t, name *C.char, value *C.char) C.int {
	box, ok := stateFromHandle(h)
	if !ok {
		return 0
	}
	box.mu.Lock()
	defer box.mu.Unlock()
	box.st.Globals().RawSet(cString(name), cString(value))
	return 1
}

//export OpenLua_GetGlobalString
func OpenLua_GetGlobalString(h C.uintptr_t, name *C.char) *C.char {
	box, ok := stateFromHandle(h)
	if !ok {
		return nil
	}
	box.mu.Lock()
	defer box.mu.Unlock()
	switch v := box.st.Globals().RawGet(cString(name)).(type) {
	case string:
		return C.CString(v)
	case int64, float64:
		return C.CString(lua.NumberToString(v))
	}
	return nil
}

//export OpenLua_SetGlobalNumber
func OpenLua_SetGlobalNumber(h C.uintptr_t, name *C.char, value C.double) C.int {
	box, ok := stateFromHandle(h)
	if !ok {
		return 0
	}
	box.mu.Lock()
	defer box.mu.Unlock()
	box.st.Globals().RawSet(cString(name), float64(value))
	return 1
}

//export OpenLua_GetGlobalNumber
func OpenLua_GetGlobalNumber(h C.uintptr_t, name *C.char) C.double {
	box, ok := stateFromHandle(h)
	if !ok {
		return C.double(math.NaN())
	}
	box.mu.Lock()
	defer box.mu.Unlock()
	if f, ok := lua.NumberToFloat(box.st.Globals().RawGet(cString(name))); ok {
		return C.double(f)
	}
	return C.double(math.NaN())
}

//export OpenLua_SetGlobalBool
func OpenLua_SetGlobalBool(h C.uintptr_t, name *C.char, value C.int) C.int {
	box, ok := stateFromHandle(h)
	if !ok {
		return 0
	}
	box.mu.Lock()
	defer box.mu.Unlock()
	box.st.Globals().RawSet(cString(name), value != 0)
	return 1
}

//export OpenLua_GetGlobalBool
func OpenLua_GetGlobalBool(h C.uintptr_t, name *C.char) C.int {
	box, ok := stateFromHandle(h)
	if !ok {
		return -1
	}
	box.mu.Lock()
	defer box.mu.Unlock()
	if b, ok := box.st.Globals().RawGet(cString(name)).(bool); ok {
		if b {
			return 1
		}
		return 0
	}
	return -1
}

func stateFromHandle(h C.uintptr_t) (box *stateBox, ok bool) {
	if h == 0 {
		return nil, false
	}
	defer func() {
		if recover() != nil {
			box, ok = nil, false
		}
	}()
	v := cgo.Handle(h).Value()
	box, ok = v.(*stateBox)
	return box, ok
}

func cString(p *C.char) string {
	if p == nil {
		return ""
	}
	return C.GoString(p)
}

func runString(st *lua.State, name, src string) (errMsg string) {
	defer func() {
		if r := recover(); r != nil {
			errMsg = fmt.Sprint(r)
		}
	}()
	if err := st.DoString(name, []byte(src)); err != nil {
		return err.Error()
	}
	return ""
}
