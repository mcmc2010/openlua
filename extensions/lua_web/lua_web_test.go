//go:build unix

package luaweb

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"openlua/lua"
)

func httpGet(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func writeHandler(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestWebAppRoutingAndRun(t *testing.T) {
	dir := t.TempDir()
	writeHandler(t, dir, "global.lua", `return function(context) context.res:Write("global") end`)
	writeHandler(t, dir, "same.lua", `local function msg() return "server" end
return function(context) context.res:Write(msg()) end`)
	writeHandler(t, dir, "all.lua", `return function(context) context.res:Write("all:" .. context.req:Method()) end`)
	writeHandler(t, dir, "post.lua", `return function(context) context.res:Write("post:" .. context.req:Body()) end`)
	writeHandler(t, dir, "query.lua", `return function(context) context.res:Write("q:" .. tostring(context.req:Query("name"))) end`)
	writeHandler(t, dir, "code.lua", `return function(context) context.res:Code(201); context.res:Write("created") end`)
	writeHandler(t, dir, "json.lua", `return function(context)
    context.res:Json({ code = 200, ok = true, items = { 1, 2, "x" }, nothing = context.Null })
end`)
	writeHandler(t, dir, "jsonstring.lua", `return function(context)
    context.res:JsonString([[{"code":200,"error":"bad request"}]])
end`)
	writeHandler(t, dir, "table.lua", `return { greet = function(context) context.res:Write("table") end }`)
	writeHandler(t, dir, "isolate.lua", `local n = 0
return function(context) n = n + 1; context.res:Write(tostring(n)) end`)
	writeHandler(t, dir, "remote.lua", `return function(context)
    local addrs = context.req:RemoteAddresses()
    context.res:Json({ ip = context.req:RemoteAddress(), count = #addrs, second = context.req:RemoteAddress(1) })
end`)
	writeHandler(t, dir, "usm.lua", `return function(context)
    context.res:Json({ usm = type(context.user_state_manager) })
end`)
	writeHandler(t, dir, "nousm.lua", `return function(context)
    context.res:Json({ usm = type(context.user_state_manager) })
end`)
	writeHandler(t, dir, "admin.lua", `return function(context)
    local m = context.user_state_manager
    local s = m:Stats()
    context.res:Json({ active = s.active, max_active = s.max_active, list = m:List() })
end`)
	writeHandler(t, dir, "slow.lua", `return function(context)
    local x = 0
    for i = 1, 2000000 do x = x + i end
    context.res:Write("slow")
end`)

	st := lua.NewState()
	st.OpenLibs()
	script := `
assert(type(WebApp.GetRootPath()) == "string" and #WebApp.GetRootPath() > 0)
WebApp.SetServerPath("/tmp")
assert(WebApp.GetServerPath() == "/tmp")
WebApp.SetRootPath(` + strconv.Quote(dir) + `)
listened = false
s = WebApp.Create()
WebApp.AddHandler("GET", "/global", "global.lua")
WebApp.AddHandler("GET", "/same", "global.lua")
s:Get("/same", "same.lua")
s:All("/all", "all.lua")
s:Post("/post", "post.lua")
s:Get("/query", "query.lua")
s:Get("/code", "code.lua")
s:Get("/json", "json.lua")
s:Get("/jsonstring", "jsonstring.lua")
s:Get("/table", { File = "table.lua", Func = "greet" })
s:Get("/isolate", "isolate.lua")
s:Get("/remote", "remote.lua")
s:Get("/usm", "usm.lua", { WithUserStateManager = true })
s:Get("/nousm", "nousm.lua")
s:Get("/admin", "admin.lua", { WithUserStateManager = true })
s:Get("/slow", "slow.lua")
s:Listen(0, function(err)
    assert(err == nil)
    listened = true
end)
`
	if err := st.DoString("=test", []byte(script)); err != nil {
		t.Fatal(err)
	}
	u := st.Globals().RawGet("s").(*lua.Userdata)
	srv := u.Data.(*webServer)
	_, port, err := net.SplitHostPort(srv.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	base := "http://127.0.0.1:" + port

	servers := lua.NewTable()
	servers.RawSet(int64(1), u)
	runFn := st.Globals().RawGet("WebApp").(*lua.Table).RawGet("Run")
	er := make(chan error, 1)
	go func() {
		_, err := st.PCall(runFn, []lua.Value{servers})
		er <- err
	}()

	// Wait until Run's server is accepting.
	var code int
	var body string
	for i := 0; i < 100; i++ {
		req, _ := http.NewRequest("GET", base+"/global", nil)
		client := &http.Client{Timeout: 200 * time.Millisecond}
		resp, err := client.Do(req)
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			code, body = resp.StatusCode, string(b)
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if code != 200 || body != "global" {
		t.Fatalf("GET /global = %d %q, want 200 global", code, body)
	}

	if code, body = httpGet(t, "GET", base+"/same", ""); code != 200 || body != "server" {
		t.Fatalf("GET /same = %d %q, want server priority", code, body)
	}
	if code, body = httpGet(t, "GET", base+"/all", ""); code != 200 || body != "all:GET" {
		t.Fatalf("GET /all = %d %q", code, body)
	}
	if code, body = httpGet(t, "POST", base+"/all", ""); code != 200 || body != "all:POST" {
		t.Fatalf("POST /all = %d %q", code, body)
	}
	if code, _ = httpGet(t, "PUT", base+"/all", ""); code != http.StatusNotFound {
		t.Fatalf("PUT /all = %d, want 404 (All is GET/POST only)", code)
	}
	if code, body = httpGet(t, "POST", base+"/post", "abc"); code != 200 || body != "post:abc" {
		t.Fatalf("POST /post = %d %q", code, body)
	}
	if code, body = httpGet(t, "GET", base+"/query?name=bob", ""); code != 200 || body != "q:bob" {
		t.Fatalf("GET /query = %d %q", code, body)
	}
	if code, body = httpGet(t, "GET", base+"/code", ""); code != 201 || body != "created" {
		t.Fatalf("GET /code = %d %q", code, body)
	}
	if code, body = httpGet(t, "GET", base+"/json", ""); code != 200 {
		t.Fatalf("GET /json = %d %q", code, body)
	}
	var jm map[string]any
	if err := json.Unmarshal([]byte(body), &jm); err != nil {
		t.Fatalf("GET /json invalid body %q: %v", body, err)
	}
	if jm["code"] != float64(200) || jm["ok"] != true {
		t.Fatalf("GET /json decoded %#v", jm)
	}
	if v, ok := jm["nothing"]; !ok || v != nil {
		t.Fatalf("GET /json nothing = %#v, present=%v; want null", v, ok)
	}
	if code, body = httpGet(t, "GET", base+"/jsonstring", ""); code != 200 || body != `{"code":200,"error":"bad request"}` {
		t.Fatalf("GET /jsonstring = %d %q", code, body)
	}
	if code, body = httpGet(t, "GET", base+"/table", ""); code != 200 || body != "table" {
		t.Fatalf("GET /table = %d %q", code, body)
	}
	// Each request gets a fresh User State, so its local counter starts at 1.
	for i := 0; i < 2; i++ {
		if code, body = httpGet(t, "GET", base+"/isolate", ""); code != 200 || body != "1" {
			t.Fatalf("GET /isolate #%d = %d %q, want 1", i+1, code, body)
		}
	}
	// RemoteAddress uses X-Forwarded-For when present; index 0 is the client.
	req, _ := http.NewRequest("GET", base+"/remote", nil)
	req.Header.Set("X-Forwarded-For", "1.2.3.4, 5.6.7.8")
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	rb, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var rm map[string]any
	if err := json.Unmarshal(rb, &rm); err != nil {
		t.Fatalf("GET /remote invalid body %q: %v", rb, err)
	}
	if rm["ip"] != "1.2.3.4" || rm["count"] != float64(2) || rm["second"] != "5.6.7.8" {
		t.Fatalf("GET /remote decoded %#v", rm)
	}
	// Only routes with WithUserStateManager=true get context.user_state_manager.
	var usmResp map[string]any
	_, body = httpGet(t, "GET", base+"/nousm", "")
	if err := json.Unmarshal([]byte(body), &usmResp); err != nil || usmResp["usm"] != "nil" {
		t.Fatalf("GET /nousm body=%q decoded=%#v err=%v", body, usmResp, err)
	}
	_, body = httpGet(t, "GET", base+"/usm", "")
	usmResp = nil
	if err := json.Unmarshal([]byte(body), &usmResp); err != nil || usmResp["usm"] != "userdata" {
		t.Fatalf("GET /usm body=%q decoded=%#v err=%v", body, usmResp, err)
	}
	// Concurrent requests: /slow and /admin should both be active states.
	type slowResult struct {
		code int
		body string
		err  error
	}
	slowCh := make(chan slowResult, 1)
	go func() {
		req, _ := http.NewRequest("GET", base+"/slow", nil)
		resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
		if err != nil {
			slowCh <- slowResult{err: err}
			return
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		slowCh <- slowResult{code: resp.StatusCode, body: string(b)}
	}()
	var admin map[string]any
	for i := 0; i < 400; i++ {
		code, body = httpGet(t, "GET", base+"/admin", "")
		admin = nil
		if code == 200 {
			_ = json.Unmarshal([]byte(body), &admin)
			if admin["active"] == float64(2) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if admin == nil || admin["active"] != float64(2) {
		t.Fatalf("admin stats did not see 2 active states: %#v", admin)
	}
	if list, ok := admin["list"].([]any); !ok || len(list) < 2 {
		t.Fatalf("admin list = %#v, want >= 2 states", admin["list"])
	}
	sr := <-slowCh
	if sr.err != nil || sr.code != 200 || sr.body != "slow" {
		t.Fatalf("slow request = %+v", sr)
	}

	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-er:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return after SIGINT")
	}
	if v, _ := st.Globals().RawGet("listened").(bool); !v {
		t.Fatal("Listen callback was not invoked")
	}
	if err := st.DoString("=test", []byte("s:Close()")); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
}

func TestListenAddressFamily(t *testing.T) {
	st := lua.NewState()
	st.OpenLibs()
	script := `
v4 = WebApp.Create()
v4:Listen({ Port = 0, Host = "127.0.0.1" })

v6 = WebApp.Create()
v6:Listen({ Port = 0, Host = "::1" })

def = WebApp.Create()
def:Listen(0)

ipv6 = WebApp.Create()
ipv6:Listen({ Port = 0, IPv6 = true })
`
	if err := st.DoString("=test", []byte(script)); err != nil {
		if strings.Contains(err.Error(), "Listen failed") {
			t.Skipf("IPv6 unavailable: %v", err)
		}
		t.Fatal(err)
	}
	get := func(name string) *net.TCPAddr {
		u := st.Globals().RawGet(name).(*lua.Userdata)
		srv := u.Data.(*webServer)
		return srv.listener.Addr().(*net.TCPAddr)
	}
	if ip := get("v4").IP; ip.To4() == nil || !ip.Equal(net.ParseIP("127.0.0.1")) {
		t.Fatalf("v4 Host bound %v, want 127.0.0.1", ip)
	}
	if ip := get("v6").IP; ip.To4() != nil || !ip.Equal(net.ParseIP("::1")) {
		t.Fatalf("v6 Host bound %v, want ::1", ip)
	}
	if ip := get("def").IP; ip.To4() == nil || !ip.Equal(net.ParseIP("0.0.0.0")) {
		t.Fatalf("default Listen bound %v, want 0.0.0.0", ip)
	}
	ipv6Addr := get("ipv6")
	if ip := ipv6Addr.IP; ip.To4() != nil || !ip.IsUnspecified() {
		t.Fatalf("IPv6=true bound %v, want ::", ip)
	}
	// IPv6=true is dual-stack: both IPv4 and IPv6 clients can connect.
	port := strconv.Itoa(ipv6Addr.Port)
	if c, err := net.DialTimeout("tcp4", net.JoinHostPort("127.0.0.1", port), time.Second); err != nil {
		t.Fatalf("IPv6=true did not accept IPv4: %v", err)
	} else {
		c.Close()
	}
	if c, err := net.DialTimeout("tcp6", net.JoinHostPort("::1", port), time.Second); err != nil {
		t.Fatalf("IPv6=true did not accept IPv6: %v", err)
	} else {
		c.Close()
	}
	if err := st.DoString("=test", []byte("v4:Close(); v6:Close(); def:Close(); ipv6:Close()")); err != nil {
		t.Fatal(err)
	}
}
