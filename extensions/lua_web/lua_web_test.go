//go:build unix

package luaweb

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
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
	writeHandler(t, dir, "boom.lua", `return function(context)
    error("boom-error")
end`)
	writeHandler(t, dir, "meta.lua", `return function(context)
    context.res:Json({ timestamp = context:Timestamp(), latency = context:Latency() })
end`)
	writeHandler(t, dir, "localonly.lua", `return function(context) context.res:Write("local-only") end`)
	writeHandler(t, dir, "loopback.lua", `return function(context) context.res:Write("loopback-only") end`)

	st := lua.NewState()
	st.OpenLibs()
	script := `
assert(type(WebApp.GetRootPath()) == "string" and #WebApp.GetRootPath() > 0)
WebApp.SetServerPath("/tmp")
assert(WebApp.GetServerPath() == "/tmp")
WebApp.SetRootPath(` + strconv.Quote(dir) + `)
WebApp.DevelopmentMode = true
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
s:Get("/boom", "boom.lua")
s:Get("/meta", "meta.lua")
s:Get("/localonly", "localonly.lua", { WithLocalAccessOnly = true })
s:Get("/loopback", "loopback.lua", { WithLoopbackAccessOnly = true })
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
	if code, body = httpGet(t, "GET", base+"/definitely-not-found", ""); code != http.StatusNotFound || !strings.Contains(body, "<!DOCTYPE html>") || !strings.Contains(body, "/__openlua/error.css") {
		t.Fatalf("GET missing = %d %q, want built-in HTML 404 with stylesheet", code, body)
	}
	if code, body = httpGet(t, "GET", base+"/__openlua/error.css", ""); code != 200 || !strings.Contains(body, "font-family") {
		t.Fatalf("GET builtin css = %d %q", code, body)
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
	now := time.Now().Unix()
	if code, body = httpGet(t, "GET", base+"/meta", ""); code != 200 {
		t.Fatalf("GET /meta = %d %q", code, body)
	}
	var meta map[string]float64
	if err := json.Unmarshal([]byte(body), &meta); err != nil {
		t.Fatalf("GET /meta invalid body %q: %v", body, err)
	}
	if ts := int64(meta["timestamp"]); ts < now-5 || ts > now+5 {
		t.Fatalf("GET /meta timestamp = %v, want near %d", meta["timestamp"], now)
	}
	if meta["latency"] < 0 {
		t.Fatalf("GET /meta latency = %v, want >= 0", meta["latency"])
	}
	// Local-only routes require a local Host header.
	if code, body = httpGet(t, "GET", base+"/localonly", ""); code != 200 || body != "local-only" {
		t.Fatalf("GET /localonly = %d %q, want 200", code, body)
	}
	localReq, _ := http.NewRequest("GET", base+"/localonly", nil)
	localReq.Host = "example.com"
	localResp, err := (&http.Client{Timeout: 2 * time.Second}).Do(localReq)
	if err != nil {
		t.Fatal(err)
	}
	localResp.Body.Close()
	if localResp.StatusCode != http.StatusForbidden {
		t.Fatalf("GET /localonly with Host example.com = %d, want 403", localResp.StatusCode)
	}
	// Loopback/private routes check the direct peer, not X-Forwarded-For.
	lbReq, _ := http.NewRequest("GET", base+"/loopback", nil)
	lbReq.Header.Set("X-Forwarded-For", "8.8.8.8")
	lbResp, err := (&http.Client{Timeout: 2 * time.Second}).Do(lbReq)
	if err != nil {
		t.Fatal(err)
	}
	lb, _ := io.ReadAll(lbResp.Body)
	lbResp.Body.Close()
	if lbResp.StatusCode != 200 || string(lb) != "loopback-only" {
		t.Fatalf("GET /loopback = %d %q, want 200 ignoring spoofed XFF", lbResp.StatusCode, lb)
	}
	if code, body = httpGet(t, "GET", base+"/boom", ""); code != 500 || !strings.Contains(body, "boom-error") || !strings.Contains(body, "dev-error") || !strings.Contains(body, "/__openlua/error.css") {
		t.Fatalf("GET /boom = %d %q, want 500 HTML with error detail and CSS", code, body)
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

func TestCachedLoadScript(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "handler.lua")
	if err := os.WriteFile(file, []byte(`return function(context) context.res:Write("v1") end`), 0644); err != nil {
		t.Fatal(err)
	}
	st := lua.NewState()
	app := newWebApp(st)
	app.rootPath = dir
	app.serverPath = dir

	// Default: cached (compiled once per path), development mode off.
	if !app.cachedLoadScript {
		t.Fatal("default cachedLoadScript should be true")
	}
	if app.developmentMode {
		t.Fatal("default developmentMode should be false")
	}
	p1, _, err := app.users.loadHandler("handler.lua")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`return function(context) context.res:Write("v2") end`), 0644); err != nil {
		t.Fatal(err)
	}
	p2, _, err := app.users.loadHandler("handler.lua")
	if err != nil {
		t.Fatal(err)
	}
	if p1 != p2 {
		t.Fatal("cached mode should reuse compiled handler")
	}

	// Disabled: reload and recompile every request.
	app.cachedLoadScript = false
	p3, _, err := app.users.loadHandler("handler.lua")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`return function(context) context.res:Write("v3") end`), 0644); err != nil {
		t.Fatal(err)
	}
	p4, _, err := app.users.loadHandler("handler.lua")
	if err != nil {
		t.Fatal(err)
	}
	if p3 == p4 {
		t.Fatal("uncached mode should recompile handler")
	}
}

func TestAccessRestrictions(t *testing.T) {
	for _, host := range []string{
		"localhost", "localhost:8443", "foo.localhost", "127.0.0.1:8080",
		"[::1]:8443", "[::1]", "127.1.2.3",
	} {
		if !isLocalHostHeader(host) {
			t.Errorf("host %q should be allowed as local", host)
		}
	}
	for _, host := range []string{
		"", "example.com", "192.168.1.10:8443", "8.8.8.8", "localhost.example.com",
	} {
		if isLocalHostHeader(host) {
			t.Errorf("host %q should not be allowed as local", host)
		}
	}
	for _, remote := range []string{
		"127.0.0.1:1234", "[::1]:1234", "192.168.1.10:1234", "10.0.0.5:1234",
		"172.16.4.2:1234", "100.64.1.2:1234", "[fd00::1]:1234", "[fe80::1]:1234",
	} {
		if !isLocalRemoteAddr(remote) {
			t.Errorf("remote %q should be allowed as local/loopback", remote)
		}
	}
	for _, remote := range []string{
		"", "8.8.8.8:1234", "1.1.1.1:443", "[2001:4860:4860::8888]:443", "not-an-ip",
	} {
		if isLocalRemoteAddr(remote) {
			t.Errorf("remote %q should not be allowed", remote)
		}
	}
	req, _ := http.NewRequest("GET", "http://localhost/", nil)
	if !(handlerSpec{}).allowRequest(req) {
		t.Fatal("default route should allow all requests")
	}
	req.RemoteAddr = "8.8.8.8:1234"
	req.Host = "example.com"
	if (handlerSpec{localAccessOnly: true}).allowRequest(req) {
		t.Fatal("local-only route should reject non-local Host")
	}
	if (handlerSpec{loopbackAccessOnly: true}).allowRequest(req) {
		t.Fatal("loopback-only route should reject public remote address")
	}
}

func writeSelfSignedCert(t *testing.T, dir string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(filepath.Join(dir, "cert.pem"), certPEM, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "key.pem"), keyPEM, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestAllowInsecureConnection(t *testing.T) {
	dir := t.TempDir()
	writeHandler(t, dir, "hello.lua", `return function(context) context.res:Write("Hello World!") end`)
	writeSelfSignedCert(t, dir)

	st := lua.NewState()
	st.OpenLibs()
	script := `
WebApp.SetRootPath(` + strconv.Quote(dir) + `)
s = WebApp.Create()
s:Get("/hello", "hello.lua")
s:SetCertFiles("cert.pem", "key.pem")
s:AllowInsecureConnection(true)
s:Listen({ Port = 0, Host = "127.0.0.1" })
local ok, err = pcall(function() s:AllowInsecureConnection(false) end)
assert(not ok and string.find(err, "before Listen"), tostring(err))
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
	servers := lua.NewTable()
	servers.RawSet(int64(1), u)
	runFn := st.Globals().RawGet("WebApp").(*lua.Table).RawGet("Run")
	er := make(chan error, 1)
	go func() {
		_, err := st.PCall(runFn, []lua.Value{servers})
		er <- err
	}()

	base := "127.0.0.1:" + port
	tlsClient := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	resp, err := tlsClient.Get("https://" + base + "/hello")
	if err != nil {
		t.Fatalf("HTTPS with insecure test client: %v", err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(b) != "Hello World!" {
		t.Fatalf("HTTPS over insecure listener = %d %q", resp.StatusCode, b)
	}
	// Even with AllowInsecureConnection, a TLS listener must reject plaintext HTTP.
	plainClient := &http.Client{Timeout: 500 * time.Millisecond}
	if resp, err := plainClient.Get("http://" + base + "/hello"); err == nil {
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Fatalf("plaintext HTTP on TLS port returned 200, must not be accessible")
		}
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
	st.Close()
}

func TestPrintRequestLog(t *testing.T) {
	dir := t.TempDir()
	writeHandler(t, dir, "hello.lua", `return function(context) context.res:Write("Hello") end`)

	st := lua.NewState()
	st.OpenLibs()
	script := `
WebApp.SetRootPath(` + strconv.Quote(dir) + `)
WebApp.PrintRequestLog = true
s = WebApp.Create()
s:Get("/hello", "hello.lua")
s:Listen({ Port = 0, Host = "127.0.0.1" })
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

	oldStderr := os.Stderr
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = pw
	restored := false
	restoreStderr := func() string {
		if restored {
			return ""
		}
		restored = true
		pw.Close()
		os.Stderr = oldStderr
		b, _ := io.ReadAll(pr)
		pr.Close()
		return string(b)
	}
	defer func() {
		if !restored {
			restoreStderr()
		}
	}()

	servers := lua.NewTable()
	servers.RawSet(int64(1), u)
	runFn := st.Globals().RawGet("WebApp").(*lua.Table).RawGet("Run")
	er := make(chan error, 1)
	go func() {
		_, err := st.PCall(runFn, []lua.Value{servers})
		er <- err
	}()

	base := "http://127.0.0.1:" + port
	var code int
	for i := 0; i < 100; i++ {
		req, _ := http.NewRequest("GET", base+"/hello", nil)
		resp, err := (&http.Client{Timeout: 200 * time.Millisecond}).Do(req)
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			code = resp.StatusCode
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if code != 200 {
		t.Fatalf("GET /hello = %d, want 200", code)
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
	logs := restoreStderr()
	if !strings.Contains(logs, "GET /hello") || !strings.Contains(logs, " 200 ") ||
		!strings.Contains(logs, "remote=127.0.0.1") {
		t.Fatalf("request log = %q, want method/path/status/remote", logs)
	}
	st.Close()
}
