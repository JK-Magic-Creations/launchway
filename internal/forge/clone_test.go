package forge

import (
	"errors"
	"strings"
	"testing"
)

func TestSSHClonePrefixOmitsPort22(t *testing.T) {
	for _, c := range []struct {
		host string
		port int
		want string
	}{
		{"git.example.com", 22, "ssh://git@git.example.com/"},
		{"git.example.com", 2222, "ssh://git@git.example.com:2222/"},
		{"2001:db8::1", 22, "ssh://git@[2001:db8::1]/"},
		{"2001:db8::1", 2222, "ssh://git@[2001:db8::1]:2222/"},
	} {
		got := SSHClonePrefix(c.host, c.port)
		if got != c.want {
			t.Errorf("%s:%d: %q, want %q", c.host, c.port, got, c.want)
		}
		if err := (CloneAddresses{SSH: got + "ops/web.git"}).Validate(); err != nil {
			t.Errorf("%q: %v", got, err)
		}
	}
}

func TestCloneAddressesValidate(t *testing.T) {
	const creds, user, invalid = "must not carry credentials", "may only name the user git", "is not a valid address"
	for _, c := range []CloneAddresses{
		{},
		{HTTPS: "https://git.example.com/git/ops/web.git"},
		{HTTPS: "http://127.0.0.1:8080/git/ops/web.git", SSH: "ssh://git@git.example.com/ops/web.git"},
		{SSH: "ssh://git@git.example.com:2222/ops/web.git"},
		{SSH: "ssh://git+acme@git.example.com/ops/web.git"},
		{SSH: "ssh://git@[2001:db8::1]:2222/ops/web.git"},
		{SSH: "ssh://git.example.com/ops/web.git"}, // a plain Git project's, user removed
	} {
		if err := c.Validate(); err != nil {
			t.Errorf("%+v: %v", c, err)
		}
	}
	for name, b := range map[string]struct {
		c    CloneAddresses
		want string
	}{
		"https password":         {CloneAddresses{HTTPS: "https://u:p@git.example.com/x.git"}, creds},
		"https user":             {CloneAddresses{HTTPS: "https://git@git.example.com/x.git"}, creds},
		"ssh password":           {CloneAddresses{SSH: "ssh://git:pw@git.example.com/x.git"}, creds},
		"ssh foreign user":       {CloneAddresses{SSH: "ssh://root@git.example.com/x.git"}, user},
		"ssh org user shape":     {CloneAddresses{SSH: "ssh://git+A@git.example.com/x.git"}, user},
		"ssh org user too short": {CloneAddresses{SSH: "ssh://git+a@git.example.com/x.git"}, user},
		"https parse error":      {CloneAddresses{HTTPS: "https://git.example.com:port/x.git"}, invalid},
		"https scheme":           {CloneAddresses{HTTPS: "ftp://git.example.com/x.git"}, invalid},
		"https in ssh":           {CloneAddresses{SSH: "https://git.example.com/x.git"}, invalid},
		"ssh in https":           {CloneAddresses{HTTPS: "ssh://git@git.example.com/x.git"}, invalid},
		"no host":                {CloneAddresses{SSH: "ssh://git@/x.git"}, invalid},
		"option host":            {CloneAddresses{SSH: "ssh://git@-oProxyCommand=x/x.git"}, invalid},
		"option address":         {CloneAddresses{SSH: "-oProxyCommand=x"}, invalid},
		"option https":           {CloneAddresses{HTTPS: "--upload-pack=x"}, invalid},
		"space":                  {CloneAddresses{HTTPS: "https://git.example.com/a b.git"}, invalid},
		"newline":                {CloneAddresses{SSH: "ssh://git@git.example.com/a\nb.git"}, invalid},
		"control":                {CloneAddresses{HTTPS: "https://git.example.com/a\x01b.git"}, invalid},
		"dotdot":                 {CloneAddresses{SSH: "ssh://git@git.example.com/a/../b.git"}, invalid},
		"query":                  {CloneAddresses{HTTPS: "https://git.example.com/x.git?a=b"}, invalid},
		"bare question mark":     {CloneAddresses{SSH: "ssh://git@git.example.com/a?"}, invalid},
		"bare fragment":          {CloneAddresses{SSH: "ssh://git@git.example.com/a#"}, invalid},
		"fragment":               {CloneAddresses{HTTPS: "https://git.example.com/a#x"}, invalid},
		"del":                    {CloneAddresses{SSH: "ssh://git@git.example.com/a\x7fb"}, invalid},
		"backslash":              {CloneAddresses{SSH: "ssh://git@git.example.com/a\\b"}, invalid},
		"decoded newline":        {CloneAddresses{SSH: "ssh://git@git.example.com/a%0a.git"}, invalid},
		"decoded newline https":  {CloneAddresses{HTTPS: "https://git.example.com/a%0d.git"}, invalid},
		"decoded del":            {CloneAddresses{SSH: "ssh://git@git.example.com/a%7f.git"}, invalid},
		"decoded dotdot":         {CloneAddresses{SSH: "ssh://git@git.example.com/a/%2e%2e/b.git"}, invalid},
		"decoded control host":   {CloneAddresses{SSH: "ssh://git@git%0a.example.com/a.git"}, invalid},
		"whole address dash":     {CloneAddresses{SSH: "-ssh://git@git.example.com/a.git"}, invalid},
		"ipv6 short form":        {CloneAddresses{SSH: "git@[2001:db8::1]:ops/web.git"}, invalid},
		"scp form on hosted":     {CloneAddresses{SSH: "git@git.example.com:ops/web.git"}, invalid},
		"scp plain on hosted":    {CloneAddresses{SSH: "git.example.com:ops/web.git"}, invalid},
	} {
		err := b.c.Validate()
		if err == nil || !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), b.want) {
			t.Errorf("%s: %v, want %q", name, err, b.want)
		}
	}
}

// The short host:path form is for watched plain Git projects only, and is held as strictly as the URL form.
func TestWatchedCloneAddressesTakeTheShortForm(t *testing.T) {
	for _, a := range []string{"git.example.com:ops/web.git", "git@git.example.com:ops/web.git", "git+acme@git.example.com:ops/web.git", "ssh://git@git.example.com/x.git"} {
		if err := (CloneAddresses{SSH: a}).ValidateWatched(); err != nil {
			t.Errorf("%q: %v", a, err)
		}
	}
	for _, a := range []string{"root@git.example.com:x.git", "git:pw@git.example.com:x.git", "git@ho st:x.git", "git@host", "git@host:-x", "git@host:a/../b",
		"-oProxyCommand=x:y", "git@-host:x", "git@host:a\nb", "git@host:", "git@git.example.com:x.git?a", "git@git.example.com:x.git#a", "git@host:a\x7fb", "git@host:a\\b", "git@host:a@b/c"} {
		if err := (CloneAddresses{SSH: a}).ValidateWatched(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q accepted: %v", a, err)
		}
	}
}

// What real hosts use in a watched project's short address is accepted: percent escapes, underscores, IPv6 hosts,
// commas, equals signs and non-ASCII letters.
func TestWatchedShortFormTakesWhatRealHostsUse(t *testing.T) {
	for _, a := range []string{"ssh.dev.azure.com:v3/org/My%20Project/repo", "git@my_host.example.com:ops/web.git", "git@[2001:db8::1]:ops/web.git",
		"[2001:db8::1]:ops/web.git", "git@host:a,b=c/d+e~f.git", "git@host:ops/caf\u00e9.git", "ssh://git@[2001:db8::1]:2222/ops/web.git"} {
		if err := (CloneAddresses{SSH: a}).ValidateWatched(); err != nil {
			t.Errorf("%q: %v", a, err)
		}
	}
}

// A rejected address is never repeated in the message, and a wrong user is not called a credential.
func TestCloneAddressMessagesNeverEchoPasswords(t *testing.T) {
	for _, a := range []string{"ssh://git:hunter2@git.example.com/a\x00b.git", "ssh://git:hunter2@git.example.com/a b.git", "ssh://git:hunter2@git.example.com/a/../b.git",
		"ssh://git:hunter2@-host/a.git", "ssh://git:hunter2@git.example.com/x.git"} {
		err := (CloneAddresses{SSH: a}).Validate()
		if err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%q: %v", a, err)
		}
	}
	if err := (CloneAddresses{SSH: "ssh://root@git.example.com/x.git"}).Validate(); err == nil || strings.Contains(err.Error(), "credentials") {
		t.Errorf("a wrong user is called a credential: %v", err)
	}
}

func TestCheckSSHHost(t *testing.T) {
	for _, h := range []string{"git.example.com", "[::1]", "::1", "2001:db8::1", "my_host.example.com"} {
		if err := CheckSSHHost(h, 22); err != nil {
			t.Errorf("%q: %v", h, err)
		}
		if err := CheckSSHHost(h, 2222); err != nil {
			t.Errorf("%q:2222: %v", h, err)
		}
	}
	for _, h := range []string{"host:22", "host:2222", "[::1%eth0]", "fe80::1%eth0", "-host", "ho st", "host/x", "a@b"} {
		if err := CheckSSHHost(h, 22); err == nil {
			t.Errorf("%q accepted", h)
		}
	}
	if got := SSHClonePrefix("[::1]", 22); got != "ssh://git@[::1]/" {
		t.Errorf("brackets: %q", got)
	}
}
