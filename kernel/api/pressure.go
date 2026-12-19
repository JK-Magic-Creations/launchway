package api

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
)

// clientAddress is the network address a request is counted against before anyone is known. It is the peer of the connection.
// Only when the peer is one of Config.TrustedProxies is the header X-Forwarded-For read, and then from the right: the hops that
// are themselves trusted proxies are skipped and the first address that is not one is the client's. From any other peer the
// header is ignored whole, so a client cannot choose its own address. An IPv6 address counts as its /64, the smallest network a
// single customer is given, so that rotating through the addresses of one network does not escape the limit.
func (s *Server) clientAddress(r *http.Request) string {
	return addressOf(r, s.cfg.TrustedProxies)
}

// addressOf is the network address a request is counted against: the peer's, or, when the peer is one of the trusted proxies, the
// nearest client the proxies' X-Forwarded-For names that is not one; an address of IPv6 is its /64.
func addressOf(r *http.Request, trustedProxies []netip.Prefix) string {
	trusted := func(a netip.Addr) bool {
		for _, p := range trustedProxies {
			if p.Contains(a) {
				return true
			}
		}
		return false
	}
	peer := parseAddr(r.RemoteAddr)
	if !peer.IsValid() {
		return "unknown"
	}
	addr := peer
	if trusted(peer) {
		hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		for i := len(hops) - 1; i >= 0; i-- {
			hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
			if err != nil {
				addr = peer // a hop that is not an address ends what can be believed: the peer itself is the client
				break
			}
			addr = hop.Unmap()
			if !trusted(addr) {
				break
			}
		}
	}
	if addr.Is6() {
		if p, err := addr.Prefix(64); err == nil {
			return p.String()
		}
	}
	return addr.String()
}

func parseAddr(hostport string) netip.Addr {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap()
}

// flight counts the requests being served, so that the server sheds work it cannot do instead of queueing it: past the cap of
// the server, or of one Organization, a request is answered at once as unavailable with Retry-After.
type flight struct {
	mu        sync.Mutex
	global    int
	byOrg     map[string]int
	maxGlobal int
	maxOrg    int
}

func newFlight(maxGlobal, maxOrg int) *flight {
	return &flight{byOrg: map[string]int{}, maxGlobal: maxGlobal, maxOrg: maxOrg}
}

// enter counts a request against the cap of the server, and when org is not empty against the cap of the Organization as well.
// The release function undoes exactly what was counted, once.
func (f *flight) enter(org string) (release func(), ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if org == "" {
		if f.global >= f.maxGlobal {
			return func() {}, false
		}
		f.global++
		return f.once(func() { f.global-- }), true
	}
	if f.byOrg[org] >= f.maxOrg {
		return func() {}, false
	}
	f.byOrg[org]++
	return f.once(func() {
		if f.byOrg[org]--; f.byOrg[org] <= 0 {
			delete(f.byOrg, org)
		}
	}), true
}

func (f *flight) once(undo func()) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			undo()
		})
	}
}

// credentialFingerprint names what a request sent as a credential, in 16 hex digits of a hash (never the credential): the key by
// which refused credentials are counted, so that one client that keeps sending a bad one is told apart from the others behind
// the same address. A request with none has the fingerprint of nothing, and sent is false.
func credentialFingerprint(r *http.Request) (fingerprint string, sent bool) {
	h := sha256.New()
	// These are the headers an Authenticator may read a credential from.
	for _, name := range []string{"Authorization", "Proxy-Authorization", "Cookie", "X-Api-Key"} {
		for _, v := range r.Header.Values(name) {
			sent = true
			_, _ = h.Write([]byte(name + "\x00" + v + "\x00"))
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:8]), sent
}
