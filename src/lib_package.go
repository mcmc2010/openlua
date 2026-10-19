package main

import (
	"os"
	"strings"
)

func (st *State) openPackage() {
	pkg := NewTable()
	loaded := NewTable()
	preload := NewTable()
	pkg.RawSet("loaded", loaded)
	pkg.RawSet("preload", preload)
	pkg.RawSet("path", "./?.lua;./?/init.lua")
	pkg.RawSet("cpath", "")
	pkg.RawSet("config", "/\n;\n?\n!\n-\n")
	loaded.RawSet("_G", st.globals)
	loaded.RawSet("package", pkg)
	st.globals.RawSet("package", pkg)
	loaded.RawSet("string", st.globals.RawGet("string"))
	loaded.RawSet("table", st.globals.RawGet("table"))
	loaded.RawSet("math", st.globals.RawGet("math"))
	loaded.RawSet("io", st.globals.RawGet("io"))
	loaded.RawSet("os", st.globals.RawGet("os"))
	loaded.RawSet("utf8", st.globals.RawGet("utf8"))
	loaded.RawSet("coroutine", st.globals.RawGet("coroutine"))
	loaded.RawSet("debug", st.globals.RawGet("debug"))

	st.globals.RawSet("require", &GoFunction{Name: "require", Fn: func(st *State, args []Value) []Value {
		name := strArg(st, args, 0)
		if v, ok := loaded.Get(name); ok && v != nil {
			return []Value{v}
		}
		if v, ok := preload.Get(name); ok && v != nil {
			res := st.call(v, []Value{name})
			mod := firstValue(res)
			if mod == nil {
				mod = true
			}
			loaded.RawSet(name, mod)
			return []Value{mod, name}
		}
		pathVal := pkg.RawGet("path")
		path, _ := pathVal.(string)
		for _, tmpl := range strings.Split(path, ";") {
			if tmpl == "" {
				continue
			}
			file := strings.ReplaceAll(tmpl, "?", strings.ReplaceAll(name, ".", "/"))
			data, err := os.ReadFile(file)
			if err != nil {
				continue
			}
			block, perr := Parse("@"+file, data)
			if perr != nil {
				panic(perr)
			}
			cl := st.newClosure(&FuncProto{Body: block, IsVararg: true, Name: "chunk", Chunk: "@" + file, UpvalNames: block.UpvalNames, LastLine: block.LastLine, Source: block.Source}, (&Env{}).bind("_ENV", st.globals))
			res := st.call(cl, []Value{name})
			mod := firstValue(res)
			if mod == nil {
				mod = true
			}
			loaded.RawSet(name, mod)
			return []Value{mod, file}
		}
		st.rtError("module '%s' not found", name)
		return nil
	}})
}
