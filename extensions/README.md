# OpenLua extensions

Extensions are ordinary Go packages that register a standard-library opener
with the core interpreter:

```go
package mylib

import "openlua/lua"

func init() {
    lua.RegisterLib(Open)
}

func Open(st *lua.State) {
    // create tables/functions and attach them to st.Globals()
}
```

The backend CLI (`cmd/lua`) imports the extension for its side effect:

```go
import _ "openlua/extensions/my_lib"
```

The Unity/native frontend (`cmd/libopenlua`) does not import extension
packages, so the frontend binary only contains the core.

Current extensions:

- `lua_io` — Lua `io` library, loaded only by the backend CLI.
- `lua_web` — small HTTP/HTTPS server API (`WebApp` / `require("webapp")`),
  loaded by `cmd/lua-web`.
