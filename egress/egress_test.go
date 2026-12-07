package egress

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// F-EGR-01 E3.
func TestCheckPattern(t *testing.T) {
	for _, p := range []string{"api.example.com", "API.Example.com.", "*.supabase.co", "host.example.com:8443", "1.2.3.4", "[2001:db8::1]:8443", "2001:db8::1", "*.com", "*", "*:8443"} {
		if err := CheckPattern(p); err != nil {
			t.Errorf("%q: %v", p, err)
		}
	}
	for _, p := range []string{"", "localhost", "*.1.2.3.4", "a..b", "-a.com", "a.com:0", "a.com:x", "a.com:70000", "http://a.com", "a.com/x", "a_b.com", "*a.com", "[2001:db8::1]:", "**", "*:0"} {
		if err := CheckPattern(p); err == nil {
			t.Errorf("%q: no error", p)
		}
	}
}

// F-EGR-02 4. R-EGR-03.
func TestMatch(t *testing.T) {
	for _, c := range []struct {
		pattern, host string
		port          int
		want          bool
	}{
		{"api.example.com", "api.example.com", 443, true},
		{"api.example.com", "api.example.com", 80, true},
		{"api.example.com", "api.example.com", 8443, false},
		{"API.example.com.", "api.example.com", 443, true},
		{"api.example.com", "x.api.example.com", 443, false},
		{"*.supabase.co", "abc.supabase.co", 443, true},
		{"*.supabase.co", "a.b.supabase.co", 443, true},
		{"*.supabase.co", "supabase.co", 443, false},
		{"*.supabase.co", "evilsupabase.co", 443, false},
		{"host.example.com:8443", "host.example.com", 8443, true},
		{"host.example.com:8443", "host.example.com", 443, false},
		{"[2001:db8::1]:8443", "2001:db8::1", 8443, true},
		{"2001:db8::1", "2001:db8::1", 443, true},
		{"*", "api.example.com", 443, true},
		{"*", "1.2.3.4", 80, true},
		{"*", "api.example.com", 8443, false},
		{"*:8443", "api.example.com", 8443, true},
		{"*:8443", "api.example.com", 443, false},
	} {
		if got := Match(c.pattern, c.host, c.port); got != c.want {
			t.Errorf("Match(%q, %q, %d) = %v", c.pattern, c.host, c.port, got)
		}
	}
}

// R-EGR-02.
func TestPrivate(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0", "::1", "fd00::1", "fe80::1", "::ffff:10.0.0.1", "64:ff9b::a9fe:a9fe", "224.0.0.1", "255.255.255.255", "198.18.0.1"} {
		if !Private(netip.MustParseAddr(s)) {
			t.Errorf("%s is not private", s)
		}
	}
	for _, s := range []string{"1.1.1.1", "93.184.216.34", "2606:4700::1111", "::ffff:1.1.1.1", "64:ff9b::101:101"} {
		if Private(netip.MustParseAddr(s)) {
			t.Errorf("%s is private", s)
		}
	}
}

type fakeResolver map[string][]netip.Addr

func (f fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if a, ok := f[host]; ok {
		return a, nil
	}
	return nil, errors.New("no such host")
}

// F-EGR-02 E9.
func TestDialRefusesPrivate(t *testing.T) {
	d := &Dialer{Resolver: fakeResolver{
		"meta.example.com":  {netip.MustParseAddr("169.254.169.254")},
		"mixed.example.com": {netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("10.0.0.1")},
	}}
	for _, h := range []string{"meta.example.com", "mixed.example.com", "127.0.0.1", "::1"} {
		if _, err := d.Dial(t.Context(), h, 443); !errors.Is(err, ErrPrivate) {
			t.Errorf("%s: %v, want ErrPrivate", h, err)
		}
	}
}

// harness runs a proxy over a TCP listener, with every allowed host
// dialed to target.
type harness struct {
	addr  string
	mu    sync.Mutex
	conns []Conn
	asked []string
}

func newHarness(t *testing.T, target string, decide func(host string, port int) Decision) *harness {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{addr: ln.Addr().String()}
	p := &Proxy{
		Decide: func(_ context.Context, host string, port int) Decision {
			h.mu.Lock()
			h.asked = append(h.asked, host+":"+strconv.Itoa(port))
			h.mu.Unlock()
			return decide(host, port)
		},
		Dial: func(ctx context.Context, host string, _ int) (net.Conn, error) {
			if host == "private.example.com" {
				return nil, ErrPrivate
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp", target)
		},
		Done: func(c Conn) {
			h.mu.Lock()
			h.conns = append(h.conns, c)
			h.mu.Unlock()
		},
	}
	stop := p.Serve(t.Context(), ln)
	t.Cleanup(stop)
	return h
}

func (h *harness) client() *http.Client {
	u := &url.URL{Scheme: "http", Host: h.addr}
	return &http.Client{Transport: &http.Transport{
		Proxy:           http.ProxyURL(u),
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}}
}

func (h *harness) hosts() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.asked...)
}

func (h *harness) ended() []Conn {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Conn(nil), h.conns...)
}

func allow(string, int) Decision { return Decision{Verdict: Listed} }

// F-EGR-02 6.
func TestProxyConnect(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "hello over tls")
	}))
	defer srv.Close()
	h := newHarness(t, srv.Listener.Addr().String(), allow)
	resp, err := h.client().Get("https://api.example.com/x")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	h.client().CloseIdleConnections()
	if string(body) != "hello over tls" {
		t.Fatalf("body %q", body)
	}
	if a := h.hosts(); len(a) != 1 || a[0] != "api.example.com:443" {
		t.Fatalf("asked %v", a)
	}
}

// F-EGR-02 A4, 7.
func TestProxyPlainHTTP(t *testing.T) {
	var got *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		_, _ = io.WriteString(w, "plain "+r.URL.RequestURI())
	}))
	defer srv.Close()
	h := newHarness(t, srv.Listener.Addr().String(), allow)
	c := h.client()
	for range 2 {
		resp, err := c.Get("http://Data.Example.com/a?b=1")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if string(body) != "plain /a?b=1" {
			t.Fatalf("body %q", body)
		}
	}
	if got.Header.Get("Proxy-Connection") != "" || got.RequestURI != "/a?b=1" {
		t.Fatalf("upstream saw %q with %v", got.RequestURI, got.Header)
	}
	ended := waitConns(t, h, 2)
	if ended[0].Host != "data.example.com" || ended[0].Port != 80 || ended[0].Verdict != Listed || ended[0].Received == 0 || ended[0].Sent == 0 {
		t.Fatalf("conn %+v", ended[0])
	}
}

// F-EGR-02 E5.
func TestProxyDeclined(t *testing.T) {
	h := newHarness(t, "127.0.0.1:1", func(string, int) Decision {
		return Decision{Verdict: Declined, Reason: "not for this task"}
	})
	resp := raw(t, h.addr, "CONNECT evil.example.com:443 HTTP/1.1\r\nHost: evil.example.com:443\r\n\r\n")
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(resp.body, "evil.example.com was declined: not for this task") {
		t.Fatalf("%d %q", resp.StatusCode, resp.body)
	}
	if c := waitConns(t, h, 1)[0]; c.Verdict != Declined || c.Reason != "not for this task" {
		t.Fatalf("conn %+v", c)
	}
}

// F-EGR-02 E9.
func TestProxyPrivate(t *testing.T) {
	h := newHarness(t, "127.0.0.1:1", allow)
	resp := raw(t, h.addr, "GET http://private.example.com/ HTTP/1.1\r\nHost: private.example.com\r\n\r\n")
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(resp.body, "private.example.com was refused: ") {
		t.Fatalf("%d %q", resp.StatusCode, resp.body)
	}
	if c := waitConns(t, h, 1)[0]; c.Verdict != Refused {
		t.Fatalf("conn %+v", c)
	}
}

// F-EGR-02 E2.
func TestProxyNotAProxyRequest(t *testing.T) {
	h := newHarness(t, "127.0.0.1:1", allow)
	resp := raw(t, h.addr, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("%d %q", resp.StatusCode, resp.body)
	}
	if a := h.hosts(); len(a) != 0 {
		t.Fatalf("asked %v", a)
	}
}

// F-EGR-02 E11. F-EGR-01 5.
func TestProxyStopClosesTunnels(t *testing.T) {
	up, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = up.Close() }()
	go func() {
		c, aerr := up.Accept()
		if aerr == nil {
			defer func() { _ = c.Close() }()
			_, _ = io.Copy(io.Discard, c)
		}
	}()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &Proxy{
		Decide: func(context.Context, string, int) Decision { return Decision{Verdict: Listed} },
		Dial: func(ctx context.Context, _ string, _ int) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", up.Addr().String())
		},
	}
	stop := p.Serve(t.Context(), ln)
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(c, "CONNECT a.example.com:443 HTTP/1.1\r\nHost: a.example.com:443\r\n\r\n")
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil || !strings.Contains(line, "200") {
		t.Fatalf("%q %v", line, err)
	}
	stop()
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("the tunnel is still open after stop")
	}
}

type rawResponse struct {
	StatusCode int
	body       string
}

func raw(t *testing.T, addr, req string) rawResponse {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_, _ = io.WriteString(c, req)
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	return rawResponse{resp.StatusCode, string(body)}
}

func waitConns(t *testing.T, h *harness, n int) []Conn {
	t.Helper()
	for range 200 {
		if c := h.ended(); len(c) >= n {
			return c
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%d connections ended, want %d", len(h.ended()), n)
	return nil
}

// F-EGR-02 E3.
func TestProxyPrivateAddressNotAsked(t *testing.T) {
	h := newHarness(t, "127.0.0.1:1", allow)
	resp := raw(t, h.addr, "CONNECT 169.254.169.254:80 HTTP/1.1\r\nHost: 169.254.169.254:80\r\n\r\n")
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(resp.body, "169.254.169.254 was refused: a private address") {
		t.Fatalf("%d %q", resp.StatusCode, resp.body)
	}
	if a := h.hosts(); len(a) != 0 {
		t.Fatalf("asked %v", a)
	}
}

// F-EGR-02 E10.
func TestProxyUnreachable(t *testing.T) {
	h := newHarness(t, "127.0.0.1:1", allow)
	resp := raw(t, h.addr, "CONNECT api.example.com:443 HTTP/1.1\r\nHost: api.example.com:443\r\n\r\n")
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(resp.body, "could not reach api.example.com") {
		t.Fatalf("%d %q", resp.StatusCode, resp.body)
	}
	if c := waitConns(t, h, 1)[0]; c.Err == nil || c.Verdict != Listed {
		t.Fatalf("conn %+v", c)
	}
}

// A connection that sends no HTTP is closed with no answer, and nobody is
// asked.
// F-EGR-02 E1.
func TestProxyNotHTTP(t *testing.T) {
	h := newHarness(t, "127.0.0.1:1", allow)
	c, err := net.Dial("tcp", h.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_, _ = io.WriteString(c, "\x16\x03\x01 not http\r\n\r\n")
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, rerr := c.Read(make([]byte, 64)); n != 0 || !errors.Is(rerr, io.EOF) {
		t.Fatalf("read %d bytes, %v", n, rerr)
	}
	if a := h.hosts(); len(a) != 0 {
		t.Fatalf("asked %v", a)
	}
}
