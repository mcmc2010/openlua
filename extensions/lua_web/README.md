# lua_web

A small HTTP/HTTPS extension for the backend.  It registers a process-level
`WebApp` table, also available as `require("webapp")`.

Server setup stays in the long-lived Server State:

```lua
local server = WebApp.Create()

server:Get("/hello", "example/handlers/hello.lua")
server:Post("/status", { File = "example/handlers/status.lua", Func = "handle" })
server:All("/ping", "example/handlers/ping.lua")   -- GET + POST

-- Optional route options: inject context.user_state_manager for admin routes.
server:Get("/admin/states", "example/handlers/admin.lua", {
    WithUserStateManager = true,
})

WebApp.AddHandler("GET", "/fallback", "example/handlers/fallback.lua")

server:Listen(8080)
WebApp.Run({server})   -- blocks until SIGINT/SIGTERM; returns true
server:Close()         -- idempotent cleanup
```

Handler files are executed in a fresh **User State per request** by
`UserStateManager`, then that State is closed and its memory can be reclaimed:

```lua
-- example/handlers/hello.lua
return function(context)
    context.res:Write("Hello World!")
end
```

A handler file can also return a table containing the function (`{ File =
"...", Func = "handle" }`) or define a global/table function named `Func`
(default `handle`).

Route registration (`Get/Post/All/AddHandler`) accepts an optional options
table:

- `WithUserStateManager = true` injects `context.user_state_manager`; all
  other handlers do not get that field.
- `WithLocalAccessOnly = true` only allows requests whose `Host` is a local
  hostname/IP (`localhost`, `*.localhost`, `127.0.0.0/8`, `::1`).  Other
  requests receive `403 Forbidden`.
- `WithLoopbackAccessOnly = true` only allows requests whose direct peer
  address is loopback or a local/private network address (`127.0.0.0/8`,
  `::1`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7`,
  link-local, and CGNAT `100.64.0.0/10`).  Other requests receive
  `403 Forbidden`.  This check uses the TCP peer address, not
  `X-Forwarded-For`, so forwarded headers cannot bypass it.

Both access checks are enforced before a User State is created.

Handler paths are resolved as absolute, then relative to the App root
(`WebApp.GetRootPath()`), then relative to the Web root
(`WebApp.GetServerPath()`).

### Script caching

`WebApp.CachedLoadScript` defaults to `true`:

- `true`: handler files are read/compiled once per path into an immutable
  `FuncProto`; each request still gets a fresh User State and a fresh closure
  from that proto, but does not re-read/re-parse the file.
- `false`: every request re-reads and recompiles the handler file (as in
  `example/www.lua`, useful for development/hot reload).

The value is snapshotted when `WebApp.Run` starts, so set it before `Run`.

### Development mode

`WebApp.DevelopmentMode` defaults to `false` and is also snapshotted at `Run`:

- `false`: handler load/compile/runtime errors use the normal 500 error page
  (`www/500.html` if present) or plain `Internal Server Error`.
- `true`: HTTP 500/400 responses render a styled HTML developer error page
  (using `/__openlua/error.css`) with the escaped Lua error message and stack
  traceback, making browser debugging easier.  Do not enable this in
  production.

### Request logging

`WebApp.PrintRequestLog` defaults to `false` and is snapshotted at `Run`.
When enabled, every request logs one access line to stderr after the response
is produced, including built-in resources and error responses:

```
2026-12-24 18:00:00 [web] GET /ping 200 12B 0.48ms remote=127.0.0.1
```

Fields: timestamp, method, request URI (path + query), status code, response
bytes, latency and direct peer IP.

### State split

- **Server State**: created by `cmd/lua-web`; owns `WebApp`, routes, server
  objects, listeners/TLS and the `Run` loop.  It does not execute user
  handlers.
- **User State**: one per HTTP request, created by `UserStateManager`; opens
  only safe libs (`base/string/table/math/utf8/coroutine`, no
  `os/io/debug/package/require/loadfile/dofile/collectgarbage`), loads the
  handler file, calls it with per-request `context`, writes the response, then
  `State.Close()` runs.  Request-local tables, strings, locals and closures
  are released with that State.
- Requests are dispatched concurrently (one goroutine per request), each with
  its own User State; `UserStateManager` is thread-safe.

### UserStateManager observability

Only routes registered with `{ WithUserStateManager = true }` receive
`context.user_state_manager` (a userdata):

```lua
return function(context)
    local m = context.user_state_manager
    context.res:Json({
        stats = m:Stats(),
        states = m:List(),
    })
end
```

Methods:

- `m:Active()` -> number of currently running User States
- `m:Stats()` -> `{ active=, max_active=, total_created=, total_closed= }`
- `m:List()` -> array of `{ id=, method=, path=, handler=, status=, elapsed= }`
  (`elapsed` is seconds; the calling admin state is included)
- `m:Get(id)` -> one state table or `nil`

## Root / server paths

- `WebApp.GetRootPath()` returns the application root directory (default:
  current working directory at state creation).
- `WebApp.SetRootPath(path)` changes it (resolved to an absolute path) and
  returns `true`.
- `WebApp.GetServerPath()` returns the WWW static/server root (defaults to the
  root path until explicitly set).
- `WebApp.SetServerPath(path)` changes it (resolved to an absolute path) and
  returns `true`.  This is preparation for static files/host VFS later.

## Routing

- Request path is `URL.Path`; query parameters are separate (`req:Query`).
- Server-specific routes are matched first, then `WebApp.AddHandler` global
  routes as a fallback.
- `All` currently registers both `GET` and `POST`.
- Supported methods are `GET` and `POST`; other methods return 404.

## HTTPS

Call `SetCertFiles(cert, key)` **before** `Listen`.  Relative certificate paths
are resolved under the app root (`WebApp.GetRootPath()`, normally the process
working directory), i.e. `certs/www.crt` -> `<app>/certs/www.crt`.  It
validates/loads the certificate pair and raises a Lua error on failure.  After
`SetCertFiles`, `Listen` creates a TLS listener.

```lua
server:SetCertFiles("certs/cert.pem", "certs/key.pem")
server:Listen({ Port = 8443, IPv6 = true })
```

### Insecure testing connections

`server:AllowInsecureConnection(true)` (default `false`, must be called before
`Listen`) is intended only for local testing:

- A TLS listener still serves **HTTPS only**; plaintext HTTP is rejected.
- It allows legacy TLS versions (TLS 1.0/1.1) and suppresses server-side log
  noise from clients rejecting a self-signed certificate
  (`remote error: tls: unknown certificate`).
- It cannot make TLS clients trust a self-signed certificate; HTTPS clients
  still need to trust the certificate or disable verification (`curl -k`,
  browser proceed, `InsecureSkipVerify: true`, etc.).  Keep it disabled in
  production.

Default `Listen(port)` binds IPv4 `0.0.0.0` only.  `IPv6 = true` binds a
dual-stack socket on `[::]` that accepts both IPv6 and IPv4 clients.  When a
specific IPv6 address is given via `Host`/`IP`/`Address` (e.g.
`{ Port = 8443, Host = "::1" }`), only that IPv6 address is bound (no IPv4).
A literal IPv4 address in `Host` binds IPv4 only.  `Listen` binds the socket
and raises a Lua error on failure.  `Run` starts accepting requests.

## Handler API

`function(context)`

`context` is a per-request table with:

- `context.req` — request object
- `context.res` — response object
- `context.Null` — JSON null sentinel for `res:Json` (a Lua `nil` value
  removes the key entirely; use `context.Null` to emit `"key":null`)

Context methods:

- `context:Timestamp()` -> current Unix time in seconds
- `context:Latency()` -> milliseconds elapsed since the server received the
  request (including queueing/handler loading time)

Request methods (on `context.req`):

- `req:Method()`
- `req:Path()`
- `req:Query()` -> table of first values, or `req:Query(name)` -> string/nil
- `req:Header(name)` -> string/nil
- `req:Body()` -> string
- `req:IP()` -> direct peer IP string
- `req:RemoteAddress([index])` -> client address from `X-Forwarded-For` (index
  0 by default = original client), falling back to the direct peer IP
- `req:RemoteAddresses()` -> table of all forwarded addresses (or one direct
  peer address); note that `X-Forwarded-For` is only trustworthy behind a
  trusted proxy

Response methods (on `context.res`):

- `res:Write(text)` — append text body (string or number); does not guess content type
- `res:Json(value)` — encode a Lua value (table/array/scalar) as JSON and set
  `Content-Type: application/json; charset=utf-8`
- `res:JsonString(text)` — write a pre-serialized JSON string and set the JSON
  content type (use this instead of `Write` for raw JSON)
- `res:Code(code)` — set HTTP status code (100–599); `res:Status(code)` is an alias
- `res:Header(name, value)`

Default response is `200`, `text/plain; charset=utf-8`.  When a handler sets a
4xx/5xx code via `res:Code(code)` and writes no body (and no `Content-Type`),
the server automatically fills the body from `<serverPath>/<code>.html` if that
file exists, e.g. `res:Code(404)` serves `www/404.html`.

## Run / Close

- `WebApp.Run({server, ...})` blocks and serves all listed servers.
- On `SIGINT`/`SIGTERM` it force-closes listeners/connections and returns
  `true` to Lua, so the script can call `Close()`.
- `Listen(port, callback)` / `Listen(options, callback)` accepts an optional
  callback `function(err)`.  It is invoked with `nil` when `Run` starts that
  server (after the socket is bound).  `Listen` binding failures still raise a
  Lua error.
- `server:Close()` closes the server/listener, is idempotent, and returns
  `true`.
- Request handler dispatch is concurrent; each request owns a fresh User State
  that is closed when the response is written.  Lua coroutine-level suspended
  counts / request timeout cancellation are not implemented yet.
- Handler Lua errors are logged and produce HTTP 500; configuration errors
  (`Listen`, `SetCertFiles`, `Run`) raise Lua errors so Lua can print/recover
  them.
- Error responses look for `<serverPath>/<status>.html` (e.g. `www/404.html`)
  first, then fall back to the embedded pages in `native/` (`native/404.html`,
  etc.); if neither exists, plain text is returned.  Built-in pages:
  `400, 401, 403, 404, 405, 408, 413, 429, 500, 502, 503, 504`.
- Built-in resources are served under the reserved prefix `/__openlua/`, e.g.
  `/__openlua/error.css` (used by the default error pages).
