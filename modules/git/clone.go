package git

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// CheckSSHAddress holds the address clients reach the server's Git over SSH at (Config.SSHAddress) to one form: a host, with a port
// when it is not 22, and nothing else: no scheme, no user, no path. The host is held to the rules of CheckGitAddress.
func CheckSSHAddress(raw string) error {
	bad := fmt.Errorf("is a host, with a port when it is not 22, such as git.example.com or git.example.com:2222, not %q", raw)
	if len(raw) > MaxGitAddress || strings.ContainsAny(raw, "/?#@\\ ") {
		return bad
	}
	u, err := url.Parse("ssh://" + raw)
	if err != nil || u.Host != raw || !plainHost(u) || !sshHost(u.Hostname()) {
		return bad
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return bad
		}
	}
	return nil
}

// sshHost says a host holds only what a name or an IP address is written with, so that the address made of it is one word to a shell
// and is read by ssh as a host and never as an option.
func sshHost(host string) bool {
	return !strings.HasPrefix(host, "-") && !strings.ContainsFunc(host, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '.' && r != '-' && r != ':'
	})
}

// cloneHTTPS is the address a repository is cloned from over HTTPS, or "" when the server does not know its own address.
func (c Config) cloneHTTPS(organization, repository string) string {
	if c.CloneBase == "" {
		return ""
	}
	return strings.TrimSuffix(c.CloneBase, "/") + "/" + organization + "/" + repository + ".git"
}

// ownPath is what follows the server's own address in an address of its Git, over HTTPS or SSH, without a .git at its end: an Organization and a
// repository. ok is false for an address that is not the server's. The scheme and the host are compared in lower case, as they mean the same.
func (c Config) ownPath(address string) (path string, ok bool) {
	const mark = "-/-" // no Organization and no repository has these names
	if scheme, rest, found := strings.Cut(address, "://"); found {
		host, after, _ := strings.Cut(rest, "/")
		address = strings.ToLower(scheme) + "://" + strings.ToLower(host) + "/" + after
	}
	address = strings.TrimSuffix(strings.TrimSuffix(address, "/"), ".git")
	organization, repository, _ := strings.Cut(mark, "/")
	for _, own := range []string{c.cloneHTTPS(organization, repository), c.cloneSSH(organization, repository)} {
		base, found := strings.CutSuffix(own, mark+".git")
		if path, ok = strings.CutPrefix(address, base); found && base != "" && ok {
			return path, true
		}
	}
	return "", false
}

// cloneSSH is the address a repository is cloned from over SSH, or "" when there is none. On port 22 it is the short form
// git@host:organization/name.git; another port needs the ssh:// form, which alone can name one.
func (c Config) cloneSSH(organization, repository string) string {
	if c.SSHAddress == "" {
		return ""
	}
	u := url.URL{Host: c.SSHAddress}
	path := organization + "/" + repository + ".git"
	if port := u.Port(); port != "" && port != "22" {
		return "ssh://git@" + c.SSHAddress + "/" + path
	}
	host := u.Hostname()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return "git@" + host + ":" + path
}
