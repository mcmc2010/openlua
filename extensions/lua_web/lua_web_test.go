//go:build unix

package luaweb

import (
	"io"
	"net"
	"net/http"
	"os"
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

func TestWebAppRoutingAndRun(t *testing.T) {
	st := lua.NewState()
	st.OpenLibs()
	script := `
assert(type(WebApp.GetRootPath()) == "string" and #WebApp.GetRootPath() > 0)
WebApp.SetServerPath("/tmp")
assert(WebApp.GetServerPath() == "/tmp")
listened = false
s = WebApp.Create()
WebApp.AddHandler("GET", "/global", function(req, res) res:Write("global") end)
WebApp.AddHandler("GET", "/same", function(req, res) res:Write("global") end)
s:Get("/same", function(req, res) res:Write("server") end)
s:All("/all", function(req, res) res:Write("all:" .. req:Method()) end)
s:Post("/post", function(req, res) res:Write("post:" .. req:Body()) end)
s:Get("/query", function(req, res) res:Write("q:" .. tostring(req:Query("name"))) end)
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
v4:Get("/", function(req, res) res:Write("v4") end)
v4:Listen({ Port = 0, Host = "127.0.0.1" })

v6 = WebApp.Create()
v6:Get("/", function(req, res) res:Write("v6") end)
v6:Listen({ Port = 0, Host = "::1" })

def = WebApp.Create()
def:Get("/", function(req, res) res:Write("def") end)
def:Listen(0)

ipv6 = WebApp.Create()
ipv6:Get("/", function(req, res) res:Write("ipv6") end)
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
