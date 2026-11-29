package forge

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// SSHClonePrefix is what an SSH clone address starts with for a host and port: "ssh://git@host/", with the port only
// when it is not 22. The address is a real URL (never the short "git@host:path" form, which is not one), so that it is
// stored, validated and shown as one thing; git accepts it as is.
func SSHClonePrefix(host string, port int) string {
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]") // an IPv6 literal written in brackets
	h := host
	if port != 22 {
		h = net.JoinHostPort(host, strconv.Itoa(port))
	} else if strings.Contains(host, ":") {
		h = "[" + host + "]" // an IPv6 literal
	}
	return "ssh://git@" + h + "/"
}

// CheckSSHHost says whether a configured SSH host (forge.ssh.public_host) makes clone addresses that are accepted: a name
// or an IPv6 literal (brackets are fine), with no port (forge.ssh.public_port is that) and no zone. The error names
// what is wrong, for a start-up refusal.
func CheckSSHHost(host string, port int) error {
	if err := (CloneAddresses{SSH: SSHClonePrefix(host, port) + "owner/name.git"}).Validate(); err != nil {
		return fmt.Errorf("%q does not make a valid SSH clone address (give a host name or IPv6 address only, and set the port in forge.ssh.public_port): %w", host, err)
	}
	h := strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if !scpHostRe.MatchString(h) && !scpHostRe.MatchString("["+h+"]") || strings.Count(h, ":") == 1 || strings.Contains(h, "%") {
		return fmt.Errorf("%q must be a host name or IPv6 address, with no port (forge.ssh.public_port is the port) and no zone", host)
	}
	return nil
}

var (
	// sshUserRe is the users an SSH clone address may name: "git", and "git+<label>" for an Organization (the label is
	// the shape of an Organization's handle).
	sshUserRe = regexp.MustCompile(`^git(\+[a-z][a-z0-9-]{1,30}[a-z0-9])?$`)
	// scpHostRe is the host of the short "host:path" form of an address: a name (with "_" as real hosts have) or a
	// bracketed IPv6 literal.
	scpHostRe = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*|\[[0-9A-Fa-f:.]+\])$`)
	// scpPathRe is its path: letters (any script), digits and the punctuation real hosts use, "%" escapes included.
	// No "@" or ":" (so a path cannot hide a user, password or second host), no query or fragment, no quote.
	scpPathRe = regexp.MustCompile(`^[\p{L}\p{N}._~/+%,=-]+$`)
)

var (
	errCredentials = fmt.Errorf("%w: repository: a clone address must not carry credentials", ErrInvalid)
	errUser        = fmt.Errorf("%w: repository: a clone address may only name the user git (or git+<organization> for an Organization)", ErrInvalid)
	// errBad never repeats the address: it may hold a password.
	errBad = fmt.Errorf("%w: repository: a clone address is not a valid address", ErrInvalid)
)

func control(r rune) bool { return r < 0x20 || r == 0x7f }

// validCloneAddress checks one stored clone address. ssh says it is the SSH field, which is an ssh:// URL (what hosting
// stores) or, when scp is set, the short "[git@]host:path" form (what a watched plain Git project keeps). Nothing may
// carry a password or a user other than git, and nothing may smuggle an option or another argument into a later git
// command, whether written out or hidden in a percent escape.
func validCloneAddress(a string, ssh, scp bool) error {
	if a == "" {
		return nil
	}
	if strings.HasPrefix(a, "-") || strings.ContainsFunc(a, func(r rune) bool { return r <= ' ' || control(r) || r == '\\' }) || strings.ContainsAny(a, "?#") {
		return errBad
	}
	if ssh && !strings.Contains(a, "://") {
		if !scp {
			return errBad
		}
		user, rest := "", a
		if at := strings.Index(a, "@"); at >= 0 {
			user, rest = a[:at], a[at+1:]
		}
		host, path, ok := strings.Cut(rest, ":")
		if strings.HasPrefix(rest, "[") { // an IPv6 host: the path starts after its closing bracket
			if j := strings.Index(rest, "]:"); j >= 0 {
				host, path, ok = rest[:j+1], rest[j+2:], true
			}
		}
		if !ok || !scpHostRe.MatchString(host) || !scpPathRe.MatchString(path) || strings.HasPrefix(path, "-") || dotdot(path) {
			return errBad
		}
		if strings.Contains(user, ":") {
			return errCredentials
		}
		if user != "" && !sshUserRe.MatchString(user) {
			return errUser
		}
		return nil
	}
	u, err := url.Parse(a)
	if err != nil || u.Hostname() == "" || strings.HasPrefix(u.Hostname(), "-") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		dotdot(u.Path) || strings.ContainsFunc(u.Path+u.Hostname(), control) ||
		(ssh && u.Scheme != "ssh") || (!ssh && u.Scheme != "http" && u.Scheme != "https") {
		return errBad
	}
	if u.User != nil {
		if _, pw := u.User.Password(); pw || !ssh {
			return errCredentials
		}
		if !sshUserRe.MatchString(u.User.Username()) {
			return errUser
		}
	}
	return nil
}

func dotdot(p string) bool {
	for _, s := range strings.Split(p, "/") {
		if s == ".." {
			return true
		}
	}
	return false
}

// Validate checks the clone addresses of a hosted repository before they are stored: URLs only, as hosting makes them.
func (c CloneAddresses) Validate() error { return c.validate(false) }

// ValidateWatched is Validate for a repository that is only watched (a plain Git project), whose SSH address may also
// be the short "[git@]host:path" form, kept as strictly as the URL form. Hosted repositories never take it.
func (c CloneAddresses) ValidateWatched() error { return c.validate(true) }

func (c CloneAddresses) validate(scp bool) error {
	if err := validCloneAddress(c.HTTPS, false, false); err != nil {
		return err
	}
	return validCloneAddress(c.SSH, true, scp)
}
