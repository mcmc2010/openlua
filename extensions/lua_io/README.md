# lua_io

The Lua `io` library, kept out of the core interpreter.

- Backend CLI: `cmd/lua/main.go` blank-imports this package, so `io` is
  available automatically.
- Unity/native frontend: `cmd/libopenlua` does not import this package, so the
  `io` global is `nil` and no file/process code is linked.

The package registers itself with `lua.RegisterLib` from its `init` function.
`io.popen` is implemented for Unix and Windows; iOS and WebAssembly return
"not supported".
