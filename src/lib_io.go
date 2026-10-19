package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
)

type luaFile struct {
	f     *os.File
	r     *bufio.Reader
	name  string
	std   bool
	close bool
}

func (st *State) openIO() {
	methods := NewTable()
	reg := func(t *Table, name string, fn func(*State, []Value) []Value) {
		t.RawSet(name, &GoFunction{Name: name, Fn: fn})
	}
	fileMeta := NewTable()
	fileMeta.RawSet("__index", methods)
	fileMeta.RawSet("__name", "FILE*")
	fileMeta.RawSet("__gc", &GoFunction{Name: "__gc", Fn: func(st *State, args []Value) []Value {
		if argN(args, 0) == nil {
			st.rtError("bad argument #1 to '__gc' (no value)")
		}
		return nil
	}})
	fileMeta.RawSet("__close", &GoFunction{Name: "close", Fn: func(st *State, args []Value) []Value {
		u, _ := argN(args, 0).(*Userdata)
		if lf, ok := u.Data.(*luaFile); ok && !lf.std {
			lf.f.Close()
		}
		return nil
	}})
	newFile := func(f *os.File, name string, std bool) *Userdata {
		return &Userdata{Data: &luaFile{f: f, r: bufio.NewReader(f), name: name, std: std}, Meta: fileMeta}
	}
	checkFile := func(st *State, v Value) *luaFile {
		u, ok := v.(*Userdata)
		if ok {
			if lf, ok := u.Data.(*luaFile); ok {
				return lf
			}
		}
		st.rtError("bad argument (FILE* expected)")
		return nil
	}
	readFormats := func(st *State, lf *luaFile, args []Value, start int) []Value {
		var out []Value
		for i := start; i < len(args); i++ {
			switch f := args[i].(type) {
			case string:
				switch f {
				case "l", "L":
					line, err := lf.r.ReadString('\n')
					if err != nil && line == "" {
						out = append(out, nil)
						return out
					}
					if len(line) > 0 && line[len(line)-1] == '\n' {
						line = line[:len(line)-1]
						if f == "L" {
							line += "\n"
						}
					}
					out = append(out, line)
				case "a":
					b, _ := io.ReadAll(lf.r)
					out = append(out, string(b))
				case "n":
					var n float64
					_, err := fmt.Fscanf(lf.r, "%f", &n)
					if err != nil {
						out = append(out, nil)
					} else {
						out = append(out, n)
					}
				default:
					st.rtError("bad argument to 'read' (invalid format)")
				}
			default:
				n, _ := numberToInteger(args[i])
				buf := make([]byte, n)
				k, _ := io.ReadFull(lf.r, buf)
				out = append(out, string(buf[:k]))
			}
		}
		return out
	}
	writeVals := func(st *State, w io.Writer, args []Value) []Value {
		for _, v := range args {
			s, ok := concatString(v)
			if !ok {
				st.rtError("bad argument to 'io.write' (string expected, got %s)", st.typeNameOf(v))
			}
			fmt.Fprint(w, s)
		}
		return nil
	}
	reg(methods, "write", func(st *State, args []Value) []Value {
		lf := checkFile(st, argN(args, 0))
		writeVals(st, lf.f, args[1:])
		return []Value{argN(args, 0)}
	})
	reg(methods, "read", func(st *State, args []Value) []Value {
		lf := checkFile(st, argN(args, 0))
		fmtArgs := args[1:]
		if len(fmtArgs) == 0 {
			fmtArgs = []Value{"l"}
		}
		return readFormats(st, lf, fmtArgs, 0)
	})
	reg(methods, "close", func(st *State, args []Value) []Value {
		lf := checkFile(st, argN(args, 0))
		if lf.std {
			return []Value{true}
		}
		if err := lf.f.Close(); err != nil {
			return []Value{nil, err.Error()}
		}
		return []Value{true}
	})
	reg(methods, "flush", func(st *State, args []Value) []Value {
		lf := checkFile(st, argN(args, 0))
		lf.f.Sync()
		return []Value{argN(args, 0)}
	})
	reg(methods, "seek", func(st *State, args []Value) []Value {
		lf := checkFile(st, argN(args, 0))
		whence := 0
		if s, ok := argN(args, 1).(string); ok {
			switch s {
			case "set":
				whence = 0
			case "cur":
				whence = 1
			case "end":
				whence = 2
			}
		}
		off, _ := numberToInteger(argN(args, 2))
		pos, err := lf.f.Seek(off, whence)
		if err != nil {
			return []Value{nil, err.Error()}
		}
		lf.r.Reset(lf.f)
		return []Value{pos}
	})
	reg(methods, "lines", func(st *State, args []Value) []Value {
		lf := checkFile(st, argN(args, 0))
		iter := &GoFunction{Name: "lines_iter", Fn: func(st *State, _ []Value) []Value {
			line, err := lf.r.ReadString('\n')
			if err != nil && line == "" {
				return []Value{nil}
			}
			if len(line) > 0 && line[len(line)-1] == '\n' {
				line = line[:len(line)-1]
			}
			return []Value{line}
		}}
		return []Value{iter}
	})

	stdout := newFile(os.Stdout, "stdout", true)
	stderr := newFile(os.Stderr, "stderr", true)
	stdin := newFile(os.Stdin, "stdin", true)

	iot := NewTable()
	iot.RawSet("stdout", stdout)
	iot.RawSet("stderr", stderr)
	iot.RawSet("stdin", stdin)
	reg(iot, "write", func(st *State, args []Value) []Value {
		writeVals(st, os.Stdout, args)
		return []Value{stdout}
	})
	reg(iot, "read", func(st *State, args []Value) []Value {
		if len(args) == 0 {
			args = []Value{"l"}
		}
		return readFormats(st, stdin.Data.(*luaFile), args, 0)
	})
	reg(iot, "open", func(st *State, args []Value) []Value {
		name := strArg(st, args, 0)
		mode := "r"
		if s, ok := argN(args, 1).(string); ok {
			mode = s
		}
		flag := os.O_RDONLY
		switch mode {
		case "w", "wb", "w+", "w+b":
			flag = os.O_CREATE | os.O_TRUNC | os.O_WRONLY
		case "a", "ab", "a+", "a+b":
			flag = os.O_CREATE | os.O_APPEND | os.O_WRONLY
		case "r+", "r+b", "rb+":
			flag = os.O_RDWR
		}
		f, err := os.OpenFile(name, flag, 0644)
		if err != nil {
			return []Value{nil, fmt.Sprintf("%s: %v", name, err)}
		}
		return []Value{newFile(f, name, false)}
	})
	reg(iot, "lines", func(st *State, args []Value) []Value {
		var lf *luaFile
		var fileVal Value
		if name, ok := argN(args, 0).(string); ok {
			f, err := os.Open(name)
			if err != nil {
				st.rtError("%s: %v", name, err)
			}
			fileVal = newFile(f, name, false)
			lf = fileVal.(*Userdata).Data.(*luaFile)
		} else {
			lf = stdin.Data.(*luaFile)
		}
		iter := &GoFunction{Name: "lines_iter", Fn: func(st *State, _ []Value) []Value {
			line, err := lf.r.ReadString('\n')
			if err != nil && line == "" {
				if fileVal != nil {
					lf.f.Close()
				}
				return []Value{nil}
			}
			if len(line) > 0 && line[len(line)-1] == '\n' {
				line = line[:len(line)-1]
			}
			return []Value{line}
		}}
		return []Value{iter, nil, nil, fileVal}
	})
	reg(iot, "input", func(st *State, args []Value) []Value {
		if v := argN(args, 0); v != nil {
			u, ok := v.(*Userdata)
			if !ok {
				st.rtError("bad argument #1 to 'input' (FILE* expected, got %s)", st.typeNameOf(v))
			}
			if _, ok := u.Data.(*luaFile); !ok {
				st.rtError("bad argument #1 to 'input' (FILE* expected, got %s)", st.typeNameOf(v))
			}
			return []Value{v}
		}
		return []Value{stdin}
	})
	reg(iot, "output", func(st *State, args []Value) []Value {
		return []Value{stdout}
	})
	reg(iot, "close", methods.RawGet("close").(*GoFunction).Fn)
	reg(iot, "type", func(st *State, args []Value) []Value {
		u, ok := argN(args, 0).(*Userdata)
		if !ok {
			return []Value{nil}
		}
		if _, ok := u.Data.(*luaFile); !ok {
			return []Value{nil}
		}
		return []Value{"file"}
	})
	iot.RawSet("__index", iot)
	st.globals.RawSet("io", iot)
}
