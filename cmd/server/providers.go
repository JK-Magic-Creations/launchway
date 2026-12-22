package main

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
)

// errProviderNetwork: a host of -identity-provider-networks that is not host=network, or a network no provider may be in.
var errProviderNetwork = errors.New("server: -identity-provider-networks takes host=network (CIDR), separated by commas; the network is of at most 65536 addresses and neither loopback nor link-local")

// parseProviderNetworks reads the hosts inside the installation's network an OpenID Connect provider may be on, each with a network its
// address must be in; a host given twice may be in either. A network is narrow, so that a slip opens one place and not the network.
func parseProviderNetworks(list string) (map[string][]netip.Prefix, error) {
	out := map[string][]netip.Prefix{}
	for _, part := range strings.Split(list, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		host, network, ok := strings.Cut(part, "=")
		p, err := netip.ParsePrefix(network)
		if !ok || err != nil || !hostName(host) || p.Addr().BitLen()-p.Bits() > 16 || neverAProvider(p) {
			return nil, fmt.Errorf("%w: %q", errProviderNetwork, part)
		}
		host = strings.ToLower(host)
		out[host] = append(out[host], p.Masked())
	}
	return out, nil
}

// hostName says a text is a host as an https address carries it, with no port.
func hostName(host string) bool {
	u, err := url.Parse("https://" + host)
	return err == nil && host != "" && u.Host == host && u.Hostname() == host
}

// neverAProvider says a network holds this machine or the link-local addresses, where a cloud's metadata service is.
func neverAProvider(p netip.Prefix) bool {
	for _, n := range []string{"127.0.0.0/8", "169.254.0.0/16", "0.0.0.0/8", "::1/128", "::/128", "fe80::/10", "::ffff:0:0/96"} {
		if p.Overlaps(netip.MustParsePrefix(n)) {
			return true
		}
	}
	return false
}
