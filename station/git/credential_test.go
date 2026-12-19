package git

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// testSecret is an obviously fake value; the tests look for it everywhere git could show it.
const testSecret = "test-only-not-a-secret"

// testHost is the host every test credential may be sent to.
const testHost = "git.example.invalid"

// inlineFor is an inline store that holds the values and lets each be sent to testHost only.
func inlineFor(values map[string]string) InlineStore {
	allowed := map[string][]string{}
	for name := range values {
		allowed[name] = []string{testHost}
	}
	return InlineStore{Values: values, Allowed: allowed}
}

// listing is what the origin answers to ls-remote in the tests: one branch named main at sha.
const listing = "9f8e7d6c5b4a39281706f5e4d3c2b1a098765432\trefs/heads/main\n"

// credentialRunner answers ls-remote with the listing, and fails every other command with a message that names nothing secret.
// It records every command.
func credentialRunner(t *testing.T) *recorder {
	t.Helper()
	return &recorder{next: scripted(func(c Command) error {
		if subcommand(c) == "ls-remote" {
			_, err := c.Stdout.Write([]byte(listing))
			return err
		}
		if _, err := c.Stderr.Write([]byte("fatal: the origin refused the request\n")); err != nil {
			return err
		}
		return errors.New("exit status 128")
	})}
}

// allArgs returns every argument and working directory of every command, joined, so a test can look for a value in any of them. The
// environment is not in it: the environment is where a value is allowed to be.
func allArgs(cmds []Command) string {
	var b strings.Builder
	for _, c := range cmds {
		b.WriteString(strings.Join(c.Args, " "))
		b.WriteString(" ")
		b.WriteString(c.Dir)
		b.WriteString("\n")
	}
	return b.String()
}

func TestTheValueReachesGitOnlyAsItsChildsEnvironment(t *testing.T) {
	r := credentialRunner(t)
	c := newClient(t, r, map[string]Resolver{"inline": inlineFor(map[string]string{"deploy": testSecret})})
	src := Source{URL: "https://git.example.invalid/acme/app.git", Ref: "main", Auth: Auth{Credential: "inline:deploy"}}
	_, err := c.Clone(context.Background(), src, filepath.Join(t.TempDir(), "ws"), Checkout{})
	if err == nil {
		t.Fatal("the scripted origin refuses the clone")
	}
	cmds := r.calls()
	if len(cmds) < 2 {
		t.Fatalf("expected ls-remote and clone, got %d commands", len(cmds))
	}
	if strings.Contains(allArgs(cmds), testSecret) || strings.Contains(commandOutput(t, err), testSecret) {
		t.Fatal("the value is in no argument, directory, or error")
	}
	for _, cmd := range cmds {
		if strings.Contains(strings.Join(cmd.Args, " "), "git.example.invalid") && strings.Contains(strings.Join(cmd.Args, " "), "://u") {
			t.Fatal("no URL carries a user name")
		}
	}
	if !slicesContain(cmds[0].Env, "GIT_CONFIG_VALUE_1=Authorization: Bearer "+testSecret) && !slicesContain(cmds[0].Env, "GIT_CONFIG_VALUE_0=Authorization: Bearer "+testSecret) {
		t.Fatalf("the child's environment carries the bearer header for the origin: %v", cmds[0].Env)
	}
	if !slicesContain(cmds[0].Env, "GIT_CONFIG_KEY_0=http.followRedirects") && !slicesContain(cmds[0].Env, "GIT_CONFIG_KEY_1=http.followRedirects") {
		t.Fatal("a credentialed source refuses redirects")
	}
	if !slicesContain(cmds[0].Env, "GIT_CONFIG_KEY_1=http.https://git.example.invalid/.extraHeader") &&
		!slicesContain(cmds[0].Env, "GIT_CONFIG_KEY_0=http.https://git.example.invalid/.extraHeader") {
		t.Fatal("the header is scoped to the origin of the URL")
	}
	if !slicesContain(cmds[0].Env, "GIT_ALLOW_PROTOCOL=https") {
		t.Fatal("a credentialed source takes only https")
	}
}

func slicesContain(list []string, s string) bool {
	return slices.Contains(list, s)
}

func TestBasicAuthSendsTheEncodedValueOnlyInTheEnvironment(t *testing.T) {
	r := credentialRunner(t)
	c := newClient(t, r, map[string]Resolver{"inline": inlineFor(map[string]string{"deploy": testSecret})})
	src := Source{URL: "https://git.example.invalid/acme/app.git", Ref: "main", Auth: Auth{Credential: "inline:deploy", User: "bot"}}
	if _, err := c.Clone(context.Background(), src, filepath.Join(t.TempDir(), "ws"), Checkout{}); err == nil {
		t.Fatal("the clone is refused")
	}
	encoded := base64.StdEncoding.EncodeToString([]byte("bot:" + testSecret))
	cmds := r.calls()
	if !slicesContain(cmds[0].Env, "GIT_CONFIG_VALUE_1=Authorization: Basic "+encoded) &&
		!slicesContain(cmds[0].Env, "GIT_CONFIG_VALUE_0=Authorization: Basic "+encoded) {
		t.Fatal("basic authentication is sent in the environment")
	}
	if strings.Contains(allArgs(cmds), encoded) || strings.Contains(allArgs(cmds), testSecret) {
		t.Fatal("neither the value nor its encoding is in an argument")
	}
}

func TestTheValueIsMaskedInWhatGitWrites(t *testing.T) {
	r := &recorder{next: scripted(func(c Command) error {
		if subcommand(c) == "ls-remote" {
			if _, err := c.Stdout.Write([]byte(listing + "echoed " + testSecret + "\n")); err != nil {
				return err
			}
			return nil
		}
		if _, err := c.Stderr.Write([]byte("fatal: leaked " + testSecret + " in the message\n")); err != nil {
			return err
		}
		return errors.New("exit status 128")
	})}
	c := newClient(t, r, map[string]Resolver{"inline": inlineFor(map[string]string{"deploy": testSecret})})
	src := Source{URL: "https://git.example.invalid/acme/app.git", Ref: "main", Auth: Auth{Credential: "inline:deploy"}}
	_, err := c.Clone(context.Background(), src, filepath.Join(t.TempDir(), "ws"), Checkout{})
	if err == nil {
		t.Fatal("the clone fails")
	}
	if strings.Contains(commandOutput(t, err), testSecret) {
		t.Fatalf("the error hides the value: %v", err)
	}
	if !strings.Contains(commandOutput(t, err), "***") {
		t.Fatalf("the error says what was hidden: %v", err)
	}
}

// TestAFourCharacterCredentialIsAccepted: the shortest value that can be hidden in git's output is four characters.
func TestAFourCharacterCredentialIsAccepted(t *testing.T) {
	c := newClient(t, credentialRunner(t), map[string]Resolver{"inline": inlineFor(map[string]string{"four": "abcd"})})
	if v, err := c.resolve(context.Background(), "inline:four"); err != nil || v != "abcd" {
		t.Fatalf("a four-character credential resolves: %q, %v", v, err)
	}
}

func TestAClearCredentialRefusalRunsNoCommand(t *testing.T) {
	inline := map[string]Resolver{"inline": inlineFor(map[string]string{"deploy": testSecret, "two": "a\nb", "empty": "", "short": "abc"})}
	cases := []struct {
		name      string
		url       string
		cred      string
		resolvers map[string]Resolver
		want      error
	}{
		{"user name in the address", "https://u:p@git.example.invalid/a.git", "", nil, ErrURL},
		{"token in the address", "https://git.example.invalid/a.git?token=abc", "", nil, ErrURL},
		{"credential on a local path", "/srv/a.git", "inline:deploy", inline, ErrCredentialScheme},
		{"credential over plain http", "http://git.example.invalid/a.git", "inline:deploy", inline, ErrCredentialScheme},
		{"credential over ssh", "ssh://git.example.invalid/a.git", "inline:deploy", inline, ErrCredentialScheme},
		{"unknown store", "https://git.example.invalid/a.git", "vault:deploy", inline, ErrUnknownStore},
		{"no scheme", "https://git.example.invalid/a.git", "deploy", inline, ErrNoCredential},
		{"no name", "https://git.example.invalid/a.git", "inline:", inline, ErrNoCredential},
		{"two lines", "https://git.example.invalid/a.git", "inline:two", inline, ErrNoCredential},
		{"empty value", "https://git.example.invalid/a.git", "inline:empty", inline, ErrNoCredential},
		{"missing value", "https://git.example.invalid/a.git", "inline:none", inline, ErrNoCredential},
		{"value shorter than the mask", "https://git.example.invalid/a.git", "inline:short", inline, ErrShortCredential},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := credentialRunner(t)
			c := newClient(t, r, tc.resolvers)
			_, err := c.Clone(context.Background(), Source{URL: tc.url, Ref: "main", Auth: Auth{Credential: tc.cred}}, filepath.Join(t.TempDir(), "ws"), Checkout{})
			if !errors.Is(err, tc.want) {
				t.Fatalf("refused with %v, want %v", err, tc.want)
			}
			if len(r.calls()) != 0 {
				t.Fatalf("no git command ran: %d did", len(r.calls()))
			}
		})
	}
}

func TestAnonymousSourcesHaveNoCredentialSettings(t *testing.T) {
	r := credentialRunner(t)
	c := newClient(t, r, nil)
	if _, err := c.Clone(context.Background(), Source{URL: "https://git.example.invalid/a.git", Ref: "main"}, filepath.Join(t.TempDir(), "ws"), Checkout{}); err == nil {
		t.Fatal("the clone is refused")
	}
	cmds := r.calls()
	if slicesContain(cmds[0].Env, "GIT_ALLOW_PROTOCOL=https") || allArgsHas(cmds, "extraHeader") {
		t.Fatal("an anonymous source sends no header")
	}
	if !allArgsHas(cmds, "protocol.allow=never") || !allArgsHas(cmds, "protocol.https.allow=always") {
		t.Fatal("protocols are an allow-list")
	}
}

func allArgsHas(cmds []Command, s string) bool {
	return strings.Contains(allArgs(cmds), s)
}

// configValue returns the value git is given for key in an environment that Client.env built.
func configValue(env []string, key string) (string, bool) {
	for _, kv := range env {
		name, ok := strings.CutPrefix(kv, "GIT_CONFIG_KEY_")
		if !ok {
			continue
		}
		index, k, ok := strings.Cut(name, "=")
		if !ok || k != key {
			continue
		}
		for _, v := range env {
			if value, ok := strings.CutPrefix(v, "GIT_CONFIG_VALUE_"+index+"="); ok {
				return value, true
			}
		}
	}
	return "", false
}

// TestPinnedSourcesDoNotFollowRedirects: a pinned source follows no redirect, anonymous or not, since a redirect could leave the
// pinned address for one that was never checked. An unpinned anonymous source follows none either: git's default would allow https to
// http and a redirect to a private address.
func TestPinnedSourcesDoNotFollowRedirects(t *testing.T) {
	r := credentialRunner(t)
	c := newClient(t, r, nil)
	pinned := Source{URL: "https://git.example.invalid/a.git", Ref: "main", Pin: []string{"git.example.invalid:443:192.0.2.10"}}
	if _, err := c.Clone(context.Background(), pinned, filepath.Join(t.TempDir(), "ws"), Checkout{}); err == nil {
		t.Fatal("the clone is refused")
	}
	if v, ok := configValue(r.calls()[0].Env, "http.followRedirects"); !ok || v != "false" {
		t.Fatalf("an anonymous pinned source follows no redirect: %q, set %v", v, ok)
	}
	plain := credentialRunner(t)
	if _, err := newClient(t, plain, nil).Clone(context.Background(), Source{URL: "https://git.example.invalid/a.git", Ref: "main"}, filepath.Join(t.TempDir(), "ws"), Checkout{}); err == nil {
		t.Fatal("the clone is refused")
	}
	if v, ok := configValue(plain.calls()[0].Env, "http.followRedirects"); !ok || v != "false" {
		t.Fatalf("an unpinned anonymous source follows no redirect either: %q, set %v", v, ok)
	}
}

func TestPinsAreInTheEnvironment(t *testing.T) {
	r := credentialRunner(t)
	c := newClient(t, r, nil)
	src := Source{URL: "https://git.example.invalid/a.git", Ref: "main", Pin: []string{"git.example.invalid:443:192.0.2.10"}}
	if _, err := c.Clone(context.Background(), src, filepath.Join(t.TempDir(), "ws"), Checkout{}); err == nil {
		t.Fatal("the clone is refused")
	}
	if v, ok := configValue(r.calls()[0].Env, "http.curloptResolve"); !ok || v != "git.example.invalid:443:192.0.2.10" {
		t.Fatalf("the pinned address is given to git: %q, set %v", v, ok)
	}
	_, err := c.Clone(context.Background(), Source{URL: "https://git.example.invalid/a.git", Ref: "main", Pin: []string{"a b:443:1.2.3.4"}}, filepath.Join(t.TempDir(), "ws"), Checkout{})
	if !errors.Is(err, ErrPin) {
		t.Fatalf("a pin with a space is refused: %v", err)
	}
	_, err = c.Clone(context.Background(), Source{URL: "https://git.example.invalid/a.git", Ref: "main", Pin: []string{"git.example.invalid:443"}}, filepath.Join(t.TempDir(), "ws"), Checkout{})
	if !errors.Is(err, ErrPin) {
		t.Fatalf("a pin without an address is refused: %v", err)
	}
}

func TestFileStoreReadsOneLineAndNothingOutside(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte(testSecret), 0o600); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, map[string]string{"deploy": testSecret + "\n", "crlf": testSecret + "\r\n"})
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	store := FileStore{Dir: dir}
	ctx := context.Background()
	if v, err := store.Resolve(ctx, "deploy"); err != nil || v != testSecret {
		t.Fatalf("a file's one trailing line break is removed: %q, %v", v, err)
	}
	if v, err := store.Resolve(ctx, "crlf"); err != nil || v != testSecret {
		t.Fatalf("a trailing carriage return is removed too: %q, %v", v, err)
	}
	for _, name := range []string{"../outside", outside, "link", "missing", "sub/../../outside"} {
		if v, err := store.Resolve(ctx, name); err == nil {
			t.Fatalf("%q is refused, got %q", name, v)
		}
	}
}

func TestInlineStoreGivesOnlyWhatItHolds(t *testing.T) {
	store := inlineFor(map[string]string{"deploy": testSecret})
	if v, err := store.Resolve(context.Background(), "deploy"); err != nil || v != testSecret {
		t.Fatalf("the value given is returned: %q, %v", v, err)
	}
	if _, err := store.Resolve(context.Background(), "other"); !errors.Is(err, ErrNoCredential) {
		t.Fatalf("a name it lacks is refused: %v", err)
	}
}

func TestTheClientNeedsItsRunnerProgramAndScratch(t *testing.T) {
	if _, err := New(context.Background(), Config{Program: "git", Scratch: t.TempDir()}); err == nil {
		t.Fatal("no runner is refused")
	}
	if _, err := New(context.Background(), Config{Runner: execRunner{}, Scratch: t.TempDir()}); err == nil {
		t.Fatal("no program is refused")
	}
	if _, err := New(context.Background(), Config{Runner: execRunner{}, Program: "git"}); err == nil {
		t.Fatal("no scratch directory is refused")
	}
}

// TestAUrlWithACredentialInGitsMessageIsRedacted: git can name an address with a user name and password in its own message. The
// address this package clones never has one, but a message that names one is redacted before it is returned.
func TestAUrlWithACredentialInGitsMessageIsRedacted(t *testing.T) {
	r := &recorder{next: scripted(func(c Command) error {
		if subcommand(c) == "ls-remote" {
			if _, err := c.Stdout.Write([]byte(listing)); err != nil {
				return err
			}
			return nil
		}
		if _, err := c.Stderr.Write([]byte("fatal: unable to access 'https://bot:leaked-by-git@git.example.invalid/a.git/'\n")); err != nil {
			return err
		}
		return errors.New("exit status 128")
	})}
	c := newClient(t, r, nil)
	_, err := c.Clone(context.Background(), Source{URL: "https://git.example.invalid/a.git", Ref: "main"}, filepath.Join(t.TempDir(), "ws"), Checkout{})
	if err == nil || strings.Contains(commandOutput(t, err), "leaked-by-git") || !strings.Contains(commandOutput(t, err), "https://***@git.example.invalid") {
		t.Fatalf("the user name and password in git's message are redacted: %v", err)
	}
}

// commandOutput returns what git wrote in a failed command, the only text of a failure that a test may look at. It fails the test when
// the error is not a command's failure.
func commandOutput(t *testing.T, err error) string {
	t.Helper()
	var ce *CommandError
	if !errors.As(err, &ce) {
		t.Fatalf("a git command failed: %v", err)
	}
	return ce.Output
}

// countingStore is a resolver that counts the reads of a value.
type countingStore struct {
	inner Resolver
	reads int
}

func (s *countingStore) Resolve(ctx context.Context, name string) (string, error) {
	s.reads++
	return s.inner.Resolve(ctx, name)
}

func (s *countingStore) Hosts(name string) ([]string, error) { return s.inner.Hosts(name) }

// TestACredentialIsRefusedForAHostItIsNotBoundTo: a credential for host A, offered for host B, is refused before its value is read
// and before any command runs. A credential with no host listed goes nowhere, and a port that is not listed is another host.
func TestACredentialIsRefusedForAHostItIsNotBoundTo(t *testing.T) {
	values := map[string]string{"deploy": testSecret, "unbound": testSecret}
	store := &countingStore{inner: InlineStore{
		Values: values,
		Allowed: map[string][]string{
			"deploy": {testHost, "other.example.invalid:8443"},
		},
	}}
	cases := []struct {
		name string
		url  string
		cred string
		want error
	}{
		{"another host", "https://attacker.example.invalid/x.git", "inline:deploy", ErrCredentialHost},
		{"a subdomain of the host", "https://evil." + testHost + "/x.git", "inline:deploy", ErrCredentialHost},
		{"the host on another port", "https://" + testHost + ":8443/x.git", "inline:deploy", ErrCredentialHost},
		{"a credential with no hosts", "https://" + testHost + "/x.git", "inline:unbound", ErrCredentialHost},
		{"the listed host", "https://" + testHost + "/x.git", "inline:deploy", nil},
		{"the listed host in capitals", "https://GIT.Example.Invalid:443/x.git", "inline:deploy", nil},
		{"the listed host and port", "https://other.example.invalid:8443/x.git", "inline:deploy", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := credentialRunner(t)
			store.reads = 0
			c := newClient(t, r, map[string]Resolver{"inline": store})
			_, err := c.Clone(context.Background(), Source{URL: tc.url, Ref: "main", Auth: Auth{Credential: tc.cred}}, filepath.Join(t.TempDir(), "ws"), Checkout{})
			if tc.want == nil {
				if errors.Is(err, ErrCredentialHost) {
					t.Fatalf("a bound host is accepted: %v", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("refused with %v, want %v", err, tc.want)
			}
			if store.reads != 0 || len(r.calls()) != 0 {
				t.Fatalf("the value was read %d times and %d commands ran", store.reads, len(r.calls()))
			}
		})
	}
}

func TestStoresListTheHostsOfACredential(t *testing.T) {
	file := FileStore{Dir: t.TempDir(), Allowed: map[string][]string{"deploy": {testHost}}}
	if h, err := file.Hosts("deploy"); err != nil || len(h) != 1 || h[0] != testHost {
		t.Fatalf("the file store lists what it was given: %v, %v", h, err)
	}
	if h, err := file.Hosts("other"); err != nil || len(h) != 0 {
		t.Fatalf("a file credential with no entry has no host: %v, %v", h, err)
	}
	inline := InlineStore{Values: map[string]string{"deploy": testSecret}}
	if _, err := inline.Hosts("none"); !errors.Is(err, ErrNoCredential) {
		t.Fatalf("an inline credential that is not held is refused: %v", err)
	}
}

// TestAnAddressPolicyApplies covers the scheme and the plain http rules of the origin.
func TestAnAddressPolicyApplies(t *testing.T) {
	cases := []struct {
		name string
		src  Source
		want error
	}{
		{"plain http without the opt-in", Source{URL: "http://git.example.invalid/a.git", Ref: "main"}, ErrPlainHTTP},
		{"a Windows drive path", Source{URL: "C:/x/a.git", Ref: "main"}, ErrScheme},
		{"a Windows drive path with a backslash", Source{URL: `C:\x\a.git`, Ref: "main"}, ErrScheme},
		{"ssh", Source{URL: "ssh://git.example.invalid/a.git", Ref: "main"}, ErrScheme},
		{"git protocol", Source{URL: "git://git.example.invalid/a.git", Ref: "main"}, ErrScheme},
		{"ext", Source{URL: "ext::sh -c id", Ref: "main"}, ErrScheme},
		{"a pin for another host", Source{URL: "https://git.example.invalid/a.git", Ref: "main", Pin: []string{"other.example.invalid:443:192.0.2.10"}}, ErrOriginNotPinned},
		{"a pin for another port", Source{URL: "https://git.example.invalid/a.git", Ref: "main", Pin: []string{"git.example.invalid:8443:192.0.2.10"}}, ErrOriginNotPinned},
		{"a bad submodule host", Source{URL: "https://git.example.invalid/a.git", Ref: "main", SubmoduleHosts: []string{"a b"}}, ErrSubmoduleHostList},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := credentialRunner(t)
			c := newClient(t, r, nil)
			_, err := c.Clone(context.Background(), tc.src, filepath.Join(t.TempDir(), "ws"), Checkout{})
			if !errors.Is(err, tc.want) {
				t.Fatalf("refused with %v, want %v", err, tc.want)
			}
			if len(r.calls()) != 0 {
				t.Fatalf("no git command ran: %d did", len(r.calls()))
			}
		})
	}
	// With the opt-in, plain http reaches git.
	r := credentialRunner(t)
	c := newClient(t, r, nil)
	if _, err := c.Clone(context.Background(), Source{URL: "http://git.example.invalid/a.git", Ref: "main", AllowHTTP: true}, filepath.Join(t.TempDir(), "ws"), Checkout{}); errors.Is(err, ErrPlainHTTP) || len(r.calls()) == 0 {
		t.Fatalf("a source that opts in reaches git over http: %v", err)
	}
	// A pinned source that pins its own origin is accepted.
	r = credentialRunner(t)
	c = newClient(t, r, nil)
	pinned := Source{URL: "https://git.example.invalid/a.git", Ref: "main", Pin: []string{"git.example.invalid:443:192.0.2.10"}}
	if _, err := c.Clone(context.Background(), pinned, filepath.Join(t.TempDir(), "ws"), Checkout{}); errors.Is(err, ErrOriginNotPinned) || len(r.calls()) == 0 {
		t.Fatalf("a source that pins its origin is accepted: %v", err)
	}
}
