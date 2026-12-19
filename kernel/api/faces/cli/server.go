package cli

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
)

// ErrServerAddress means the address of a server is not one the program will send a token to.
var ErrServerAddress = errors.New("cli: the server address is not usable")

// ErrPlainHTTP means the address is plain http to a machine that is not this one, which would send the token across the network in the clear.
var ErrPlainHTTP = errors.New("cli: the server address is plain http, and the token would cross the network unencrypted: use https, or --allow-http if the network between is trusted")

// parseServer checks the address of a server and returns it without a trailing slash. It must be http or https, with a host, and no user,
// path, query or fragment. Plain http is only for this machine (localhost or a loopback address) unless allowHTTP says otherwise.
func parseServer(raw string, allowHTTP bool) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Opaque != "" {
		return "", ErrServerAddress
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowHTTP && !loopbackHost(u.Hostname()) {
			return "", ErrPlainHTTP
		}
	default:
		return "", ErrServerAddress
	}
	return u.Scheme + "://" + u.Host, nil
}

// loopbackHost says whether a host name is this machine's own.
func loopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return false
	}
	return addr.Unmap().IsLoopback()
}

// hostOf returns the host and port of a server address, for naming a profile.
func hostOf(server string) string {
	u, err := url.Parse(server)
	if err != nil {
		return server
	}
	return net.JoinHostPort(u.Hostname(), portOf(u))
}

func portOf(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "http" {
		return "80"
	}
	return "443"
}
