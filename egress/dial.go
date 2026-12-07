package egress

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"
)

// ErrPrivate is the error of a dial to a host whose address is on a
// private network: the runtime's own, its cluster's, or the cloud's
// metadata service. The proxy refuses it as it refuses a host the caller
// did not allow.
var ErrPrivate = errors.New(msgPrivate)

const msgPrivate = "a private address, which the sandbox may not reach"

// special are the ranges besides those netip's methods name that are no
// public host: this network, shared address space (CGNAT), IETF protocol
// assignments, benchmarking, reserved, and broadcast.
var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
}

// nat64 is the well-known NAT64 prefix, whose addresses carry an IPv4
// address in their last 32 bits.
var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// Private reports whether an address is not a public host's.
func Private(a netip.Addr) bool {
	a = a.Unmap()
	if a.Is6() && nat64.Contains(a) {
		b := a.As16()
		return Private(netip.AddrFrom4([4]byte(b[12:])))
	}
	if !a.IsValid() || a.IsLoopback() || a.IsPrivate() || a.IsUnspecified() || a.IsLinkLocalUnicast() ||
		a.IsLinkLocalMulticast() || a.IsInterfaceLocalMulticast() || a.IsMulticast() {
		return true
	}
	for _, p := range special {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// Resolver looks up a host's addresses; [net.DefaultResolver] is one.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// msgResolvesTo is the reason a name is refused, with its address and
// ErrPrivate.
const msgResolvesTo = "it resolves to %s, %w"

// dialTimeout is how long a Dialer tries one address, unless it says.
const dialTimeout = 10 * time.Second

// Dialer dials public hosts only. It resolves the host once, refuses it
// if any of its addresses is private, and dials the addresses it checked,
// so a name cannot be pointed elsewhere between the check and the dial.
type Dialer struct {
	Resolver Resolver      // nil means net.DefaultResolver
	Timeout  time.Duration // per address; 0 means dialTimeout
}

// Dial connects to host and port: F-EGR-02's step 5.
func (d *Dialer) Dial(ctx context.Context, host string, port int) (net.Conn, error) {
	// 5. R-EGR-02
	addrs, err := d.resolve(ctx, host)
	if err != nil {
		return nil, err // E10
	}
	for _, a := range addrs {
		if Private(a) { // E9
			return nil, fmt.Errorf(msgResolvesTo, a, ErrPrivate)
		}
	}
	nd := net.Dialer{Timeout: d.Timeout}
	if nd.Timeout == 0 {
		nd.Timeout = dialTimeout
	}
	var errs []error
	for _, a := range addrs {
		c, derr := nd.DialContext(ctx, "tcp", netip.AddrPortFrom(a.Unmap(), uint16(port)).String()) //nolint:gosec // port is 1 to 65535, from the request
		if derr == nil {
			return c, nil
		}
		errs = append(errs, derr)
	}
	return nil, errors.Join(errs...) // E10
}

func (d *Dialer) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a}, nil
	}
	r := d.Resolver
	if r == nil {
		r = net.DefaultResolver
	}
	addrs, err := r.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("%s has no address", host)
	}
	return addrs, nil
}
