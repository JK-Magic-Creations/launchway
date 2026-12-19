package role

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// peerAddress is the address of the socket's peer, the only address a client cannot choose. It is the zero Addr when it cannot be
// read.
func peerAddress(r *http.Request) netip.Addr {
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

// clientAddress is the address of the client the request came from. It is the socket peer's, unless the peer is one of the trusted
// proxies, which are the only ones whose X-Forwarded-For is read; then it is the nearest address in that header that is not a
// trusted proxy itself, because everything to the left of it was written by someone the proxy does not vouch for. A request that
// carries the header from a peer that is not trusted is not read differently: a client cannot make itself another address.
func clientAddress(r *http.Request, trusted []netip.Prefix) netip.Addr {
	peer := peerAddress(r)
	if !peer.IsValid() || !isTrusted(peer, trusted) {
		return peer
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return peer // a hop that is not an address ends what can be believed
		}
		if hop = hop.Unmap(); !isTrusted(hop, trusted) {
			return hop
		}
	}
	return peer
}

// SecureRequest says the request came over TLS: the connection is TLS, or it was made by one of the trusted proxies, which end TLS
// and say so in X-Forwarded-Proto. Only the nearest proxy's word is believed, as the last value of the header, and only from a peer
// that is trusted: a client cannot make a plain request secure by writing the header, and a proxy that is not listed is a client.
func SecureRequest(r *http.Request, trusted []netip.Prefix) bool {
	if r.TLS != nil {
		return true
	}
	peer := peerAddress(r)
	if !peer.IsValid() || !isTrusted(peer, trusted) {
		return false
	}
	values := strings.Split(strings.Join(r.Header.Values("X-Forwarded-Proto"), ","), ",")
	return strings.EqualFold(strings.TrimSpace(values[len(values)-1]), "https")
}

func isTrusted(a netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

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
