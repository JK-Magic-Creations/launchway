package role

import (
	"net"
	"net/http"
	"net/netip"
)

// A Network says who a request came from and whether it came over TLS, however the server is reached: directly, or through
// proxies that the operator trusts to say so.
type Network interface {
	// Client is the address of the client, or the zero Addr when it cannot be told.
	Client(r *http.Request) netip.Addr
	// Secure says the request came over TLS.
	Secure(r *http.Request) bool
}

// socketNetwork is the Network of a server with no proxy in front of it: the peer of the socket, and TLS only when the connection is.
type socketNetwork struct{}

func (socketNetwork) Client(r *http.Request) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap()
}

func (socketNetwork) Secure(r *http.Request) bool { return r.TLS != nil }

// addressKey names an address for the limits that are kept by caller: an IPv4 address, or the /64 network of an IPv6 one, which
// is the smallest network one subscriber holds.
func addressKey(a netip.Addr) string {
	if !a.IsValid() {
		return "unknown"
	}
	if a.Is6() {
		p, err := a.Prefix(64)
		if err == nil {
			return p.String()
		}
	}
	return a.String()
}
