package api

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/netip"
	"slices"
	"sync"
)

// addressOfPeer is the key an address is counted under: "unknown" for none, an IPv6 address as its /64 (the smallest network a
// single customer is given, so that rotating through the addresses of one does not escape the limit), any other as itself. The
// address is the peer of the connection, or, only when the peer is one of Config.TrustedProxies, the one X-Forwarded-For names,
// read from the right past every trusted hop (kernel/forwarded).
func addressOfPeer(addr netip.Addr) string {
	if !addr.IsValid() {
		return "unknown"
	}
	if addr.Is6() {
		if p, err := addr.Prefix(64); err == nil {
			return p.String()
		}
	}
	return addr.String()
}

// siteOf is the /48 of an address counted as an IPv6 /64.
func siteOf(address string) (string, bool) {
	p, err := netip.ParsePrefix(address)
	if err != nil || !p.Addr().Is6() {
		return "", false
	}
	site, err := p.Addr().Prefix(48)
	return site.String(), err == nil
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
// the same address. Only the credential used is read: the Authorization header when there is one, else the other headers and
// of the cookies those the Authenticator names as credentials (all of them when it names none), so that a cookie beside a
// credential, which anybody may set or a proxy in front may change, makes it no other. A request with none has the fingerprint
// of nothing, and sent is false.
func credentialFingerprint(r *http.Request, cookies []string) (fingerprint string, sent bool) {
	h := sha256.New()
	add := func(name, v string) {
		sent = true
		_, _ = h.Write([]byte(name + "\x00" + v + "\x00"))
	}
	for _, v := range r.Header.Values("Authorization") {
		add("Authorization", v)
	}
	if !sent {
		for _, name := range []string{"Proxy-Authorization", "X-Api-Key"} {
			for _, v := range r.Header.Values(name) {
				add(name, v)
			}
		}
		if len(cookies) == 0 {
			for _, v := range r.Header.Values("Cookie") {
				add("Cookie", v)
			}
		}
		for _, c := range r.Cookies() {
			if slices.Contains(cookies, c.Name) {
				add(c.Name, c.Value)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:8]), sent
}
