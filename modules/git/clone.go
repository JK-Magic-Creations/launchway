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
