// Package forwarded is the one place that reads what a proxy in front of a server says about the request it carried: the address
// of the client (X-Forwarded-For) and whether the client came over TLS (X-Forwarded-Proto). The API's listener and the Git
// transport both ask it, so that the two never disagree about who is calling.
//
// The proxies are named in order, the one that connects to the server first, then the one before it. A proxy is believed only
// when the socket's peer is one of the first's networks, and then each header is read from the right, where the proxy nearest the
// server wrote. Exactly one entry is skipped for each further proxy that is named, when it is in that proxy's networks, and the
// next is the client whatever it is: what stands to the left of it was written by someone the server does not vouch for. A hop
// that is not an address ends what can be believed, and the peer itself is the client.
//
// Naming the order matters where a proxy's networks also hold its users' programs (a public proxy whose customers can run code on
// it): such a caller's address is in the networks of the proxy, and a list that skipped every listed address would read the
// address that caller wrote in its place.
package forwarded

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// ErrHostBits is the refusal of a network written with host bits set (10.1.2.3/8), which would silently be a wider network.
var ErrHostBits = errors.New("the network has host bits set, which would widen it silently")

// Network is the proxies in front of a server, in order. The zero value has none.
type Network struct {
	proxies [][]netip.Prefix
}

// New returns a Network of the given proxies, each the networks it connects from, the one nearest the server first. The lists are
// copied. Every entry must be a valid network written as its own network (no host bits set), and no proxy may be empty; an entry
// for the whole address space is for the caller to refuse (see Check).
func New(proxies [][]netip.Prefix) (Network, error) {
	out := make([][]netip.Prefix, 0, len(proxies))
	for i, networks := range proxies {
		if len(networks) == 0 {
			return Network{}, fmt.Errorf("forwarded: trusted proxy %d names no network", i+1)
		}
		for _, p := range networks {
			if !p.IsValid() || p != p.Masked() {
				return Network{}, fmt.Errorf("forwarded: trusted proxy %q is not a valid masked network", p)
			}
		}
		out = append(out, append([]netip.Prefix(nil), networks...))
	}
	return Network{proxies: out}, nil
}

// Named says whether any proxy is named.
func (n Network) Named() bool { return len(n.proxies) > 0 }

// Proxies are the named proxies, each as its networks in text.
func (n Network) Proxies() [][]string {
	out := make([][]string, 0, len(n.proxies))
	for _, networks := range n.proxies {
		var texts []string
		for _, p := range networks {
			texts = append(texts, p.String())
		}
		out = append(out, texts)
	}
	return out
}

// Describe says in words how a request is read, so that a setting that is not what was meant is seen.
func (n Network) Describe() string {
	if !n.Named() {
		return "no proxy is named: X-Forwarded-For is not read and the client is the address that connects"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "a connection from [%s] is read through X-Forwarded-For, from the right", strings.Join(n.Proxies()[0], " "))
	for _, texts := range n.Proxies()[1:] {
		fmt.Fprintf(&b, "; one entry in [%s] is skipped", strings.Join(texts, " "))
	}
	b.WriteString("; the next entry is the client and everything left of it is ignored. A connection from any other address is its own client")
	return b.String()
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

// has says whether the address is in the networks of the proxy numbered i.
func (n Network) has(i int, a netip.Addr) bool {
	if i >= len(n.proxies) {
		return false
	}
	for _, p := range n.proxies[i] {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// Client is the address of the client the request came from: the peer's, unless the peer is the first trusted proxy, in which
// case it is the address in X-Forwarded-For that is left, from the right, after one entry for each further named proxy. It is the
// zero Addr when the peer cannot be read.
func (n Network) Client(r *http.Request) netip.Addr {
	peer := Peer(r)
	if !peer.IsValid() || !n.has(0, peer) {
		return peer
	}
	hops := Hops(r)
	next := 1
	for i := len(hops) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(hops[i])
		if err != nil {
			return peer // a hop that is not an address ends what can be believed
		}
		hop = hop.Unmap()
		if i > 0 && n.has(next, hop) {
			next++
			continue
		}
		return hop
	}
	return peer
}

// Hops are the entries of X-Forwarded-For, in the order written, from all its lines.
func Hops(r *http.Request) []string {
	var out []string
	for _, line := range r.Header.Values("X-Forwarded-For") {
		for hop := range strings.SplitSeq(line, ",") {
			out = append(out, strings.TrimSpace(hop))
		}
	}
	return out
}

// Secure says the request came over TLS: the connection is TLS, or the peer is a trusted proxy that ended it and says so as the
// last value of X-Forwarded-Proto. The header from any other peer is ignored.
func (n Network) Secure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	peer := Peer(r)
	if !peer.IsValid() || !n.has(0, peer) {
		return false
	}
	values := strings.Split(strings.Join(r.Header.Values("X-Forwarded-Proto"), ","), ",")
	return strings.EqualFold(strings.TrimSpace(values[len(values)-1]), "https")
}

// Reading is how one request was read: who connected, what X-Forwarded-For held, and who the client was taken to be.
type Reading struct {
	Peer, Client string
	ForwardedFor []string
	// Proxies is how many proxies are named, the most entries one request is read past.
	Proxies int
}

// The most of a header's entries, and of one entry, that a Reading keeps.
const (
	readingHops = 16
	readingText = 64
)

// Read says how the request is read.
func (n Network) Read(r *http.Request) Reading {
	out := Reading{ForwardedFor: []string{}, Proxies: len(n.proxies)}
	if peer := Peer(r); peer.IsValid() {
		out.Peer = peer.String()
	}
	if client := n.Client(r); client.IsValid() {
		out.Client = client.String()
	}
	hops := Hops(r)
	for _, hop := range hops[max(0, len(hops)-readingHops):] {
		out.ForwardedFor = append(out.ForwardedFor, hop[:min(len(hop), readingText)])
	}
	return out
}

// unnamedEvery is how often a server says that requests come through a proxy nobody named.
const unnamedEvery = time.Minute

// Watch notices requests that carry X-Forwarded-For at a server with no proxy named: a proxy is then in front and every caller
// looks like it, which the limits by address and the logs cannot work with. The zero value is ready.
type Watch struct {
	mu   sync.Mutex
	last time.Time
}

// Warn says whether to say so now, at most once a minute.
func (w *Watch) Warn(n Network, r *http.Request, now time.Time) bool {
	if n.Named() || r.Header.Get("X-Forwarded-For") == "" {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.last.IsZero() && now.Sub(w.last) < unnamedEvery {
		return false
	}
	w.last = now
	return true
}

// UnnamedWarning is what a server logs then.
const UnnamedWarning = "a request came with X-Forwarded-For and no proxy is named: every caller through that proxy counts as one address. Name the proxies (-trusted-proxies)"
