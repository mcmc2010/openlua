package luaweb

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"openlua/lua"
)

// UserStateInfo is a snapshot of one active request State.
type UserStateInfo struct {
	ID      uint64
	Method  string
	Path    string
	Handler string
	Status  string
	Started time.Time
	Elapsed time.Duration
}

// UserStateStats aggregates User State activity.
type UserStateStats struct {
	Active       int
	MaxActive    int
	TotalCreated uint64
	TotalClosed  uint64
}

// UserStateManager creates and destroys one short-lived Lua State per HTTP
// request.  Handler files are loaded into that State, so tables/closures and
// locals created while serving a request are released with it.
//
// Routing/server objects remain in the long-lived server State.
type UserStateManager struct {
	app *webApp

	mu           sync.Mutex
	nextID       uint64
	active       map[uint64]UserStateInfo
	totalCreated uint64
	totalClosed  uint64
	maxActive    int

	cacheMu sync.Mutex
	cache   map[string]*lua.FuncProto
}

func newUserStateManager(app *webApp) *UserStateManager {
	return &UserStateManager{
		app:    app,
		active: make(map[uint64]UserStateInfo),
		cache:  make(map[string]*lua.FuncProto),
	}
}

func (m *UserStateManager) handle(spec handlerSpec, w http.ResponseWriter, r *http.Request, arrived time.Time) {
	if arrived.IsZero() {
		arrived = time.Now()
	}
	id := m.register(r, spec)
	st := lua.NewState()
	st.OpenSafeLibs()
	defer func() {
		st.Close()
		m.unregister(id)
	}()

	body, err := io.ReadAll(r.Body)
	if err != nil {
		m.app.serveError(w, http.StatusBadRequest, "Bad Request\n", err)
		return
	}

	reqMeta := newRequestMeta()
	resMeta := newResponseMeta()
	req := &webRequest{r: r, body: body}
	res := &webResponse{status: http.StatusOK}
	reqUD := &lua.Userdata{Data: req, Meta: reqMeta}
	resUD := &lua.Userdata{Data: res, Meta: resMeta}
	ctx := lua.NewTable()
	ctx.RawSet("req", reqUD)
	ctx.RawSet("res", resUD)
	ctx.RawSet("Null", jsonNull)
	ctx.RawSet("Timestamp", &lua.GoFunction{Name: "Timestamp", Fn: func(st *lua.State, args []lua.Value) []lua.Value {
		return []lua.Value{time.Now().Unix()}
	}})
	ctx.RawSet("Latency", &lua.GoFunction{Name: "Latency", Fn: func(st *lua.State, args []lua.Value) []lua.Value {
		return []lua.Value{float64(time.Since(arrived)) / float64(time.Millisecond)}
	}})
	if spec.withUSM {
		ctx.RawSet("user_state_manager", newUSMUserdata(m))
	}

	proto, path, err := m.loadHandler(spec.file)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lua web handler load error: %v\n", err)
		m.app.serveError(w, http.StatusInternalServerError, "Internal Server Error\n", err)
		return
	}
	results, err := st.PCall(st.NewChunkClosure(proto), nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lua web handler load error (%s): %v\n", path, err)
		m.app.serveError(w, http.StatusInternalServerError, "Internal Server Error\n", err)
		return
	}
	handler, err := resolveHandler(st, results, spec.funcName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lua web handler error: %v\n", err)
		m.app.serveError(w, http.StatusInternalServerError, "Internal Server Error\n", err)
		return
	}
	if _, err := st.PCall(handler, []lua.Value{ctx}); err != nil {
		fmt.Fprintf(os.Stderr, "lua web handler error: %v\n", err)
		m.app.serveError(w, http.StatusInternalServerError, "Internal Server Error\n", err)
		return
	}
	m.app.writeResponse(w, res)
}

func (m *UserStateManager) register(r *http.Request, spec handlerSpec) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	id := m.nextID
	m.active[id] = UserStateInfo{
		ID:      id,
		Method:  r.Method,
		Path:    r.URL.Path,
		Handler: spec.file,
		Status:  "running",
		Started: time.Now(),
	}
	m.totalCreated++
	if len(m.active) > m.maxActive {
		m.maxActive = len(m.active)
	}
	return id
}

func (m *UserStateManager) unregister(id uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.active[id]; ok {
		delete(m.active, id)
		m.totalClosed++
	}
}

// Active returns the number of currently running User States.
func (m *UserStateManager) Active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.active)
}

// Stats returns a snapshot of manager counters.
func (m *UserStateManager) Stats() UserStateStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return UserStateStats{
		Active:       len(m.active),
		MaxActive:    m.maxActive,
		TotalCreated: m.totalCreated,
		TotalClosed:  m.totalClosed,
	}
}

// List returns snapshots of active User States ordered by ID.
func (m *UserStateManager) List() []UserStateInfo {
	m.mu.Lock()
	out := make([]UserStateInfo, 0, len(m.active))
	now := time.Now()
	for _, info := range m.active {
		info.Elapsed = now.Sub(info.Started)
		out = append(out, info)
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Get returns one active User State snapshot.
func (m *UserStateManager) Get(id uint64) (UserStateInfo, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	info, ok := m.active[id]
	if !ok {
		return UserStateInfo{}, false
	}
	info.Elapsed = time.Since(info.Started)
	return info, true
}

func (m *UserStateManager) loadHandler(file string) (*lua.FuncProto, string, error) {
	path := m.resolveHandlerPath(file)
	if m.app.cachedLoadScript {
		m.cacheMu.Lock()
		if proto, ok := m.cache[path]; ok {
			m.cacheMu.Unlock()
			return proto, path, nil
		}
		m.cacheMu.Unlock()
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, path, err
		}
		proto, err := lua.CompileChunk("@"+path, src)
		if err != nil {
			return nil, path, err
		}
		m.cacheMu.Lock()
		if existing, ok := m.cache[path]; ok {
			m.cacheMu.Unlock()
			return existing, path, nil
		}
		m.cache[path] = proto
		m.cacheMu.Unlock()
		return proto, path, nil
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, path, err
	}
	proto, err := lua.CompileChunk("@"+path, src)
	if err != nil {
		return nil, path, err
	}
	return proto, path, nil
}

func (m *UserStateManager) resolveHandlerPath(file string) string {
	if filepath.IsAbs(file) {
		return filepath.Clean(file)
	}
	rootCandidate := filepath.Clean(filepath.Join(m.app.rootPath, file))
	if _, err := os.Stat(rootCandidate); err == nil {
		return rootCandidate
	}
	webCandidate := filepath.Clean(filepath.Join(m.app.serverPath, file))
	if _, err := os.Stat(webCandidate); err == nil {
		return webCandidate
	}
	return rootCandidate
}

func resolveHandler(st *lua.State, results []lua.Value, funcName string) (lua.Value, error) {
	if len(results) > 0 && lua.IsFunction(results[0]) {
		return results[0], nil
	}
	name := funcName
	if name == "" {
		name = "handle"
	}
	if len(results) > 0 {
		if tbl, ok := results[0].(*lua.Table); ok {
			if fn := tbl.RawGet(name); lua.IsFunction(fn) {
				return fn, nil
			}
		}
	}
	if fn := st.Globals().RawGet(name); lua.IsFunction(fn) {
		return fn, nil
	}
	return nil, fmt.Errorf("handler function %q not found", name)
}

// --- Lua userdata wrapper for routes with WithUserStateManager = true ---

func newUSMUserdata(m *UserStateManager) *lua.Userdata {
	methods := lua.NewTable()
	methods.RawSet("Active", &lua.GoFunction{Name: "Active", Fn: func(st *lua.State, args []lua.Value) []lua.Value {
		usm := usmFrom(st, lua.Arg(args, 0))
		return []lua.Value{int64(usm.Active())}
	}})
	methods.RawSet("Stats", &lua.GoFunction{Name: "Stats", Fn: func(st *lua.State, args []lua.Value) []lua.Value {
		usm := usmFrom(st, lua.Arg(args, 0))
		s := usm.Stats()
		t := lua.NewTable()
		t.RawSet("active", int64(s.Active))
		t.RawSet("max_active", int64(s.MaxActive))
		t.RawSet("total_created", int64(s.TotalCreated))
		t.RawSet("total_closed", int64(s.TotalClosed))
		return []lua.Value{t}
	}})
	methods.RawSet("List", &lua.GoFunction{Name: "List", Fn: func(st *lua.State, args []lua.Value) []lua.Value {
		usm := usmFrom(st, lua.Arg(args, 0))
		list := usm.List()
		t := lua.NewTable()
		for i, info := range list {
			t.RawSet(int64(i+1), userStateInfoTable(info))
		}
		return []lua.Value{t}
	}})
	methods.RawSet("Get", &lua.GoFunction{Name: "Get", Fn: func(st *lua.State, args []lua.Value) []lua.Value {
		usm := usmFrom(st, lua.Arg(args, 0))
		n, ok := lua.NumberToInteger(lua.Arg(args, 1))
		if !ok || n <= 0 {
			return []lua.Value{nil}
		}
		info, ok := usm.Get(uint64(n))
		if !ok {
			return []lua.Value{nil}
		}
		return []lua.Value{userStateInfoTable(info)}
	}})
	meta := lua.NewTable()
	meta.RawSet("__name", "WebApp.UserStateManager")
	meta.RawSet("__index", methods)
	return &lua.Userdata{Data: m, Meta: meta}
}

func usmFrom(st *lua.State, v lua.Value) *UserStateManager {
	if u, ok := v.(*lua.Userdata); ok {
		if m, ok := u.Data.(*UserStateManager); ok {
			return m
		}
	}
	st.RaiseError("bad argument (WebApp.UserStateManager expected, got %s)", st.TypeNameOf(v))
	return nil
}

func userStateInfoTable(info UserStateInfo) *lua.Table {
	t := lua.NewTable()
	t.RawSet("id", int64(info.ID))
	t.RawSet("method", info.Method)
	t.RawSet("path", info.Path)
	t.RawSet("handler", info.Handler)
	t.RawSet("status", info.Status)
	t.RawSet("elapsed", info.Elapsed.Seconds())
	return t
}
