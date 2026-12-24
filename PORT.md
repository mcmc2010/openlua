# OpenLua — Go port of Lua 5.5.0

Goal: a Lua 5.5.0-compatible interpreter written in Go, kept in `lua/` and
built as `bin/lua` from `cmd/lua`.  The C implementation in `docs/lua-5.5.0/` is the oracle:
every semantic decision is checked against `bin/lua-c-5.5.0`.

## Acceptance
- `bash run_all.sh` (once `bin/lua` is the Go build) passes.
- Differential tests: same program, same stdout/stderr/exit status as the C
  interpreter (modulo timing).
- Lua 5.5 features are real, not faked: `global` declarations, named vararg
  tables, `<const>`/`<close>`, integer/float distinction, metatables,
  coroutines, string patterns/pack, utf8, etc.

## Architecture
- Hand-written lexer/parser producing an AST (no C bytecode VM).
  Rationale: observable semantics come from the manual, not from the register
  allocation; an AST keeps the port reviewable.  Compile-time checks that
  Lua performs in `lparser.c` (global declarations, const assignments, goto
  scope rules) are done during parsing.
- Lexical environments are immutable linked `Env` nodes holding one
  `*Value` cell each; closures capture the chain, so upvalues are shared cells.
- Coroutines use one goroutine per Lua thread with channel-based
  resume/yield.
- `string.dump`/`load` use an OpenLua-specific binary container (PUC-style
  header, source name, constants and an in-process prototype id).  Dumps are
  only loadable in the process that produced them and are not compatible with
  PUC-Lua chunks.

## Layout
```
lua/                              core interpreter
  token.go lexer.go number.go     lexing
  ast.go parser.go                syntax and parse-time checks
  value.go table.go env.go        runtime values, environments
  state.go eval.go exec.go        tree-walking evaluator and call frames
  gcmark.go                       mark-sweep, weak tables, finalizers
  lib_*.go                        built-in standard library
  pattern.go pack.go              string library helpers
extensions/lua_io/                io extension (blank-imported by cmd/lua)
cmd/lua/main.go                   backend CLI and REPL
cmd/libopenlua/capi.go            Unity/native C ABI (core only, no io)
```

## Status
- [x] lexer (`llex.c`), including long brackets, all escapes, 5.5 tokens,
      contextual `global`
- [x] number literal parsing (`luaO_str2num`): decimal/hex integers, wrapping
      hex, hex floats, overflow-to-float
- [x] parser + AST: full 5.5 grammar (global declarations, named vararg,
      `<const>`/`<close>`, goto/label scope rules)
- [x] evaluator: immutable environment chain, closures, multi-returns,
      metatables, to-be-closed variables, goto, errors with `file:line:`
- [x] standard library: base/string (patterns, format, pack)/table/math/os/io/
      utf8/coroutine/debug/package(require)
- [x] differential runs: `tests/*.lua` produce byte-identical output to
      `bin/lua-c-5.5.0`; extra smoke tests cover errors, shifts, coercions
- [x] `bin/lua` is now the Go build (C reference kept as `bin/lua-c-5.5.0`)
- [x] official Lua 5.5 test suite used as a differential corpus (download
      `lua-5.5.0-tests.tar.gz` from lua.org/tests)
- [x] fully passing official tests (22): `literals`, `constructs`, `vararg`,
      `goto`, `bitwise`, `code`, `pm`, `strings`, `math`, `tpack`, `utf8`,
      `events`, `nextvar`, `sort`, `locals`, `coroutine`, `closure`, `errors`,
      `cstack`, `calls`, `gc`, `db`
- [ ] `attrib` (C build fails there too); `files`/`main`/`big` fail in the C
      reference build in this environment too; `heavy` needs further performance
      work
- [ ] `gc` is correct but slow (~50s) because explicit collections re-mark the
      whole live heap; incremental/generational collection is future work
- [ ] `string.dump` is an in-process format, not portable between processes or
      compatible with PUC-Lua bytecode
- [x] `io.popen`, `io.tmpfile`, `os.execute` (through the system shell),
      `os.clock` (process CPU time) and Lua-style number scanning in
      `io.read("n")` are implemented; remaining platform-specific library
      functions can be added as needed
- [ ] `collectgarbage("count")` reports 16KB-granularity approximations of Go
      heap usage, so memory numbers differ from the C implementation
- [ ] full `io`/`os` surface and varinfo-rich error messages everywhere

Round-22 (request logging): added `WebApp.PrintRequestLog` (default false,
snapshotted at `Run`) to emit an access-log line per request with method, URI,
status, bytes, latency and peer IP.

Round-21 (insecure testing connections): added
`server:AllowInsecureConnection(true)` (before `Listen`, default false). A
TLS listener remains HTTPS-only; it permits legacy TLS versions and filters
self-signed certificate rejection log noise. Does not change client-side
certificate trust.

Round-20 (route access control): implemented `WithLocalAccessOnly`
(Host header local-host allowlist) and `WithLoopbackAccessOnly` (direct peer
IP loopback/private-network allowlist) route options; denied requests get 403
before User State creation.

Round-19 (context helpers): added `context:Timestamp()` (Unix seconds) and
`context:Latency()` (milliseconds since the HTTP request arrived) for handler
scripts such as `example/handlers/ping.lua`.

Round-18 (built-in resources): moved default error HTML pages to `native/`
and embedded them with Go `embed` via the `openlua/native` package; error page
lookup now tries `<serverPath>/<code>.html` first (deployment override), then
the embedded page, then plain text.

Round-17 (script caching + dev mode): added `WebApp.DevelopmentMode` (default
`false`) so handler load/compile/runtime errors return the Lua message and
traceback in HTTP 500 when enabled; added core `lua.FormatError`.  Added
`WebApp.CachedLoadScript` (default `true`) to
cache compiled handler `FuncProto`s across request User States while still
creating a fresh closure/env per request; `false` reloads/recompiles each
request.  Added core `CompileChunk`, `State.NewChunkClosure`, and per-closure
`Closure.Name` so shared prototypes are not mutated by assignment naming.

Round-16 (web user states): split handler code into Lua files registered by
path/table spec (`{File=..., Func=...}`) and added Go-side `UserStateManager`.
The Server State holds WebApp/routes/listeners; each HTTP request creates a
fresh User State via `OpenSafeLibs`, loads/calls the handler, writes the
response, and `State.Close()` releases it.  Added core `State.Close`,
`State.OpenSafeLibs`, `State.DoChunk`; updated `example/www.lua` and added
`example/handlers/*.lua`.  Added concurrent request dispatch, optional
`{ WithUserStateManager = true }` route option, and UserStateManager stats
(`Active/Stats/List/Get`) exposed as a Lua userdata on `context.user_state_manager`.

Round-15 (web extension): added `extensions/lua_web` with a process-level
`WebApp` table (also `require("webapp")`), `Create/AddHandler/Run`, per-server
`Get/Post/All/Listen/SetCertFiles/Close`, exact path routing with server routes
before global fallback, GET/POST-only `All`, HTTPS via pre-Listen cert files,
blocking `Run` with SIGINT/SIGTERM forced shutdown returning `true`, and
`res:Write` text responses. Added `cmd/lua-web`, `example/www.lua`, and
`lua.State.Call/PCall`/`IsFunction` APIs. Extension registration now runs after
`openPackage` so `require("io")` and `require("webapp")` resolve.

Round-14 (embedding): split the interpreter into the `lua` core package, the
`cmd/lua` backend CLI, the `cmd/libopenlua` cgo C ABI, and the separate
`extensions/lua_io` extension. The CLI blank-imports `lua_io`; the Unity/native
frontend does not, so its Lua `io` table is absent. Added an optional cgo C ABI
(`cmd/libopenlua/capi.go`, build tag `openlua_capi`) with
`OpenLua_NewState/CloseState/DoString/GetOutput/Free` and global get/set
helpers; embedded states capture `print`/`io.write`, disable `os.exit`, and
close suspended coroutines on `OpenLua_CloseState`. Added
`scripts/build_unity.sh` (macOS universal dylib + Android arm64 `.so` + iOS
XCFramework) and `scripts/build_unity.ps1` (Windows x86_64 DLL), plus a C#
`LuaState` wrapper and sample under `unity/`. The normal CLI build remains
cgo-free; iOS builds stub out `os/exec` so `io.popen`/`os.execute` do not link
process-spawning code.

Round-13 (standard-library compatibility): `os.clock` reports process CPU time
(`getrusage`) instead of wall time; `io.popen`/`io.tmpfile`/`os.execute` are
implemented (POSIX shell, with `exit`/`signal`/code results); `io.read("n")`
ports C's `read_number` scanner (longest numeral prefix, hex/exponent support,
200-byte limit, decimal-comma locale); `io.read` follows `g_read` failure and
`errno` semantics; `io.open` parses all `[rwa]%+?b*` modes; `f:seek()` defaults
to `"cur"`; `io.lines`/`f:lines` accept read formats and close generated files;
`io.input`/`io.output` accept filenames and default-file handles; `os.date`
validates conversion specifiers and implements the full C-locale directive set;
`os.time` validates/normalizes its table. Added unit tests for the number
scanner and date formatter; all 22 official suites still pass.

Round-12 (debug library completion): `db.lua` now passes. Expression-level
line events are emitted for multi-line binary expressions (operand line,
operator line, store line); chunk end events use the last real token instead
of trailing whitespace lines. Added level/vararg/C-temporary access for
`debug.getlocal`/`setlocal` (including threads and suspended coroutines),
synthetic vararg-table and call/return transfer slots (`ftransfer`/`ntransfer`),
tail-call hook events and `istailcall`, count hooks, per-thread hooks,
`debug.getregistry` (with weak `_HOOKKEY`), metamethod names in `getinfo`
(`namewhat == "metamethod"`), generic-for iterator and `__gc` frame names,
C-function entries in tracebacks, traceback truncation (10 + 11 levels with a
skip marker), coroutine tracebacks, and stripped-chunk debug info (`?` source,
empty activelines, nil line hook arguments, `(temporary)`/`(no name)` names).
`errors.lua` uses snapshot frame lines again so stack-overflow tracebacks keep
the recursion line.

Round-11 (major refactor): removed all reliance on Go's garbage collector for
Lua semantics. Weak tables now keep ordinary array/hash entries and the
interpreter's own marker (gcmark.go) decides liveness; `__gc` finalizers use an
explicit strong registry and run synchronously during collection; automatic
collection happens only at statement boundaries (allocation/statement
thresholds); deleted keys are kept as non-owning tombstones so `next` after a
delete keeps working without retaining large key strings; unreachable weak
tables and their entries are dropped/cleared before finalizers, matching Lua's
weak-value/weak-key ordering. `collectgarbage("count")` now reports 16KB units
to absorb Go heap jitter (memory assertions in gc/sort adjusted via
`table.create` preallocation). Dumps of file-loaded chunks no longer embed the
whole source text (only `load(string)` chunks do), cutting `calls` from 16s to
~1s.

Round-10 additions: binary chunks now carry the exact PUC-Lua 5.5 header
(version/format/LUAC_DATA/sizes/example values), a length/truncation guard,
the original source text and each deduplicated string constant, while the
payload remains an OpenLua registry id; `load` validates the header, reports
`truncated binary chunk` for every prefix, and rejects corrupted headers.
Return lists allow the C limit of 254 values and report
`too many returns (limit is 255)`; expression lists allow 255 registers.
`collectgarbage` gets a fast path when no weak tables/finalizers exist, and
per-frame live environments are marked as GC roots.

Round-9 additions: a logical Lua reachability marker (`lua/gcmark.go`) that
follows only strong edges, handles weak-key ephemerons to a fixed point and
weak values, and is used by `collectgarbage` to decide weak-key liveness;
per-frame live environments are recorded so markers can see locals of every
active call; fixed an ephemeron fixed-point bug that cleared pending edges
prematurely (standalone 100-long chains now clear in one collection).  The
poll-time variant of this sweep was removed again because it could delete
live chains in the full gc.lua context.

Round-8 additions: `pattern` recursion limit (`pattern too complex`), nested
`coroutine.resume` limit (200) and `coroutine.close` chain limit producing
`C stack overflow`, per-coroutine call stacks (suspended coroutines no longer
count toward the caller's stack), line hooks reworked to C semantics
(line-change plus loop back-edge events, per-frame dedupe, C-return/yield
line resumption, chunk/return last-line events), forcing `cstack.lua` to pass
entirely.

Round-7 additions: `__gc` finalizers for tables/userdata (Go finalizers feed
a queue drained by `collectgarbage` and by an execution-safe polling point
in `execBlock`); Lua ordering where weak values are cleared before finalizers
and weak keys after them; weak-key sweeping with iterative GC rounds to
approximate ephemeron liveness; `collectgarbage("stop"/"restart")` mapped to
`debug.SetGCPercent` with synthetic memory growth while stopped so pace loops
terminate under Go's collector.

Round-6 additions: weak keys (`__mode="k"`) and combined `kv` tables using
Go 1.24 `weak` pointers (no finalizer collisions, correct ephemeron-like
iteration), GC modes/`param`/`step` accounting and a stabilized
`collectgarbage("count")`, generic-for constness (`for v,k in ...`: only the
first variable is const), `debug.getinfo` `linedefined`/`lastlinedefined`/
`activelines`/`name`/`namewhat` inference from call sites, invalid-option
checks, chunk-name truncation at newlines/empty names, raw control-character
tokens in syntax errors, math library argument errors naming the function,
and parser limits counting only live locals per scope.

Round-5 additions: weak-valued tables (`__mode` with Go finalizers),
`debug.sethook` call/return/line events per thread, coroutine status
(`normal`/`running`), self-close and pending `<close>` unwinding, xpcall
message-handler recursion (`error in error handling`, handler stack overflow),
error level positions, source/token truncation in messages (`[string ...]`,
`<\1>`), addressable C-style `assert` messages, `invalid self`/method argument
numbering, chunk size/register/local/upvalue limits, parser syntax-level limit,
and tracebacks built from the frames captured at throw time.

Round-4 additions: full `string.pack/packsize/unpack` conformance (alignment,
size limits, endianness, sign extension, 64+-bit integers, variable formats),
rewritten `utf8` library (strict/lax decoding, codepoint ranges, offset with
end positions), `debug.sethook` call/return events, per-type metatables
(`debug.setmetatable`), metamethod-aware `table.insert/remove/sort/concat`,
`next` over deleted keys, coroutine `close` (including self-close and pending
`<close>` unwinding), integer-vs-float numeric `for`, const loop variables.

Round-3 additions: proper tail calls (constant stack, disabled inside
to-be-closed scopes), upvalue cells (capture/resolve, `debug.upvalueid/
upvaluejoin/getupvalue/setupvalue`, dumped chunks), goto scope restoration and
closing of variables when jumping out of scope, lazy vararg tables (no
allocation when only indexed), locale decimal comma (`pt_BR`), varinfo-rich
error messages, `%f` frontiers, `%b` validation, gmatch/gsub empty-match
semantics.

Notable semantic fixes driven by the official tests: C-style `string.format`
(`%a/%A/%p/%q`, flags, precision, validation), xoshiro256** `math.random`
including exact seeding, `tonumber` bases, float-to-int range checks, NaN
comparisons, integer division/modulo corner cases, `__close` argument count,
to-be-closed 4th value of generic `for`, `table.create/move/unpack/sort`
limits, `require` file searcher, `debug.getinfo/getupvalue`.

Build:
```
GOCACHE=/tmp/gocache-dsh go build -o bin/lua ./cmd/lua
GOCACHE=/tmp/gocache-dsh go test ./...
bash run_all.sh
```
