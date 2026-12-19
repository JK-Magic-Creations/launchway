// Package forwarded is the one place that reads what a proxy in front of a server says about the request it carried: the address
// of the client (X-Forwarded-For) and whether the client came over TLS (X-Forwarded-Proto). The API's listener and the Git
// transport both ask it, so that the two never disagree about who is calling.
//
// A proxy is believed only when the socket's peer is one of the networks the operator listed, and then each header is read from
// the right, where the proxy nearest the server wrote: what stands to the left of it was written by someone it does not vouch for.
// A hop that is not an address ends what can be believed, and the peer itself is the client. A client that is not behind a listed
// proxy cannot make itself another address or a secure request by writing a header.
package forwarded

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ErrHostBits is the refusal of a network written with host bits set (10.1.2.3/8), which would silently be a wider network.
var ErrHostBits = errors.New("the network has host bits set, which would widen it silently")

// Network is the list of proxies in front of a server. The zero value trusts none.
type Network struct {
	trusted []netip.Prefix
}

// New returns a Network of the given proxies. The list is copied. Every entry must be a valid network written as its own network
// (no host bits set); an entry for the whole address space is for the caller to refuse (see Check).
func New(proxies []netip.Prefix) (Network, error) {
	trusted := append([]netip.Prefix(nil), proxies...)
	for _, p := range trusted {
		if !p.IsValid() || p != p.Masked() {
			return Network{}, fmt.Errorf("forwarded: trusted proxy %q is not a valid masked network", p)
		}
	}
	return Network{trusted: trusted}, nil
}

// The widest network the list of trusted proxies may hold: a /8 of IPv4 (a private network) or a /16 of IPv6.
const (
	MinBits4 = 8
	MinBits6 = 16
)

// Check refuses a network that is too wide to be a proxy, or that is an IPv4 network written in IPv6 form (it would never match a
// peer, which is read as IPv4). A list that holds a large part of the Internet makes every client a proxy, and a proxy's word about
// the client's address and protocol is believed.
func Check(p netip.Prefix) error {
	switch {
	case !p.IsValid():
		return fmt.Errorf("not a network")
	case p != p.Masked():
		return fmt.Errorf("%w: write it as %s", ErrHostBits, p.Masked())
	case p.Addr().Is4In6():
		return fmt.Errorf("an IPv4 address written in IPv6 form never matches a peer, which is read as IPv4: write the network as IPv4")
	case p.Addr().Is4() && p.Bits() < MinBits4:
		return fmt.Errorf("a network wider than a /%d is not a list of proxies: it would make every client a proxy", MinBits4)
	case p.Addr().Is6() && p.Bits() < MinBits6:
		return fmt.Errorf("a network wider than a /%d is not a list of proxies: it would make every client a proxy", MinBits6)
	}
	return nil
}

// Peer is the address of the socket's peer, the only address a client cannot choose. It is the zero Addr when it cannot be read.
func Peer(r *http.Request) netip.Addr {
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

func (n Network) has(a netip.Addr) bool {
	for _, p := range n.trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// Client is the address of the client the request came from: the peer's, unless the peer is a trusted proxy, in which case it is
// the nearest address in X-Forwarded-For, from the right, that is not a trusted proxy itself. It is the zero Addr when the peer
// cannot be read.
func (n Network) Client(r *http.Request) netip.Addr {
	peer := Peer(r)
	if !peer.IsValid() || !n.has(peer) {
		return peer
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return peer // a hop that is not an address ends what can be believed
		}
		if hop = hop.Unmap(); !n.has(hop) {
			return hop
		}
	}
	return peer
}

// Secure says the request came over TLS: the connection is TLS, or the peer is a trusted proxy that ended it and says so as the
// last value of X-Forwarded-Proto. The header from any other peer is ignored.
func (n Network) Secure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	peer := Peer(r)
	if !peer.IsValid() || !n.has(peer) {
		return false
	}
	values := strings.Split(strings.Join(r.Header.Values("X-Forwarded-Proto"), ","), ",")
	return strings.EqualFold(strings.TrimSpace(values[len(values)-1]), "https")
}
