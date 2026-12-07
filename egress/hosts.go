// Package egress is the way out of the sandbox to the internet: an HTTP
// proxy that a turn's sandbox reaches through a forwarded port, which lets
// a connection through only to a host the caller allowed. The sandbox has
// no network of its own; a program that does not use the proxy has no way
// out.
package egress

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

var label = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Normalize returns a host as the proxy compares it: lower case, without
// a trailing dot or an IPv6 literal's brackets.
func Normalize(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
}

// Any is the pattern for every host: a turn that lists it reaches any
// public host without asking (a research run, whose sources are not known
// before it starts). A private address is still refused.
const Any = "*"

// Every reports whether pattern is Any, on any port: a pattern that names
// no host.
func Every(pattern string) bool {
	host, _, err := splitPattern(pattern)
	return err == nil && host == Any
}

// CheckPattern reports what is wrong with one of a turn's allowed hosts,
// or nil: a host name or an IP address, "*." and a name for any of its
// subdomains, or Any for every host, with ":port" for a port other than
// 443 and 80.
func CheckPattern(pattern string) error {
	host, port, err := splitPattern(pattern)
	if err != nil {
		return err
	}
	if port == 0 && strings.Contains(pattern, "]:") {
		return fmt.Errorf("host %q: a port must be 1 to 65535", pattern)
	}
	if host == Any {
		return nil
	}
	name, wild := strings.CutPrefix(host, "*.")
	if _, aerr := netip.ParseAddr(name); aerr == nil {
		if wild {
			return fmt.Errorf("host %q: *. goes before a name, not an address", pattern)
		}
		return nil
	}
	labels := strings.Split(name, ".")
	if len(name) > 253 || len(labels) < 2 && !wild {
		return fmt.Errorf("host %q: want a name such as api.example.com", pattern)
	}
	for _, l := range labels {
		if !label.MatchString(l) {
			return fmt.Errorf("host %q: want a name such as api.example.com, or *. and one", pattern)
		}
	}
	return nil
}

// Match reports whether a pattern that CheckPattern took allows host and
// port.
func Match(pattern, host string, port int) bool {
	ph, pp, err := splitPattern(pattern)
	if err != nil {
		return false
	}
	if pp == 0 && port != 443 && port != 80 || pp != 0 && pp != port {
		return false
	}
	if ph == Any {
		return true
	}
	if suffix, ok := strings.CutPrefix(ph, "*."); ok {
		return strings.HasSuffix(host, "."+suffix)
	}
	return ph == host
}

// splitPattern splits a pattern into its normalized host and its port, 0
// when it names none.
func splitPattern(pattern string) (host string, port int, err error) {
	host = pattern
	if i := strings.LastIndex(pattern, ":"); i >= 0 && (strings.HasPrefix(pattern, "[") || strings.Count(pattern, ":") == 1) {
		host = pattern[:i]
		p, perr := strconv.Atoi(pattern[i+1:])
		if perr != nil || p < 1 || p > 65535 {
			return "", 0, fmt.Errorf("host %q: a port must be 1 to 65535", pattern)
		}
		port = p
	}
	host = Normalize(host)
	if host == "" {
		return "", 0, errors.New("a host is empty")
	}
	return host, port, nil
}
