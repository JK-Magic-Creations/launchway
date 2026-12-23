package mirror

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

var (
	errAddressRefused = errors.New("mirror: the address is one this Station does not push to")
	errUnresolved     = errors.New("mirror: the host did not resolve")
)

// Resolver looks a host up and returns its addresses.
type Resolver func(ctx context.Context, host string) ([]netip.Addr, error)

func systemResolver(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// refusedAddress says whether the Station refuses to push to an address: any that is not public, but an allowable one when the host was
// named by the operator AND the mirror's own settings say it may be inside a network (both must agree).
func refusedAddress(ip netip.Addr, mayBeInside bool) bool {
	if httpclient.Inside(ip) {
		return !mayBeInside
	}
	return httpclient.Blocked(ip)
}

// checkedPins resolves the host of the mirror's address, refuses it when any address it gave is not public (unless the operator named the
// host), and returns the pins for git (http.curloptResolve entries) that make git connect to the addresses that were checked and to no
// other, so a name that answers differently a moment later cannot lead the push somewhere else. A literal address needs no pin.
func (h *Handler) checkedPins(ctx context.Context, raw string, insideChosen bool) ([]string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return nil, errAddressRefused
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if port == "" {
		port = "443"
	}
	allowed := insideChosen && slices.Contains(h.AllowHosts, host)
	if ip, perr := netip.ParseAddr(host); perr == nil {
		if refusedAddress(ip, allowed) {
			return nil, fmt.Errorf("%w: %s", errAddressRefused, "a literal address that is not public")
		}
		return nil, nil
	}
	resolve := h.Resolve
	if resolve == nil {
		resolve = systemResolver
	}
	addrs, err := resolve(ctx, host)
	if err != nil || len(addrs) == 0 {
		return nil, fmt.Errorf("%w: %w", errUnresolved, err)
	}
	list := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if refusedAddress(a, allowed) {
			return nil, fmt.Errorf("%w: %s resolves to an address that is not public", errAddressRefused, host)
		}
		if a.Is6() && !a.Is4In6() {
			list = append(list, "["+a.String()+"]")
		} else {
			list = append(list, a.Unmap().String())
		}
	}
	return []string{host + ":" + port + ":" + strings.Join(list, ",")}, nil
}
