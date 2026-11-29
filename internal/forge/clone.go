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
	h := host
	if port != 22 {
		h = net.JoinHostPort(host, strconv.Itoa(port))
	} else if strings.Contains(host, ":") {
		h = "[" + host + "]" // an IPv6 literal
	}
	return "ssh://git@" + h + "/"
}

var (
	// sshUserRe is the users an SSH clone address may name: "git", and "git+<label>" for an Organization (the label is
	// the shape of an Organization's handle).
	sshUserRe = regexp.MustCompile(`^git(\+[a-z][a-z0-9-]{1,30}[a-z0-9])?$`)
	// scpHostRe is the host of the short "host:path" form of an address.
	scpHostRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)
	// scpPathRe is its path: plain path characters only (no query, fragment, quote or option-like start).
	scpPathRe = regexp.MustCompile(`^[A-Za-z0-9._~/+-]+$`)
)

// validCloneAddress checks one stored clone address. ssh says it is the SSH field, which is an ssh:// URL (what hosting
// stores) or the short "[git@]host:path" form (what a watched plain Git project keeps). Nothing may carry a password or
// a user other than git, and nothing may smuggle an option or another argument into a later git command.
func validCloneAddress(a string, ssh, scp bool) error {
	bad := func() error { return fmt.Errorf("%w: repository: %q is not a valid clone address", ErrInvalid, a) }
	if a == "" {
		return nil
	}
	if strings.HasPrefix(a, "-") || strings.ContainsFunc(a, func(r rune) bool { return r <= ' ' || r == 0x7f || r == '\\' }) {
		return bad()
	}
	if ssh && scp && !strings.Contains(a, "://") {
		user, rest, hasUser := strings.Cut(a, "@")
		if !hasUser {
			user, rest = "", a
		}
		host, path, ok := strings.Cut(rest, ":")
		if !ok || !scpHostRe.MatchString(host) || !scpPathRe.MatchString(path) || strings.HasPrefix(path, "-") || dotdot(path) {
			return bad()
		}
		if user != "" && !sshUserRe.MatchString(user) {
			return fmt.Errorf("%w: repository: a clone address must not carry credentials", ErrInvalid)
		}
		return nil
	}
	u, err := url.Parse(a)
	want := map[bool]string{true: "ssh", false: ""}[ssh]
	if err != nil || u.Hostname() == "" || strings.HasPrefix(u.Hostname(), "-") || u.RawQuery != "" || u.Fragment != "" || dotdot(u.Path) ||
		(ssh && u.Scheme != want) || (!ssh && u.Scheme != "http" && u.Scheme != "https") {
		return bad()
	}
	if u.User != nil {
		if _, pw := u.User.Password(); pw || !ssh || !sshUserRe.MatchString(u.User.Username()) {
			return fmt.Errorf("%w: repository: a clone address must not carry credentials", ErrInvalid)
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
