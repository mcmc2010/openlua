package luaio

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"openlua/lua"
)

type luaFile struct {
	f      *os.File
	r      *bufio.Reader
	name   string
	std    bool
	closed bool
	cmd    lua.ProcessHandle
	popen  bool
}

// readLuaNumber ports read_number from liolib.c: it consumes the longest
// numeral prefix, unreads the lookahead character, and converts the buffer
// with the normal Lua number parser.  Invalid prefixes are consumed, as in C.
func readLuaNumber(lf *luaFile, decComma bool) (lua.Value, bool, error) {
	const maxLen = 200
	var buf []byte
	var readErr error
	overflow := false
	c := -1
	read := func() {
		b, err := lf.r.ReadByte()
		if err != nil {
			c = -1
			if err != io.EOF {
				readErr = err
			}
			return
		}
		c = int(b)
	}
	add := func() bool {
		if len(buf) >= maxLen {
			overflow = true
			return false
		}
		buf = append(buf, byte(c))
		read()
		return true
	}
	test := func(set string) bool {
		if c < 0 || strings.IndexByte(set, byte(c)) < 0 {
			return false
		}
		return add()
	}
	readDigits := func(hex bool) int {
		count := 0
		for c >= 0 {
			b := byte(c)
			if hex {
				if !isHexDigit(b) {
					break
				}
			} else if !isDigit(b) {
				break
			}
			if !add() {
				break
			}
			count++
		}
		return count
	}
	read()
	for c >= 0 && isSpaceByte(byte(c)) {
		read()
	}
	count := 0
	hex := false
	test("-+")
	if test("00") {
		if test("xX") {
			hex = true
		} else {
			count = 1
		}
	}
	count += readDigits(hex)
	point := "."
	if decComma {
		point = ",."
	}
	if test(point) {
		count += readDigits(hex)
	}
	if count > 0 {
		if hex {
			if test("pP") {
				test("-+")
				readDigits(false)
			}
		} else if test("eE") {
			test("-+")
			readDigits(false)
		}
	}
	if c >= 0 {
		_ = lf.r.UnreadByte()
	}
	if readErr != nil {
		return nil, false, readErr
	}
	if overflow {
		return nil, false, nil
	}
	s := string(buf)
	if decComma {
		s = strings.ReplaceAll(s, ",", ".")
	}
	v, ok := lua.ParseNumber(s)
	return v, ok, nil
}

// readFormats implements g_read from liolib.c.  argBase is the Lua argument
// number of formats[0], used only for error messages.
func readFormats(st *lua.State, lf *luaFile, formats []lua.Value, argBase int, fname string) []lua.Value {
	if len(formats) == 0 {
		formats = []lua.Value{"l"}
	}
	var out []lua.Value
	var readErr error
	success := true
	for i := 0; i < len(formats) && success; i++ {
		argn := argBase + i
		switch f := formats[i].(type) {
		case string:
			s := f
			if strings.HasPrefix(s, "*") {
				s = s[1:]
			}
			switch s {
			case "n":
				v, ok, err := readLuaNumber(lf, st.DecimalComma())
				if err != nil {
					readErr = err
					break
				}
				if ok {
					out = append(out, v)
				} else {
					success = false
				}
			case "l", "L":
				line, err := lf.r.ReadString('\n')
				if err != nil && err != io.EOF {
					readErr = err
					break
				}
				if err != nil && line == "" {
					success = false
					break
				}
				if strings.HasSuffix(line, "\n") {
					line = line[:len(line)-1]
					if s == "L" {
						line += "\n"
					}
				}
				out = append(out, line)
			case "a":
				b, err := io.ReadAll(lf.r)
				if err != nil {
					readErr = err
					break
				}
				out = append(out, string(b))
			default:
				st.RaiseError("bad argument #%d to '%s' (invalid format)", argn, fname)
			}
		default:
			n, ok := lua.NumberToInteger(formats[i])
			if !ok {
				st.RaiseError("bad argument #%d to '%s' (number expected, got %s)", argn, fname, st.TypeNameOf(formats[i]))
			}
			if n == 0 {
				if _, err := lf.r.Peek(1); err != nil {
					if err == io.EOF {
						success = false
					} else {
						readErr = err
					}
				} else {
					out = append(out, "")
				}
			} else if n < 0 {
				st.RaiseError("bad argument #%d to '%s' (invalid format)", argn, fname)
			} else {
				buf := make([]byte, n)
				k, err := io.ReadFull(lf.r, buf)
				if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
					readErr = err
					break
				}
				if k == 0 {
					success = false
				} else {
					out = append(out, string(buf[:k]))
				}
			}
		}
	}
	if readErr != nil {
		return lua.FileErrorResult(readErr)
	}
	if !success {
		out = append(out, nil)
	}
	return out
}

func closeLuaFile(st *lua.State, lf *luaFile, explicit bool) []lua.Value {
	if lf.closed {
		if explicit {
			st.RaiseError("attempt to use a closed file")
		}
		return nil
	}
	lf.closed = true
	if lf.std {
		return []lua.Value{true}
	}
	closeErr := lf.f.Close()
	if lf.cmd != nil {
		return lua.ProcessResult(lf.cmd.Wait())
	}
	if closeErr != nil {
		return lua.FileErrorResult(closeErr)
	}
	return []lua.Value{true}
}

func init() { lua.RegisterLib(Open) }

func Open(st *lua.State) {
	methods := lua.NewTable()
	reg := func(t *lua.Table, name string, fn func(*lua.State, []lua.Value) []lua.Value) {
		t.RawSet(name, &lua.GoFunction{Name: name, Fn: fn})
	}
	fileMeta := lua.NewTable()
	fileMeta.RawSet("__index", methods)
	fileMeta.RawSet("__name", "FILE*")
	closeMeta := func(name string) *lua.GoFunction {
		return &lua.GoFunction{Name: name, Fn: func(st *lua.State, args []lua.Value) []lua.Value {
			if len(args) < 1 {
				st.RaiseError("bad argument #1 to '%s' (FILE* expected, got no value)", name)
			}
			u, ok := args[0].(*lua.Userdata)
			if ok {
				if lf, ok := u.Data.(*luaFile); ok {
					closeLuaFile(st, lf, false)
					return nil
				}
			}
			st.RaiseError("bad argument #1 to '%s' (FILE* expected, got %s)", name, st.TypeNameOf(args[0]))
			return nil
		}}
	}
	fileMeta.RawSet("__gc", closeMeta("__gc"))
	fileMeta.RawSet("__close", closeMeta("__close"))
	newFile := func(f *os.File, name string, std bool) *lua.Userdata {
		return &lua.Userdata{Data: &luaFile{f: f, r: bufio.NewReader(f), name: name, std: std}, Meta: fileMeta}
	}
	checkFile := func(st *lua.State, v lua.Value) *luaFile {
		u, ok := v.(*lua.Userdata)
		if ok {
			if lf, ok := u.Data.(*luaFile); ok {
				return lf
			}
		}
		st.RaiseError("bad argument (FILE* expected)")
		return nil
	}
	checkOpenFile := func(st *lua.State, v lua.Value) *luaFile {
		lf := checkFile(st, v)
		if lf.closed {
			st.RaiseError("attempt to use a closed file")
		}
		return lf
	}
	writeVals := func(st *lua.State, w io.Writer, args []lua.Value) []lua.Value {
		for _, v := range args {
			s, ok := lua.ConcatString(v)
			if !ok {
				st.RaiseError("bad argument to 'io.write' (string expected, got %s)", st.TypeNameOf(v))
			}
			fmt.Fprint(w, s)
		}
		return nil
	}
	openFlags := func(mode string) (int, bool) {
		if mode == "" {
			return 0, false
		}
		plus := false
		for i := 1; i < len(mode); i++ {
			switch mode[i] {
			case '+':
				if plus {
					return 0, false
				}
				plus = true
			case 'b':
				// accepted for C compatibility
			default:
				return 0, false
			}
		}
		switch mode[0] {
		case 'r':
			if plus {
				return os.O_RDWR, true
			}
			return os.O_RDONLY, true
		case 'w':
			if plus {
				return os.O_CREATE | os.O_TRUNC | os.O_RDWR, true
			}
			return os.O_CREATE | os.O_TRUNC | os.O_WRONLY, true
		case 'a':
			if plus {
				return os.O_CREATE | os.O_APPEND | os.O_RDWR, true
			}
			return os.O_CREATE | os.O_APPEND | os.O_WRONLY, true
		}
		return 0, false
	}

	reg(methods, "write", func(st *lua.State, args []lua.Value) []lua.Value {
		lf := checkOpenFile(st, lua.Arg(args, 0))
		writeVals(st, lf.f, args[1:])
		return []lua.Value{lua.Arg(args, 0)}
	})
	reg(methods, "read", func(st *lua.State, args []lua.Value) []lua.Value {
		lf := checkOpenFile(st, lua.Arg(args, 0))
		return readFormats(st, lf, args[1:], 2, "read")
	})
	reg(methods, "close", func(st *lua.State, args []lua.Value) []lua.Value {
		return closeLuaFile(st, checkFile(st, lua.Arg(args, 0)), true)
	})
	reg(methods, "flush", func(st *lua.State, args []lua.Value) []lua.Value {
		lf := checkOpenFile(st, lua.Arg(args, 0))
		if !lf.std && !lf.popen {
			if err := lf.f.Sync(); err != nil {
				return lua.FileErrorResult(err)
			}
		}
		return []lua.Value{lua.Arg(args, 0)}
	})
	reg(methods, "seek", func(st *lua.State, args []lua.Value) []lua.Value {
		lf := checkOpenFile(st, lua.Arg(args, 0))
		whence := 1 // "cur" is the default in liolib.c
		if v := lua.Arg(args, 1); v != nil {
			s, ok := v.(string)
			if !ok {
				st.RaiseError("bad argument #2 to 'seek' (string expected, got %s)", st.TypeNameOf(v))
			}
			switch s {
			case "set":
				whence = 0
			case "cur":
				whence = 1
			case "end":
				whence = 2
			default:
				st.RaiseError("bad argument #2 to 'seek' (invalid option '%s')", s)
			}
		}
		off := int64(0)
		if v := lua.Arg(args, 2); v != nil {
			n, ok := lua.NumberToInteger(v)
			if !ok {
				st.RaiseError("bad argument #3 to 'seek' (number has no integer representation)")
			}
			off = n
		}
		pos, err := lf.f.Seek(off, whence)
		if err != nil {
			return lua.FileErrorResult(err)
		}
		lf.r.Reset(lf.f)
		return []lua.Value{pos}
	})
	reg(methods, "setvbuf", func(st *lua.State, args []lua.Value) []lua.Value {
		checkOpenFile(st, lua.Arg(args, 0))
		if v := lua.Arg(args, 1); v != nil {
			s, ok := v.(string)
			if !ok || (s != "no" && s != "full" && s != "line") {
				st.RaiseError("bad argument #2 to 'setvbuf' (invalid option '%s')", s)
			}
		}
		return []lua.Value{true}
	})
	reg(methods, "lines", func(st *lua.State, args []lua.Value) []lua.Value {
		lf := checkOpenFile(st, lua.Arg(args, 0))
		formats := args[1:]
		iter := &lua.GoFunction{Name: "lines_iter", Fn: func(st *lua.State, _ []lua.Value) []lua.Value {
			vals := readFormats(st, lf, formats, 2, "lines")
			if len(vals) == 0 || vals[0] == nil {
				if len(vals) > 1 {
					if msg, ok := vals[1].(string); ok {
						st.RaiseError("%s", msg)
					}
				}
				return nil
			}
			return vals
		}}
		return []lua.Value{iter}
	})

	stdout := newFile(os.Stdout, "stdout", true)
	stderr := newFile(os.Stderr, "stderr", true)
	stdin := newFile(os.Stdin, "stdin", true)
	defaultInput := stdin
	defaultOutput := stdout

	iot := lua.NewTable()
	iot.RawSet("stdout", stdout)
	iot.RawSet("stderr", stderr)
	iot.RawSet("stdin", stdin)
	reg(iot, "write", func(st *lua.State, args []lua.Value) []lua.Value {
		lf := checkOpenFile(st, defaultOutput)
		writeVals(st, lf.f, args)
		return []lua.Value{defaultOutput}
	})
	reg(iot, "read", func(st *lua.State, args []lua.Value) []lua.Value {
		lf := checkOpenFile(st, defaultInput)
		return readFormats(st, lf, args, 1, "io.read")
	})
	reg(iot, "flush", func(st *lua.State, args []lua.Value) []lua.Value {
		lf := checkOpenFile(st, defaultOutput)
		if !lf.std && !lf.popen {
			if err := lf.f.Sync(); err != nil {
				return lua.FileErrorResult(err)
			}
		}
		return []lua.Value{defaultOutput}
	})
	reg(iot, "open", func(st *lua.State, args []lua.Value) []lua.Value {
		name := lua.StringArg(st, args, 0)
		mode := "r"
		if v := lua.Arg(args, 1); v != nil {
			s, ok := v.(string)
			if !ok {
				st.RaiseError("bad argument #2 to 'io.open' (string expected, got %s)", st.TypeNameOf(v))
			}
			mode = s
		}
		flag, ok := openFlags(mode)
		if !ok {
			st.RaiseError("bad argument #2 to 'io.open' (invalid mode)")
		}
		f, err := os.OpenFile(name, flag, 0644)
		if err != nil {
			return []lua.Value{nil, fmt.Sprintf("%s: %s", name, lua.FileErrorMessage(err)), lua.FileErrno(err)}
		}
		return []lua.Value{newFile(f, name, false)}
	})
	reg(iot, "popen", func(st *lua.State, args []lua.Value) []lua.Value {
		command := lua.StringArg(st, args, 0)
		mode := "r"
		if v := lua.Arg(args, 1); v != nil {
			s, ok := v.(string)
			if !ok {
				st.RaiseError("bad argument #2 to 'io.popen' (string expected, got %s)", st.TypeNameOf(v))
			}
			mode = s
		}
		readMode := false
		switch mode {
		case "r", "rb":
			readMode = true
		case "w", "wb":
			readMode = false
		default:
			st.RaiseError("bad argument #2 to 'io.popen' (invalid mode)")
		}
		f, cmd, err := startPopen(command, readMode)
		if err != nil {
			return lua.FileErrorResult(err)
		}
		u := newFile(f, command, false)
		lf := u.Data.(*luaFile)
		lf.cmd = cmd
		lf.popen = true
		return []lua.Value{u}
	})
	reg(iot, "tmpfile", func(st *lua.State, args []lua.Value) []lua.Value {
		f, err := os.CreateTemp("", "lua_*")
		if err != nil {
			return lua.FileErrorResult(err)
		}
		name := f.Name()
		_ = os.Remove(name)
		return []lua.Value{newFile(f, name, false)}
	})
	reg(iot, "lines", func(st *lua.State, args []lua.Value) []lua.Value {
		var lf *luaFile
		var fileVal lua.Value
		argBase := 2
		if v := lua.Arg(args, 0); v != nil {
			name, ok := v.(string)
			if !ok {
				st.RaiseError("bad argument #1 to 'io.lines' (string expected, got %s)", st.TypeNameOf(v))
			}
			f, err := os.Open(name)
			if err != nil {
				st.RaiseError("cannot open file '%s' (%s)", name, lua.FileErrorMessage(err))
			}
			fileVal = newFile(f, name, false)
			lf = fileVal.(*lua.Userdata).Data.(*luaFile)
		} else {
			lf = checkOpenFile(st, defaultInput)
		}
		formats := args[1:]
		if len(args) == 0 {
			formats = nil
		}
		iter := &lua.GoFunction{Name: "lines_iter", Fn: func(st *lua.State, _ []lua.Value) []lua.Value {
			vals := readFormats(st, lf, formats, argBase, "io.lines")
			if len(vals) == 0 || vals[0] == nil {
				if fileVal != nil {
					closeLuaFile(st, lf, false)
				}
				if len(vals) > 1 {
					if msg, ok := vals[1].(string); ok {
						st.RaiseError("%s", msg)
					}
				}
				return nil
			}
			return vals
		}}
		if fileVal != nil {
			return []lua.Value{iter, nil, nil, fileVal}
		}
		return []lua.Value{iter}
	})
	reg(iot, "input", func(st *lua.State, args []lua.Value) []lua.Value {
		v := lua.Arg(args, 0)
		if v == nil {
			return []lua.Value{defaultInput}
		}
		if u, ok := v.(*lua.Userdata); ok {
			lf, ok := u.Data.(*luaFile)
			if !ok {
				st.RaiseError("bad argument #1 to 'io.input' (FILE* expected, got %s)", st.TypeNameOf(v))
			}
			if lf.closed {
				st.RaiseError("attempt to use a closed file")
			}
			defaultInput = u
			return []lua.Value{u}
		}
		name, ok := v.(string)
		if !ok {
			switch v.(type) {
			case int64, float64:
				name = lua.NumberToString(v)
			default:
				st.RaiseError("bad argument #1 to 'io.input' (FILE* expected, got %s)", st.TypeNameOf(v))
			}
		}
		f, err := os.Open(name)
		if err != nil {
			st.RaiseError("cannot open file '%s' (%s)", name, lua.FileErrorMessage(err))
		}
		u := newFile(f, name, false)
		defaultInput = u
		return []lua.Value{u}
	})
	reg(iot, "output", func(st *lua.State, args []lua.Value) []lua.Value {
		v := lua.Arg(args, 0)
		if v == nil {
			return []lua.Value{defaultOutput}
		}
		if u, ok := v.(*lua.Userdata); ok {
			lf, ok := u.Data.(*luaFile)
			if !ok {
				st.RaiseError("bad argument #1 to 'io.output' (FILE* expected, got %s)", st.TypeNameOf(v))
			}
			if lf.closed {
				st.RaiseError("attempt to use a closed file")
			}
			defaultOutput = u
			return []lua.Value{u}
		}
		name, ok := v.(string)
		if !ok {
			switch v.(type) {
			case int64, float64:
				name = lua.NumberToString(v)
			default:
				st.RaiseError("bad argument #1 to 'io.output' (FILE* expected, got %s)", st.TypeNameOf(v))
			}
		}
		f, err := os.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
		if err != nil {
			st.RaiseError("cannot open file '%s' (%s)", name, lua.FileErrorMessage(err))
		}
		u := newFile(f, name, false)
		defaultOutput = u
		return []lua.Value{u}
	})
	reg(iot, "close", func(st *lua.State, args []lua.Value) []lua.Value {
		if len(args) == 0 {
			return closeLuaFile(st, checkFile(st, defaultOutput), true)
		}
		return closeLuaFile(st, checkFile(st, lua.Arg(args, 0)), true)
	})
	reg(iot, "type", func(st *lua.State, args []lua.Value) []lua.Value {
		u, ok := lua.Arg(args, 0).(*lua.Userdata)
		if !ok {
			return []lua.Value{nil}
		}
		lf, ok := u.Data.(*luaFile)
		if !ok {
			return []lua.Value{nil}
		}
		if lf.closed {
			return []lua.Value{"closed file"}
		}
		return []lua.Value{"file"}
	})
	iot.RawSet("__index", iot)
	st.Globals().RawSet("io", iot)
	if pkg, ok := st.Globals().RawGet("package").(*lua.Table); ok {
		if loaded, ok := pkg.RawGet("loaded").(*lua.Table); ok {
			loaded.RawSet("io", iot)
		}
	}
}
