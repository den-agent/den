package egress

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/den-agent/harness/telemetry"
)

// Verdict is how a connection was let through or not.
type Verdict string

const (
	Listed   Verdict = "listed"   // the turn allowed the host
	Asked    Verdict = "asked"    // the caller allowed it when asked
	Declined Verdict = "declined" // the caller said no when asked
	Refused  Verdict = "refused"  // not allowed and not asked, or a private address
)

// Allowed reports whether a verdict lets the connection through.
func (v Verdict) Allowed() bool { return v == Listed || v == Asked }

// Decision is what the proxy's Decide answers for a host.
type Decision struct {
	Verdict Verdict
	Reason  string // why it was declined or refused
}

// Conn is one connection through the proxy, as it ended.
type Conn struct {
	Host     string
	Port     int
	Verdict  Verdict
	Reason   string
	Sent     int64 // bytes to the host
	Received int64 // bytes from it
	Err      error // a dial or a read that failed
}

// Proxy is an HTTP proxy: CONNECT for TLS and any other protocol over
// TCP, and absolute-form requests for plain HTTP, one request a
// connection.
type Proxy struct {
	// Decide says whether a connection to host and port goes through. It
	// may wait, for a person to answer. Its context ends with the proxy.
	Decide func(ctx context.Context, host string, port int) Decision
	// Dial connects to a host Decide allowed; nil means a Dialer's, which
	// reaches public addresses only.
	Dial func(ctx context.Context, host string, port int) (net.Conn, error)
	// Done, if set, is told of each connection when it ends.
	Done func(Conn)
	Log  *slog.Logger
}

// headerTimeout is how long a client has to send its request's head.
const headerTimeout = 30 * time.Second

// Serve answers the connections ln accepts until stop is called, which
// closes ln and every connection still open, and returns once their
// handlers are done. It is F-EGR-01's steps 4 and 5.
func (p *Proxy) Serve(ctx context.Context, ln net.Listener) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	var mu sync.Mutex
	conns := map[net.Conn]bool{}
	track := func(c net.Conn, on bool) {
		mu.Lock()
		defer mu.Unlock()
		if on {
			conns[c] = true
		} else {
			delete(conns, c)
		}
	}
	wg.Go(func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			track(c, true)
			wg.Go(func() {
				defer track(c, false)
				defer func() { _ = c.Close() }()
				p.handle(ctx, c, track) // 4.
			})
		}
	})
	return func() {
		// 5.
		cancel()
		_ = ln.Close()
		mu.Lock()
		for c := range conns { // F-EGR-02 E11
			_ = c.Close()
		}
		mu.Unlock()
		wg.Wait()
	}
}

// handle passes one connection through: F-EGR-02.
func (p *Proxy) handle(ctx context.Context, c net.Conn, track func(net.Conn, bool)) {
	// 1.
	_ = c.SetReadDeadline(time.Now().Add(headerTimeout))
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return // E1
	}
	_ = c.SetReadDeadline(time.Time{})
	// 2.
	host, port, err := target(req)
	if err != nil {
		answer(c, http.StatusBadRequest, err.Error()) // E2
		return
	}
	ctx, span := telemetry.Start(ctx, "egress connect", telemetry.EgressHost.String(host), telemetry.EgressPort.Int(port))
	conn := Conn{Host: host, Port: port}
	defer func() {
		// 7.
		span.SetAttributes(telemetry.EgressVerdict.String(string(conn.Verdict)),
			telemetry.EgressSent.Int64(conn.Sent), telemetry.EgressReceived.Int64(conn.Received))
		telemetry.End(span, conn.Err)
		if p.Done != nil {
			p.Done(conn)
		}
	}()

	// 3. R-EGR-02
	d := Decision{Verdict: Refused, Reason: ErrPrivate.Error()} // E3
	if a, aerr := netip.ParseAddr(host); aerr != nil || !Private(a) {
		d = p.Decide(ctx, host, port) // 4.
	}
	conn.Verdict, conn.Reason = d.Verdict, d.Reason
	if !d.Verdict.Allowed() {
		answer(c, http.StatusForbidden, msgRefusal(host, d))
		return
	}
	// 5.
	dial := p.Dial
	if dial == nil {
		dial = (&Dialer{}).Dial
	}
	up, err := dial(ctx, host, port)
	if errors.Is(err, ErrPrivate) { // E9
		conn.Verdict, conn.Reason = Refused, err.Error()
		answer(c, http.StatusForbidden, msgRefusal(host, Decision{Verdict: Refused, Reason: conn.Reason}))
		return
	}
	if err != nil { // E10
		conn.Err = err
		answer(c, http.StatusBadGateway, msgUnreachable(host, err))
		return
	}
	track(up, true)
	defer track(up, false)
	cu := &counted{Conn: up}
	defer func() {
		_ = cu.Close()
		conn.Sent, conn.Received = cu.sent.Load(), cu.received.Load()
	}()
	if req.Method == http.MethodConnect { // 6.
		if _, werr := io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n"); werr != nil {
			return
		}
		splice(c, br, cu)
		return
	}
	conn.Err = forward(c, req, cu) // A4
}

// target is the host and port a proxy request names: F-EGR-02's step 2.
func target(req *http.Request) (host string, port int, err error) {
	if req.Method == http.MethodConnect {
		h, ps, serr := net.SplitHostPort(req.Host)
		if serr != nil {
			return "", 0, errors.New(msgConnectTarget(req.Host))
		}
		port, err = strconv.Atoi(ps)
		if err != nil || port < 1 || port > 65535 {
			return "", 0, errors.New(msgConnectTarget(req.Host))
		}
		return Normalize(h), port, nil
	}
	if req.URL.Scheme != "http" || req.URL.Host == "" {
		return "", 0, errors.New(msgNotProxyRequest)
	}
	port = 80
	if ps := req.URL.Port(); ps != "" {
		port, err = strconv.Atoi(ps)
		if err != nil || port < 1 || port > 65535 {
			return "", 0, errors.New(msgConnectTarget(req.URL.Host))
		}
	}
	return Normalize(req.URL.Hostname()), port, nil
}

// msgConnectTarget is the 400 of a request whose host or port is wrong.
func msgConnectTarget(target string) string {
	return fmt.Sprintf("want host:port with a port of 1 to 65535, not %q", target)
}

// msgNotProxyRequest is the 400 of a request sent to the proxy as to a
// server.
const msgNotProxyRequest = "this is a proxy: send CONNECT, or a request with an http:// URL"

// msgUnreachable is the 502 of a host the proxy let through but could not
// reach or read.
func msgUnreachable(host string, err error) string {
	return fmt.Sprintf("could not reach %s: %v", host, err)
}

// msgRefusal is the text of a 403.
func msgRefusal(host string, d Decision) string {
	s := host + " was " + string(d.Verdict)
	if d.Reason != "" {
		s += ": " + d.Reason
	}
	return s
}

// answer writes the proxy's own response and leaves the connection to be
// closed.
func answer(c net.Conn, code int, text string) {
	text += "\n"
	_, _ = fmt.Fprintf(c, "HTTP/1.1 %d %s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		code, http.StatusText(code), len(text), text)
}

// splice passes bytes both ways until the host closes or both sides are
// done sending; from is c's reader, which may hold bytes already read.
func splice(c net.Conn, from io.Reader, up net.Conn) {
	var wg sync.WaitGroup
	wg.Go(func() {
		_, _ = io.Copy(up, from)
		closeWrite(up)
	})
	_, _ = io.Copy(c, up)
	_ = c.Close()
	_ = up.Close()
	wg.Wait()
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
		return
	}
	_ = c.Close()
}

// forward sends a plain HTTP request on to the host in origin form and
// its response back, then closes: F-EGR-02's A4.
func forward(c net.Conn, req *http.Request, up net.Conn) error {
	for _, h := range []string{"Proxy-Connection", "Proxy-Authorization", "Proxy-Authenticate"} {
		req.Header.Del(h)
	}
	req.Close = true
	if err := req.Write(up); err != nil { // E10
		answer(c, http.StatusBadGateway, msgUnreachable(req.URL.Host, err))
		return err
	}
	resp, err := http.ReadResponse(bufio.NewReader(up), req)
	if err != nil { // E10
		answer(c, http.StatusBadGateway, msgUnreachable(req.URL.Host, err))
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	resp.Close = true
	return resp.Write(c)
}

// counted counts the bytes through a connection.
type counted struct {
	net.Conn

	sent, received atomic.Int64
}

func (c *counted) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.received.Add(int64(n))
	return n, err
}

func (c *counted) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.sent.Add(int64(n))
	return n, err
}

func (c *counted) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return c.Conn.Close()
}
