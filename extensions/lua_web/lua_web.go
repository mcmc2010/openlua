package luaweb

import (
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"

	"openlua/lua"
)

// WebApp is a process-level singleton; in practice there is one Lua State per
// process, so one extension table is created per State as well.

type routeKey struct {
	method string
	path   string
}

type webApp struct {
	st            *lua.State
	routes        map[routeKey]lua.Value
	routesTbl     *lua.Table
	serverMeta    *lua.Table
	requestMeta   *lua.Table
	responseMeta  *lua.Table
	running       bool
	rootPath      string
	serverPath    string
	serverPathSet bool
}

type webServer struct {
	routes         map[routeKey]lua.Value
	routesTbl      *lua.Table
	certFile       string
	keyFile        string
	cert           *tls.Certificate
	listener       net.Listener
	httpServer     *http.Server
	listenCallback lua.Value
	closed         bool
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
	srv  *webServer
	w    http.ResponseWriter
	r    *http.Request
	done chan struct{}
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
	// Kept reachable from the WebApp table so the custom GC marker sees
	// handler closures registered globally.
	tbl.RawSet("__routes", app.routesTbl)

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
		st:         st,
		routes:     make(map[routeKey]lua.Value),
		routesTbl:  lua.NewTable(),
		rootPath:   root,
		serverPath: root,
	}
	app.serverMeta = lua.NewTable()
	app.serverMeta.RawSet("__name", "WebApp.Server")
	app.requestMeta = lua.NewTable()
	app.requestMeta.RawSet("__name", "WebApp.Request")
	app.responseMeta = lua.NewTable()
	app.responseMeta.RawSet("__name", "WebApp.Response")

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
	serverMethods.RawSet("Close", &lua.GoFunction{Name: "Close", Fn: app.closeServer})
	app.serverMeta.RawSet("__index", serverMethods)

	requestMethods := lua.NewTable()
	requestMethods.RawSet("Method", &lua.GoFunction{Name: "Method", Fn: requestMethod})
	requestMethods.RawSet("Path", &lua.GoFunction{Name: "Path", Fn: requestPath})
	requestMethods.RawSet("Query", &lua.GoFunction{Name: "Query", Fn: requestQuery})
	requestMethods.RawSet("Header", &lua.GoFunction{Name: "Header", Fn: requestHeader})
	requestMethods.RawSet("Body", &lua.GoFunction{Name: "Body", Fn: requestBody})
	requestMethods.RawSet("IP", &lua.GoFunction{Name: "IP", Fn: requestIP})
	app.requestMeta.RawSet("__index", requestMethods)

	responseMethods := lua.NewTable()
	responseMethods.RawSet("Write", &lua.GoFunction{Name: "Write", Fn: responseWrite})
	responseMethods.RawSet("Status", &lua.GoFunction{Name: "Status", Fn: responseStatus})
	responseMethods.RawSet("Header", &lua.GoFunction{Name: "Header", Fn: responseHeader})
	app.responseMeta.RawSet("__index", responseMethods)

	return app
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
		routes:    make(map[routeKey]lua.Value),
		routesTbl: lua.NewTable(),
	}
	ud := &lua.Userdata{
		Data:       srv,
		Meta:       app.serverMeta,
		UserValues: []lua.Value{srv.routesTbl},
	}
	return []lua.Value{ud}
}

func (app *webApp) addHandler(st *lua.State, args []lua.Value) []lua.Value {
	method := strings.ToUpper(lua.StringArg(st, args, 0))
	path := lua.StringArg(st, args, 1)
	handler := lua.Arg(args, 2)
	if !lua.IsFunction(handler) {
		st.RaiseError("bad argument #3 to 'AddHandler' (function expected, got %s)", st.TypeNameOf(handler))
	}
	app.addRoute(app.routes, app.routesTbl, st, method, path, handler)
	return nil
}

func (app *webApp) addServerRoute(st *lua.State, args []lua.Value, method string) []lua.Value {
	srv := serverFrom(st, lua.Arg(args, 0))
	if srv.closed {
		st.RaiseError("cannot add route to a closed server")
	}
	path := lua.StringArg(st, args, 1)
	handler := lua.Arg(args, 2)
	if !lua.IsFunction(handler) {
		st.RaiseError("bad argument #2 (function expected, got %s)", st.TypeNameOf(handler))
	}
	app.addRoute(srv.routes, srv.routesTbl, st, method, path, handler)
	return nil
}

func (app *webApp) addRoute(routes map[routeKey]lua.Value, tbl *lua.Table, st *lua.State, method, path string, handler lua.Value) {
	switch method {
	case "GET", "POST":
		k := routeKey{method: method, path: path}
		routes[k] = handler
		tbl.RawSet(method+"\x00"+path, handler)
	case "ALL":
		// Currently All covers GET and POST.
		app.addRoute(routes, tbl, st, "GET", path, handler)
		app.addRoute(routes, tbl, st, "POST", path, handler)
	default:
		st.RaiseError("unsupported HTTP method '%s'", method)
	}
}

func (app *webApp) lookup(srv *webServer, method, path string) lua.Value {
	if srv != nil {
		if h, ok := srv.routes[routeKey{method: method, path: path}]; ok {
			return h
		}
	}
	if h, ok := app.routes[routeKey{method: method, path: path}]; ok {
		return h
	}
	return nil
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
		ln = tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{*srv.cert}})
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

	jobs := make(chan webJob, 64)
	stopCh := make(chan struct{})
	errCh := make(chan error, len(servers))
	var wg sync.WaitGroup

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, processSignals()...)
	defer signal.Stop(sigCh)

	for _, srv := range servers {
		srv := srv
		srv.httpServer = &http.Server{
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				job := webJob{srv: srv, w: w, r: r, done: make(chan struct{})}
				select {
				case jobs <- job:
				case <-stopCh:
					http.Error(w, "server stopping", http.StatusServiceUnavailable)
					return
				}
				select {
				case <-job.done:
				case <-stopCh:
				}
			}),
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
			app.handleJob(st, job)
			close(job.done)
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

func (app *webApp) handleJob(st *lua.State, job webJob) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "lua web handler panic: %v\n", r)
			http.Error(job.w, "Internal Server Error", http.StatusInternalServerError)
		}
	}()

	body, err := io.ReadAll(job.r.Body)
	if err != nil {
		http.Error(job.w, "Bad Request", http.StatusBadRequest)
		return
	}
	req := &webRequest{r: job.r, body: body}
	res := &webResponse{status: http.StatusOK}
	reqUD := &lua.Userdata{Data: req, Meta: app.requestMeta}
	resUD := &lua.Userdata{Data: res, Meta: app.responseMeta}

	handler := app.lookup(job.srv, job.r.Method, job.r.URL.Path)
	if handler == nil {
		http.NotFound(job.w, job.r)
		return
	}

	if _, lerr := st.PCall(handler, []lua.Value{reqUD, resUD}); lerr != nil {
		fmt.Fprintf(os.Stderr, "lua web handler error: %v\n", lerr)
		http.Error(job.w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	if res.status == 0 {
		res.status = http.StatusOK
	}
	for k, values := range res.headers {
		for _, v := range values {
			job.w.Header().Add(k, v)
		}
	}
	if job.w.Header().Get("Content-Type") == "" {
		job.w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	job.w.WriteHeader(res.status)
	if res.body.Len() > 0 {
		_, _ = io.WriteString(job.w, res.body.String())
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

func responseStatus(st *lua.State, args []lua.Value) []lua.Value {
	res := responseFrom(st, lua.Arg(args, 0))
	code, ok := lua.NumberToInteger(lua.Arg(args, 1))
	if !ok {
		st.RaiseError("bad argument #1 to 'Status' (number expected, got %s)", st.TypeNameOf(lua.Arg(args, 1)))
	}
	res.status = int(code)
	return nil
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
