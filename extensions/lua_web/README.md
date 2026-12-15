# lua_web

A small HTTP/HTTPS extension for the backend.  It registers a process-level
`WebApp` table, also available as `require("webapp")`.

```lua
local server = WebApp.Create()

server:Get("/hello", function(req, res)
    res:Write("Hello World!")
end)
server:Post("/status", function(req, res)
    res:Write("ok")
end)
server:All("/ping", function(req, res)   -- currently GET + POST
    res:Write("pong")
end)

WebApp.AddHandler("GET", "/fallback", function(req, res)
    res:Write("global")
end)

server:Listen(8080)
WebApp.Run({server})   -- blocks until SIGINT/SIGTERM; returns true
server:Close()         -- idempotent cleanup
```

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

Default `Listen(port)` binds IPv4 `0.0.0.0` only.  `IPv6 = true` binds a
dual-stack socket on `[::]` that accepts both IPv6 and IPv4 clients.  When a
specific IPv6 address is given via `Host`/`IP`/`Address` (e.g.
`{ Port = 8443, Host = "::1" }`), only that IPv6 address is bound (no IPv4).
A literal IPv4 address in `Host` binds IPv4 only.  `Listen` binds the socket
and raises a Lua error on failure.  `Run` starts accepting requests.

## Handler API

`function(req, res)`

Request methods:

- `req:Method()`
- `req:Path()`
- `req:Query()` -> table of first values, or `req:Query(name)` -> string/nil
- `req:Header(name)` -> string/nil
- `req:Body()` -> string
- `req:IP()` -> client IP string

Response methods:

- `res:Write(text)` — append text body (string or number)
- `res:Status(code)`
- `res:Header(name, value)`

Default response is `200`, `text/plain; charset=utf-8`.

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
- All Lua handler dispatch happens on the calling Lua State (one request at a
  time); request goroutines only enqueue jobs.  No async coroutine scheduler is
  implemented yet.
- Handler Lua errors are logged and produce HTTP 500; configuration errors
  (`Listen`, `SetCertFiles`, `Run`) raise Lua errors so Lua can print/recover
  them.
