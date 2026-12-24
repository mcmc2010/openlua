package lua

// This file is the small public surface used by the CLI, the C ABI and
// extension packages.  It intentionally keeps the rest of the interpreter
// unexported.

// Arg returns args[i] or nil when the argument is absent.
func Arg(args []Value, i int) Value { return argN(args, i) }

// StringArg implements the usual Lua string argument check.
func StringArg(st *State, args []Value, i int) string { return strArg(st, args, i) }

// NumberToInteger converts a Lua number to an integer when exact.
func NumberToInteger(v Value) (int64, bool) { return numberToInteger(v) }

// NumberToFloat converts a Lua number to a float64.
func NumberToFloat(v Value) (float64, bool) { return numberToFloat(v) }

// NumberToString formats a Lua number the way tostring does.
func NumberToString(v Value) string { return numberToString(v) }

// ConcatString converts strings and numbers for concatenation/io.write.
func ConcatString(v Value) (string, bool) { return concatString(v) }

// ParseNumber parses a Lua numeral (decimal/hex integer or float).
func ParseNumber(s string) (Value, bool) { return parseNumber(s) }

// Truthy reports Lua truthiness.
func Truthy(v Value) bool { return truthy(v) }

// IsFunction reports whether v is a Lua function or Go function.
func IsFunction(v Value) bool { return isFunction(v) }

// Call invokes a Lua/Go function.  Lua errors are propagated as *LuaError.
func (st *State) Call(fn Value, args []Value) []Value { return st.call(fn, args) }

// PCall invokes a Lua/Go function and converts Lua errors into an error.
func (st *State) PCall(fn Value, args []Value) (res []Value, err error) {
	defer func() {
		if r := recover(); r != nil {
			if le, ok := r.(*LuaError); ok {
				err = le
				return
			}
			panic(r)
		}
	}()
	return st.call(fn, args), nil
}

// Globals returns the global table of the state.
func (st *State) Globals() *Table { return st.globals }

// RaiseError raises a Lua error with the current position prefix.
func (st *State) RaiseError(format string, args ...any) { st.rtError(format, args...) }

// TypeNameOf returns the Lua type name, honoring __name.
func (st *State) TypeNameOf(v Value) string { return st.typeNameOf(v) }

// ToString converts a value to a string using Lua's tostring rules.
func (st *State) ToString(v Value) string { return st.tostring(v) }

// DecimalComma reports whether the locale uses a decimal comma.
func (st *State) DecimalComma() bool { return st.decComma }

// SetDecimalComma updates the locale decimal separator.
func (st *State) SetDecimalComma(v bool) { st.decComma = v }

// Traceback returns the current Lua stack traceback.
func (st *State) Traceback() string { return st.traceback() }

// CompileChunk parses a chunk into an immutable FuncProto that can be
// instantiated later in one or more States.
func CompileChunk(name string, src []byte) (*FuncProto, error) {
	if name == "" {
		name = "=string"
	}
	block, err := Parse(name, src)
	if err != nil {
		return nil, err
	}
	return &FuncProto{
		Body:       block,
		IsVararg:   true,
		Name:       "main chunk",
		Chunk:      name,
		UpvalNames: block.UpvalNames,
		LastLine:   block.LastLine,
		Source:     block.Source,
	}, nil
}

// NewChunkClosure creates a fresh closure for proto bound to this State's
// global environment.
func (st *State) NewChunkClosure(proto *FuncProto) *Closure {
	return st.newClosure(proto, (&Env{}).bind("_ENV", st.globals))
}

// DoChunk compiles and runs a chunk, returning its results.  Lua errors are
// returned as *LuaError.
func (st *State) DoChunk(name string, src []byte) (res []Value, err error) {
	proto, perr := CompileChunk(name, src)
	if perr != nil {
		return nil, perr
	}
	cl := st.NewChunkClosure(proto)
	defer func() {
		if r := recover(); r != nil {
			if le, ok := r.(*LuaError); ok {
				res, err = nil, le
				return
			}
			panic(r)
		}
	}()
	res = st.callClosure(cl, nil)
	return res, nil
}

// DoString compiles and runs a chunk.  Lua errors are returned as *LuaError.
func (st *State) DoString(name string, src []byte) error {
	_, err := st.DoChunk(name, src)
	return err
}

// DoFile is DoString with a @filename chunk name.
func (st *State) DoFile(filename string, src []byte) error {
	return st.DoString("@"+filename, src)
}

// QuoteLua returns a quoted Lua string literal.
func QuoteLua(s string) string { return quoteLua(s) }
