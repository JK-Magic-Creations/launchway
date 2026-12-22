package main

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
)

// errProviderNetwork: a part of -identity-provider-networks that is not host:port=network, or a network no provider may be in.
var errProviderNetwork = errors.New("server: -identity-provider-networks takes host:port=network (CIDR), then @ and the ids of the Organizations that may use it joined by + when not all may, separated by commas; the network is of at most 65536 addresses and neither loopback nor link-local, and a host given twice names the same Organizations")

// parseProviderNetworks reads the hosts inside the installation's network an OpenID Connect provider may be on, each at one port and
// with a network its address must be in; one given twice may be in either. A network is narrow, so that a slip opens one place and not
// the network.
func parseProviderNetworks(list string) ([]access.PrivateProvider, error) {
	var out []access.PrivateProvider
	for _, part := range strings.Split(list, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		p, ok := parseProviderNetwork(part)
		at := slices.IndexFunc(out, func(o access.PrivateProvider) bool { return o.Address == p.Address })
		switch {
		case !ok, at >= 0 && !slices.Equal(out[at].Organizations, p.Organizations):
			return nil, fmt.Errorf("%w: %q", errProviderNetwork, part)
		case at >= 0:
			out[at].Networks = append(out[at].Networks, p.Networks...)
		default:
			out = append(out, p)
		}
	}
	return out, nil
}

func parseProviderNetwork(part string) (access.PrivateProvider, bool) {
	address, rest, _ := strings.Cut(part, "=")
	network, orgs, some := strings.Cut(rest, "@")
	host, port, err := net.SplitHostPort(address)
	if err != nil || !hostName(host) {
		return access.PrivateProvider{}, false
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || strconv.FormatUint(n, 10) != port {
		return access.PrivateProvider{}, false
	}
	p, err := netip.ParsePrefix(network)
	if err != nil || p.Addr().BitLen()-p.Bits() > 16 || neverAProvider(p) {
		return access.PrivateProvider{}, false
	}
	out := access.PrivateProvider{Address: strings.ToLower(address), Networks: []netip.Prefix{p.Masked()}}
	if !some {
		return out, true
	}
	for _, text := range strings.Split(orgs, "+") {
		id, perr := uuid.Parse(text)
		if perr != nil || id == uuid.Nil {
			return access.PrivateProvider{}, false
		}
		out.Organizations = append(out.Organizations, id)
	}
	return out, true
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
