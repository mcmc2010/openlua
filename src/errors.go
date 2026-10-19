package main

import (
	"fmt"
	"strings"
)

// Value is a Lua value.  Concrete dynamic types are:
//
//	nil      -> nil
//	boolean  -> bool
//	integer  -> int64
//	float    -> float64
//	string   -> string
//	table    -> *Table
//	function -> *Closure or *GoFunction
//	userdata -> *Userdata
//	thread   -> *Coroutine
type Value = any

// LuaError is carried by panic for both syntax and runtime errors.  Value is
// the Lua error object (usually a string with a position prefix).
type LuaError struct {
	Value     Value
	Traceback string
	Frames    []frame
}

func (e *LuaError) Error() string {
	if s, ok := e.Value.(string); ok {
		return s
	}
	return fmt.Sprintf("(error object is a %s value)", typeName(e.Value))
}

// SyntaxError builds a compile-time error with the usual "chunk:line: msg"
// prefix used by luaG_addinfo.
func SyntaxError(chunk string, line int, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	panic(&LuaError{Value: fmt.Sprintf("%s:%d: %s", chunkID(chunk), line, msg)})
}

// chunkID formats a chunk name the way luaO_chunkid does for short names.
func chunkID(name string) string {
	if name == "" {
		return "[string \"\"]"
	}
	const idsize = 59
	if name[0] == '=' {
		s := name[1:]
		if len(s) > idsize {
			s = s[:idsize]
		}
		return s
	}
	if name[0] == '@' {
		s := name[1:]
		if len(s) > idsize {
			s = "..." + s[len(s)-(idsize-3):]
		}
		return s
	}
	// string chunk: [string "..."]
	s := name
	trunc := false
	if i := strings.IndexAny(s, "\n\r"); i >= 0 {
		s = s[:i]
		trunc = true
	}
	if len(s) > 45 {
		s = s[:42]
		trunc = true
	}
	if trunc {
		if s == "" {
			s = "..."
		} else {
			s += "..."
		}
	}
	return "[string \"" + s + "\"]"
}
