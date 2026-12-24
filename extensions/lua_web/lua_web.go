package luaweb

import (
	"crypto/tls"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"openlua/lua"
	"openlua/native"
)

// WebApp is a process-level singleton; in practice there is one Lua State per
// process, so one extension table is created per State as well.

type routeKey struct {
	method string
	path   string
}

type handlerSpec struct {
	file               string
	funcName           string
	withUSM            bool
	localAccessOnly    bool
	loopbackAccessOnly bool
}

type webApp struct {
	st               *lua.State
	routes           map[routeKey]handlerSpec
	serverMeta       *lua.Table
	users            *UserStateManager
	running          bool
	rootPath         string
	serverPath       string
	serverPathSet    bool
	table            *lua.Table
	cachedLoadScript bool
	developmentMode  bool
	printRequestLog  bool
}

type webServer struct {
	routes         map[routeKey]handlerSpec
	certFile       string
	keyFile        string
	cert           *tls.Certificate
	listener       net.Listener
	httpServer     *http.Server
	listenCallback lua.Value
	closed         bool
	allowInsecure  bool
}

type webRequest struct {
	r    *http.Request
	body []byte
}

type webResponse struct {
	body    strings.Builder
	status  int
	headers http.Header
}

type webJob struct {
	srv     *webServer
	w       http.ResponseWriter
	r       *http.Request
	arrived time.Time
	done    chan struct{}
}

func init() {
	lua.RegisterLib(Open)
}

// Open installs the WebApp table into a Lua State.
func Open(st *lua.State) {
	app := newWebApp(st)

	tbl := lua.NewTable()
	tbl.RawSet("Create", &lua.GoFunction{Name: "Create", Fn: app.create})
	tbl.RawSet("AddHandler", &lua.GoFunction{Name: "AddHandler", Fn: app.addHandler})
	tbl.RawSet("Run", &lua.GoFunction{Name: "Run", Fn: app.run})
	tbl.RawSet("GetRootPath", &lua.GoFunction{Name: "GetRootPath", Fn: app.getRootPath})
	tbl.RawSet("SetRootPath", &lua.GoFunction{Name: "SetRootPath", Fn: app.setRootPath})
	tbl.RawSet("GetServerPath", &lua.GoFunction{Name: "GetServerPath", Fn: app.getServerPath})
	tbl.RawSet("SetServerPath", &lua.GoFunction{Name: "SetServerPath", Fn: app.setServerPath})
	tbl.RawSet("Null", jsonNull)
	tbl.RawSet("CachedLoadScript", true)
	tbl.RawSet("DevelopmentMode", false)
	tbl.RawSet("PrintRequestLog", false)
	app.table = tbl

	st.Globals().RawSet("WebApp", tbl)
	if pkg, ok := st.Globals().RawGet("package").(*lua.Table); ok {
		if loaded, ok := pkg.RawGet("loaded").(*lua.Table); ok {
			loaded.RawSet("webapp", tbl)
		}
	}
}

func newWebApp(st *lua.State) *webApp {
	root, err := os.Getwd()
	if err != nil || root == "" {
		root = "."
	}
	app := &webApp{
		st:               st,
		routes:           make(map[routeKey]handlerSpec),
		rootPath:         root,
		serverPath:       root,
		cachedLoadScript: true,
	}
	app.users = newUserStateManager(app)
	app.serverMeta = lua.NewTable()
	app.serverMeta.RawSet("__name", "WebApp.Server")

	serverMethods := lua.NewTable()
	serverMethods.RawSet("Get", &lua.GoFunction{Name: "Get", Fn: func(st *lua.State, args []lua.Value) []lua.Value {
		return app.addServerRoute(st, args, "GET")
	}})
	serverMethods.RawSet("Post", &lua.GoFunction{Name: "Post", Fn: func(st *lua.State, args []lua.Value) []lua.Value {
		return app.addServerRoute(st, args, "POST")
	}})
	serverMethods.RawSet("All", &lua.GoFunction{Name: "All", Fn: func(st *lua.State, args []lua.Value) []lua.Value {
		return app.addServerRoute(st, args, "ALL")
	}})
	serverMethods.RawSet("Listen", &lua.GoFunction{Name: "Listen", Fn: app.listen})
	serverMethods.RawSet("SetCertFiles", &lua.GoFunction{Name: "SetCertFiles", Fn: app.setCertFiles})
	serverMethods.RawSet("AllowInsecureConnection", &lua.GoFunction{Name: "AllowInsecureConnection", Fn: app.allowInsecureConnection})
	serverMethods.RawSet("Close", &lua.GoFunction{Name: "Close", Fn: app.closeServer})
	app.serverMeta.RawSet("__index", serverMethods)

	return app
}

func newRequestMeta() *lua.Table {
	requestMethods := lua.NewTable()
	requestMethods.RawSet("Method", &lua.GoFunction{Name: "Method", Fn: requestMethod})
	requestMethods.RawSet("Path", &lua.GoFunction{Name: "Path", Fn: requestPath})
	requestMethods.RawSet("Query", &lua.GoFunction{Name: "Query", Fn: requestQuery})
	requestMethods.RawSet("Header", &lua.GoFunction{Name: "Header", Fn: requestHeader})
	requestMethods.RawSet("Body", &lua.GoFunction{Name: "Body", Fn: requestBody})
	requestMethods.RawSet("IP", &lua.GoFunction{Name: "IP", Fn: requestIP})
	requestMethods.RawSet("RemoteAddress", &lua.GoFunction{Name: "RemoteAddress", Fn: requestRemoteAddress})
	requestMethods.RawSet("RemoteAddresses", &lua.GoFunction{Name: "RemoteAddresses", Fn: requestRemoteAddresses})
	meta := lua.NewTable()
	meta.RawSet("__name", "WebApp.Request")
	meta.RawSet("__index", requestMethods)
	return meta
}

func newResponseMeta() *lua.Table {
	responseMethods := lua.NewTable()
	responseMethods.RawSet("Write", &lua.GoFunction{Name: "Write", Fn: responseWrite})
	responseMethods.RawSet("Json", &lua.GoFunction{Name: "Json", Fn: responseJson})
	responseMethods.RawSet("JsonString", &lua.GoFunction{Name: "JsonString", Fn: responseJsonString})
	responseMethods.RawSet("Code", &lua.GoFunction{Name: "Code", Fn: responseCode})
	responseMethods.RawSet("Status", &lua.GoFunction{Name: "Status", Fn: responseStatus})
	responseMethods.RawSet("Header", &lua.GoFunction{Name: "Header", Fn: responseHeader})
	meta := lua.NewTable()
	meta.RawSet("__name", "WebApp.Response")
	meta.RawSet("__index", responseMethods)
	return meta
}

func (app *webApp) getRootPath(st *lua.State, args []lua.Value) []lua.Value {
	return []lua.Value{app.rootPath}
}

func (app *webApp) setRootPath(st *lua.State, args []lua.Value) []lua.Value {
	path := normalizePath(st, args, 0, "SetRootPath")
	app.rootPath = path
	if !app.serverPathSet {
		app.serverPath = path
	}
	return []lua.Value{true}
}

func (app *webApp) getServerPath(st *lua.State, args []lua.Value) []lua.Value {
	return []lua.Value{app.serverPath}
}

func (app *webApp) setServerPath(st *lua.State, args []lua.Value) []lua.Value {
	app.serverPath = normalizePath(st, args, 0, "SetServerPath")
	app.serverPathSet = true
	return []lua.Value{true}
}

func resolveUnder(base, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Clean(filepath.Join(base, path))
}

func normalizePath(st *lua.State, args []lua.Value, idx int, fname string) string {
	path := lua.StringArg(st, args, idx)
	if path == "" {
		st.RaiseError("bad argument #1 to '%s' (non-empty string expected)", fname)
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return path
}

func serverFrom(st *lua.State, v lua.Value) *webServer {
	if u, ok := v.(*lua.Userdata); ok {
		if srv, ok := u.Data.(*webServer); ok {
			return srv
		}
	}
	st.RaiseError("bad argument (WebApp.Server expected, got %s)", st.TypeNameOf(v))
	return nil
}

func (app *webApp) create(st *lua.State, args []lua.Value) []lua.Value {
	srv := &webServer{
		routes: make(map[routeKey]handlerSpec),
	}
	ud := &lua.Userdata{
		Data: srv,
		Meta: app.serverMeta,
	}
	return []lua.Value{ud}
}

func (app *webApp) addHandler(st *lua.State, args []lua.Value) []lua.Value {
	method := strings.ToUpper(lua.StringArg(st, args, 0))
	path := lua.StringArg(st, args, 1)
	spec := parseHandlerSpec(st, lua.Arg(args, 2))
	opts := parseRouteOptions(st, lua.Arg(args, 3))
	spec.withUSM = opts.withUSM
	spec.localAccessOnly = opts.localAccessOnly
	spec.loopbackAccessOnly = opts.loopbackAccessOnly
	app.addRoute(app.routes, st, method, path, spec)
	return nil
}

func (app *webApp) addServerRoute(st *lua.State, args []lua.Value, method string) []lua.Value {
	srv := serverFrom(st, lua.Arg(args, 0))
	if srv.closed {
		st.RaiseError("cannot add route to a closed server")
	}
	path := lua.StringArg(st, args, 1)
	spec := parseHandlerSpec(st, lua.Arg(args, 2))
	opts := parseRouteOptions(st, lua.Arg(args, 3))
	spec.withUSM = opts.withUSM
	spec.localAccessOnly = opts.localAccessOnly
	spec.loopbackAccessOnly = opts.loopbackAccessOnly
	app.addRoute(srv.routes, st, method, path, spec)
	return nil
}

func parseHandlerSpec(st *lua.State, v lua.Value) handlerSpec {
	switch x := v.(type) {
	case string:
		if x == "" {
			st.RaiseError("handler file path must not be empty")
		}
		return handlerSpec{file: x}
	case *lua.Table:
		var file string
		for _, key := range []string{"File", "Path"} {
			fv := x.RawGet(key)
			if fv == nil {
				continue
			}
			s, ok := fv.(string)
			if !ok || s == "" {
				st.RaiseError("handler table field '%s' must be a non-empty string", key)
			}
			file = s
			break
		}
		if file == "" {
			st.RaiseError("handler table needs a File/Path field")
		}
		funcName := ""
		if fv := x.RawGet("Func"); fv != nil {
			s, ok := fv.(string)
			if !ok {
				st.RaiseError("handler table field 'Func' must be a string")
			}
			funcName = s
		}
		return handlerSpec{file: file, funcName: funcName}
	default:
		st.RaiseError("handler must be a Lua file path string or {File=..., Func=...} table (got %s)", st.TypeNameOf(v))
		return handlerSpec{}
	}
}

type routeOptions struct {
	withUSM            bool
	localAccessOnly    bool
	loopbackAccessOnly bool
}

func parseRouteOptions(st *lua.State, v lua.Value) routeOptions {
	if v == nil {
		return routeOptions{}
	}
	tbl, ok := v.(*lua.Table)
	if !ok {
		st.RaiseError("route options must be a table (got %s)", st.TypeNameOf(v))
	}
	return routeOptions{
		withUSM:            lua.Truthy(tbl.RawGet("WithUserStateManager")),
		localAccessOnly:    lua.Truthy(tbl.RawGet("WithLocalAccessOnly")),
		loopbackAccessOnly: lua.Truthy(tbl.RawGet("WithLoopbackAccessOnly")),
	}
}

func (app *webApp) addRoute(routes map[routeKey]handlerSpec, st *lua.State, method, path string, spec handlerSpec) {
	switch method {
	case "GET", "POST":
		routes[routeKey{method: method, path: path}] = spec
	case "ALL":
		// Currently All covers GET and POST.
		app.addRoute(routes, st, "GET", path, spec)
		app.addRoute(routes, st, "POST", path, spec)
	default:
		st.RaiseError("unsupported HTTP method '%s'", method)
	}
}

func (app *webApp) lookup(srv *webServer, method, path string) (handlerSpec, bool) {
	if srv != nil {
		if h, ok := srv.routes[routeKey{method: method, path: path}]; ok {
			return h, true
		}
	}
	if h, ok := app.routes[routeKey{method: method, path: path}]; ok {
		return h, true
	}
	return handlerSpec{}, false
}

func (app *webApp) setCertFiles(st *lua.State, args []lua.Value) []lua.Value {
	srv := serverFrom(st, lua.Arg(args, 0))
	if srv.listener != nil {
		st.RaiseError("SetCertFiles must be called before Listen")
	}
	certFile := resolveUnder(app.rootPath, lua.StringArg(st, args, 1))
	keyFile := resolveUnder(app.rootPath, lua.StringArg(st, args, 2))
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		st.RaiseError("SetCertFiles failed: %v", err)
	}
	srv.certFile = certFile
	srv.keyFile = keyFile
	srv.cert = &cert
	return []lua.Value{true}
}

func (app *webApp) allowInsecureConnection(st *lua.State, args []lua.Value) []lua.Value {
	srv := serverFrom(st, lua.Arg(args, 0))
	if srv.listener != nil {
		st.RaiseError("AllowInsecureConnection must be called before Listen")
	}
	srv.allowInsecure = lua.Truthy(lua.Arg(args, 1))
	return []lua.Value{true}
}

func (app *webApp) listen(st *lua.State, args []lua.Value) []lua.Value {
	srv := serverFrom(st, lua.Arg(args, 0))
	if srv.closed {
		st.RaiseError("server is closed")
	}
	if srv.listener != nil {
		st.RaiseError("server is already listening")
	}

	port := 0
	ipv6 := false
	host := ""
	switch v := lua.Arg(args, 1).(type) {
	case int64, float64:
		n, ok := lua.NumberToInteger(v)
		if !ok || n < 0 || n > 65535 {
			st.RaiseError("bad argument #1 to 'Listen' (invalid port)")
		}
		port = int(n)
	case *lua.Table:
		n, ok := lua.NumberToInteger(v.RawGet("Port"))
		if !ok || n < 0 || n > 65535 {
			st.RaiseError("bad argument #1 to 'Listen' (invalid Port)")
		}
		port = int(n)
		ipv6 = lua.Truthy(v.RawGet("IPv6"))
		for _, key := range []string{"Host", "IP", "Address"} {
			hv := v.RawGet(key)
			if hv == nil {
				continue
			}
			s, ok := hv.(string)
			if !ok {
				st.RaiseError("bad argument #1 to 'Listen' (%s must be a string)", key)
			}
			if s != "" {
				host = s
				break
			}
		}
	default:
		st.RaiseError("bad argument #1 to 'Listen' (port number or table expected, got %s)", st.TypeNameOf(lua.Arg(args, 1)))
	}

	var cb lua.Value
	if v := lua.Arg(args, 2); v != nil {
		if !lua.IsFunction(v) {
			st.RaiseError("bad argument #2 to 'Listen' (function expected, got %s)", st.TypeNameOf(v))
		}
		cb = v
	}

	var network, addr string
	if host != "" {
		ip := net.ParseIP(host)
		if ip == nil {
			st.RaiseError("Listen failed: invalid Host/IP '%s'", host)
		}
		if ip.To4() != nil {
			network = "tcp4"
		} else {
			network = "tcp6"
		}
		addr = net.JoinHostPort(host, fmt.Sprintf("%d", port))
	} else if ipv6 {
		// IPv6=true listens on [::] and also accepts IPv4 clients (dual-stack).
		network = "tcp"
		addr = net.JoinHostPort("::", fmt.Sprintf("%d", port))
	} else {
		network = "tcp4"
		addr = net.JoinHostPort("0.0.0.0", fmt.Sprintf("%d", port))
	}
	ln, err := net.Listen(network, addr)
	if err != nil {
		st.RaiseError("Listen failed: %v", err)
	}
	if srv.cert != nil {
		tlsCfg := &tls.Config{Certificates: []tls.Certificate{*srv.cert}}
		if srv.allowInsecure {
			// Insecure testing mode still serves HTTPS only; it permits legacy
			// TLS versions/ciphers and suppresses client cert-rejection log
			// noise. Plaintext HTTP is never accepted on a TLS listener.
			tlsCfg.MinVersion = tls.VersionTLS10
		}
		ln = tls.NewListener(ln, tlsCfg)
	}
	srv.listener = ln
	if cb != nil {
		srv.listenCallback = cb
		if u, ok := lua.Arg(args, 0).(*lua.Userdata); ok {
			u.UserValues = append(u.UserValues, cb)
		}
	}
	return []lua.Value{true}
}

func (app *webApp) closeServer(st *lua.State, args []lua.Value) []lua.Value {
	srv := serverFrom(st, lua.Arg(args, 0))
	if srv.httpServer != nil {
		_ = srv.httpServer.Close()
	}
	if srv.listener != nil {
		_ = srv.listener.Close()
	}
	srv.closed = true
	return []lua.Value{true}
}

func (app *webApp) run(st *lua.State, args []lua.Value) []lua.Value {
	if app.running {
		st.RaiseError("WebApp.Run is already running")
	}

	var servers []*webServer
	switch v := lua.Arg(args, 0).(type) {
	case *lua.Userdata:
		servers = append(servers, serverFrom(st, v))
	case *lua.Table:
		n := v.Len()
		for i := int64(1); i <= n; i++ {
			servers = append(servers, serverFrom(st, v.RawGet(i)))
		}
	default:
		st.RaiseError("bad argument #1 to 'Run' (table of WebApp.Server expected, got %s)", st.TypeNameOf(lua.Arg(args, 0)))
	}
	if len(servers) == 0 {
		st.RaiseError("WebApp.Run: no servers")
	}
	for _, srv := range servers {
		if srv.closed || srv.listener == nil {
			st.RaiseError("WebApp.Run: server is not listening")
		}
	}

	app.cachedLoadScript = true
	app.developmentMode = false
	app.printRequestLog = false
	if app.table != nil {
		if v := app.table.RawGet("CachedLoadScript"); v != nil {
			app.cachedLoadScript = lua.Truthy(v)
		}
		if v := app.table.RawGet("DevelopmentMode"); v != nil {
			app.developmentMode = lua.Truthy(v)
		}
		if v := app.table.RawGet("PrintRequestLog"); v != nil {
			app.printRequestLog = lua.Truthy(v)
		}
	}

	jobs := make(chan webJob, 64)
	stopCh := make(chan struct{})
	errCh := make(chan error, len(servers))
	var wg sync.WaitGroup
	var handlers sync.WaitGroup

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, processSignals()...)
	defer signal.Stop(sigCh)

	for _, srv := range servers {
		srv := srv
		srv.httpServer = &http.Server{
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				lw := &logResponseWriter{ResponseWriter: w}
				job := webJob{srv: srv, w: lw, r: r, arrived: time.Now(), done: make(chan struct{})}
				select {
				case jobs <- job:
				case <-stopCh:
					app.serveErrorPage(lw, http.StatusServiceUnavailable, "server stopping\n")
					return
				}
				select {
				case <-job.done:
				case <-stopCh:
				}
			}),
		}
		if srv.allowInsecure {
			srv.httpServer.ErrorLog = log.New(tlsErrorFilter{next: os.Stderr}, "", log.LstdFlags)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := srv.httpServer.Serve(srv.listener); err != nil && err != http.ErrServerClosed {
				select {
				case errCh <- err:
				default:
				}
			}
		}()
	}

	app.running = true
	defer func() { app.running = false }()

	stopAll := func() {
		close(stopCh)
		for _, srv := range servers {
			if srv.httpServer != nil {
				_ = srv.httpServer.Close()
			}
		}
		wg.Wait()
		done := make(chan struct{})
		go func() {
			handlers.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}

	for _, srv := range servers {
		if srv.listenCallback != nil {
			if _, err := st.PCall(srv.listenCallback, []lua.Value{nil}); err != nil {
				stopAll()
				st.RaiseError("WebApp.Run listen callback failed: %v", err)
				return nil
			}
		}
	}

	for {
		select {
		case job := <-jobs:
			handlers.Add(1)
			go func(job webJob) {
				defer handlers.Done()
				app.handleJob(job)
				close(job.done)
			}(job)
		case <-sigCh:
			stopAll()
			return []lua.Value{true}
		case err := <-errCh:
			stopAll()
			st.RaiseError("WebApp.Run failed: %v", err)
			return nil
		}
	}
}

func (spec handlerSpec) allowRequest(r *http.Request) bool {
	if spec.localAccessOnly && !isLocalHostHeader(r.Host) {
		return false
	}
	if spec.loopbackAccessOnly && !isLocalRemoteAddr(r.RemoteAddr) {
		return false
	}
	return true
}

func hostWithoutPort(hostport string) string {
	host := strings.TrimSpace(hostport)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	host = strings.TrimSuffix(host, ".")
	return strings.ToLower(host)
}

func isLocalHostHeader(hostport string) bool {
	host := hostWithoutPort(hostport)
	if host == "" {
		return false
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

func isLocalRemoteAddr(remote string) bool {
	host := hostWithoutPort(remote)
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		// 100.64.0.0/10 (carrier-grade NAT) is commonly used on local/private
		// container networks.
		return v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127
	}
	return false
}

// tlsErrorFilter drops the noisy server-side log produced when a TLS client
// rejects a self-signed certificate during testing.
type tlsErrorFilter struct {
	next io.Writer
}

func (f tlsErrorFilter) Write(p []byte) (int, error) {
	msg := string(p)
	if strings.Contains(msg, "TLS handshake error") &&
		(strings.Contains(msg, "unknown certificate") ||
			strings.Contains(msg, "bad certificate") ||
			strings.Contains(msg, "certificate unknown")) {
		return len(p), nil
	}
	return f.next.Write(p)
}

func (app *webApp) serveError(w http.ResponseWriter, code int, fallback string, err error) {
	if app.developmentMode && err != nil {
		title := http.StatusText(code)
		if title == "" {
			title = "Error"
		}
		msg := lua.FormatError(err)
		page := `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>` + fmt.Sprintf("%d %s", code, html.EscapeString(title)) + `</title>
<link rel="stylesheet" href="/__openlua/error.css">
</head>
<body>
<main class="card dev-card">
  <div class="code">` + fmt.Sprintf("%d", code) + `</div>
  <h1>` + html.EscapeString(title) + `</h1>
  <p>开发模式错误详情</p>
  <pre class="dev-error">` + html.EscapeString(msg) + `</pre>
  <a href="/">返回首页</a>
  <p class="server">OpenLua Server · Development Mode</p>
</main>
</body>
</html>
`
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, page)
		return
	}
	app.serveErrorPage(w, code, fallback)
}

func (app *webApp) errorPage(code int) ([]byte, bool) {
	path := filepath.Join(app.serverPath, fmt.Sprintf("%d.html", code))
	if data, err := os.ReadFile(path); err == nil {
		return data, true
	}
	return native.ErrorPage(code)
}

func (app *webApp) serveEmbeddedResource(w http.ResponseWriter, name string) {
	if name == "" || strings.Contains(name, "..") || strings.HasPrefix(name, "/") {
		app.serveErrorPage(w, http.StatusNotFound, "404 page not found\n")
		return
	}
	data, err := native.Files.ReadFile(name)
	if err != nil {
		app.serveErrorPage(w, http.StatusNotFound, "404 page not found\n")
		return
	}
	ctype := "application/octet-stream"
	switch filepath.Ext(name) {
	case ".css":
		ctype = "text/css; charset=utf-8"
	case ".html":
		ctype = "text/html; charset=utf-8"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (app *webApp) serveErrorPage(w http.ResponseWriter, code int, fallback string) {
	if data, ok := app.errorPage(code); ok {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(code)
		_, _ = w.Write(data)
		return
	}
	http.Error(w, fallback, code)
}

func (app *webApp) handleJob(job webJob) {
	lw, _ := job.w.(*logResponseWriter)
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "lua web handler panic: %v\n", r)
			app.serveError(job.w, http.StatusInternalServerError, "Internal Server Error\n", fmt.Errorf("panic: %v", r))
		}
		if lw != nil && app.printRequestLog {
			app.logRequest(job.r, lw, time.Since(job.arrived))
		}
	}()
	if strings.HasPrefix(job.r.URL.Path, "/__openlua/") {
		app.serveEmbeddedResource(job.w, strings.TrimPrefix(job.r.URL.Path, "/__openlua/"))
		return
	}
	spec, ok := app.lookup(job.srv, job.r.Method, job.r.URL.Path)
	if !ok {
		app.serveErrorPage(job.w, http.StatusNotFound, "404 page not found\n")
		return
	}
	if !spec.allowRequest(job.r) {
		app.serveErrorPage(job.w, http.StatusForbidden, "403 Forbidden\n")
		return
	}
	app.users.handle(spec, job.w, job.r, job.arrived)
}

type logResponseWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *logResponseWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *logResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += n
	return n, err
}

func (app *webApp) logRequest(r *http.Request, w *logResponseWriter, elapsed time.Duration) {
	status := w.status
	if status == 0 {
		status = http.StatusOK
	}
	remote := r.RemoteAddr
	if host, _, err := net.SplitHostPort(remote); err == nil {
		remote = host
	}
	fmt.Fprintf(os.Stderr, "%s [web] %s %s %d %dB %.2fms remote=%s\n",
		time.Now().Format("2006-01-02 15:04:05"),
		r.Method,
		r.URL.RequestURI(),
		status,
		w.bytes,
		float64(elapsed)/float64(time.Millisecond),
		remote,
	)
}

func (app *webApp) writeResponse(w http.ResponseWriter, res *webResponse) {
	if res.status == 0 {
		res.status = http.StatusOK
	}
	for k, values := range res.headers {
		for _, v := range values {
			w.Header().Add(k, v)
		}
	}
	responseBody := res.body.String()
	if responseBody == "" && res.status >= 400 && res.status <= 599 && w.Header().Get("Content-Type") == "" {
		if data, ok := app.errorPage(res.status); ok {
			responseBody = string(data)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("X-Content-Type-Options", "nosniff")
		}
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	w.WriteHeader(res.status)
	if responseBody != "" {
		_, _ = io.WriteString(w, responseBody)
	}
}

func requestFrom(st *lua.State, v lua.Value) *webRequest {
	if u, ok := v.(*lua.Userdata); ok {
		if req, ok := u.Data.(*webRequest); ok {
			return req
		}
	}
	st.RaiseError("bad argument (WebApp.Request expected, got %s)", st.TypeNameOf(v))
	return nil
}

func responseFrom(st *lua.State, v lua.Value) *webResponse {
	if u, ok := v.(*lua.Userdata); ok {
		if res, ok := u.Data.(*webResponse); ok {
			return res
		}
	}
	st.RaiseError("bad argument (WebApp.Response expected, got %s)", st.TypeNameOf(v))
	return nil
}

func requestMethod(st *lua.State, args []lua.Value) []lua.Value {
	req := requestFrom(st, lua.Arg(args, 0))
	return []lua.Value{req.r.Method}
}

func requestPath(st *lua.State, args []lua.Value) []lua.Value {
	req := requestFrom(st, lua.Arg(args, 0))
	return []lua.Value{req.r.URL.Path}
}

func requestQuery(st *lua.State, args []lua.Value) []lua.Value {
	req := requestFrom(st, lua.Arg(args, 0))
	q := req.r.URL.Query()
	if name, ok := lua.Arg(args, 1).(string); ok {
		if !q.Has(name) {
			return []lua.Value{nil}
		}
		return []lua.Value{q.Get(name)}
	}
	t := lua.NewTable()
	for k, vs := range q {
		if len(vs) > 0 {
			t.RawSet(k, vs[0])
		}
	}
	return []lua.Value{t}
}

func requestHeader(st *lua.State, args []lua.Value) []lua.Value {
	req := requestFrom(st, lua.Arg(args, 0))
	name := lua.StringArg(st, args, 1)
	vs := req.r.Header.Values(name)
	if len(vs) == 0 {
		return []lua.Value{nil}
	}
	return []lua.Value{vs[0]}
}

func requestBody(st *lua.State, args []lua.Value) []lua.Value {
	req := requestFrom(st, lua.Arg(args, 0))
	return []lua.Value{string(req.body)}
}

func requestIP(st *lua.State, args []lua.Value) []lua.Value {
	req := requestFrom(st, lua.Arg(args, 0))
	host, _, err := net.SplitHostPort(req.r.RemoteAddr)
	if err != nil {
		return []lua.Value{req.r.RemoteAddr}
	}
	return []lua.Value{host}
}

func requestRemoteAddressesList(req *webRequest) []string {
	if xff := req.r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				out = append(out, s)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	host, _, err := net.SplitHostPort(req.r.RemoteAddr)
	if err != nil {
		host = req.r.RemoteAddr
	}
	if host == "" {
		return nil
	}
	return []string{host}
}

func requestRemoteAddress(st *lua.State, args []lua.Value) []lua.Value {
	req := requestFrom(st, lua.Arg(args, 0))
	addresses := requestRemoteAddressesList(req)
	if len(addresses) == 0 {
		return []lua.Value{nil}
	}
	idx := 0
	if v := lua.Arg(args, 1); v != nil {
		n, ok := lua.NumberToInteger(v)
		if !ok || n < 0 {
			st.RaiseError("bad argument #1 to 'RemoteAddress' (non-negative integer expected)")
		}
		idx = int(n)
	}
	if idx >= len(addresses) {
		return []lua.Value{nil}
	}
	return []lua.Value{addresses[idx]}
}

func requestRemoteAddresses(st *lua.State, args []lua.Value) []lua.Value {
	req := requestFrom(st, lua.Arg(args, 0))
	addresses := requestRemoteAddressesList(req)
	tbl := lua.NewTable()
	for i, addr := range addresses {
		tbl.RawSet(int64(i+1), addr)
	}
	return []lua.Value{tbl}
}

func responseWrite(st *lua.State, args []lua.Value) []lua.Value {
	res := responseFrom(st, lua.Arg(args, 0))
	v := lua.Arg(args, 1)
	s, ok := lua.ConcatString(v)
	if !ok {
		st.RaiseError("bad argument #1 to 'Write' (string expected, got %s)", st.TypeNameOf(v))
	}
	res.body.WriteString(s)
	return nil
}

func setResponseStatus(st *lua.State, args []lua.Value, fname string) []lua.Value {
	res := responseFrom(st, lua.Arg(args, 0))
	code, ok := lua.NumberToInteger(lua.Arg(args, 1))
	if !ok {
		st.RaiseError("bad argument #1 to '%s' (number expected, got %s)", fname, st.TypeNameOf(lua.Arg(args, 1)))
	}
	if code < 100 || code > 599 {
		st.RaiseError("bad argument #1 to '%s' (invalid HTTP status code %d)", fname, code)
	}
	res.status = int(code)
	return nil
}

func responseCode(st *lua.State, args []lua.Value) []lua.Value {
	return setResponseStatus(st, args, "Code")
}

func responseStatus(st *lua.State, args []lua.Value) []lua.Value {
	return setResponseStatus(st, args, "Status")
}

func responseHeader(st *lua.State, args []lua.Value) []lua.Value {
	res := responseFrom(st, lua.Arg(args, 0))
	name := lua.StringArg(st, args, 1)
	value := lua.StringArg(st, args, 2)
	if res.headers == nil {
		res.headers = make(http.Header)
	}
	res.headers.Set(name, value)
	return nil
}
