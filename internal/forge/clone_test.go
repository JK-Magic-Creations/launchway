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
	const creds, invalid = "must not carry credentials", "is not a valid clone address"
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
		"ssh foreign user":       {CloneAddresses{SSH: "ssh://root@git.example.com/x.git"}, creds},
		"ssh org user shape":     {CloneAddresses{SSH: "ssh://git+A@git.example.com/x.git"}, creds},
		"ssh org user too short": {CloneAddresses{SSH: "ssh://git+a@git.example.com/x.git"}, creds},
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
		"-oProxyCommand=x:y", "git@-host:x", "git@host:a\nb", "git@host:", "git@git.example.com:x.git?a"} {
		if err := (CloneAddresses{SSH: a}).ValidateWatched(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q accepted: %v", a, err)
		}
	}
}
