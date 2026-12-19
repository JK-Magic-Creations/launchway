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

	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// testSecret is an obviously fake value; the tests look for it everywhere git could show it.
const testSecret = "test-only-not-a-secret"

// testHost is the host every test credential may be sent to.
const testHost = "git.example.invalid"

// inlineFor is an inline store that holds the values.
func inlineFor(values map[string]string) secrets.InlineReader {
	return secrets.InlineReader{Values: values}
}

// toTestHost is the credential's own list in the tests that do not test the list: the one host.
func toTestHost(cred string) Auth { return Auth{Credential: cred, Hosts: []string{testHost}} }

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
	c := newClient(t, r, map[string]secrets.Reader{"inline": inlineFor(map[string]string{"deploy": testSecret})})
	src := Source{URL: "https://git.example.invalid/acme/app.git", Ref: "main", Auth: toTestHost("inline:deploy")}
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
	c := newClient(t, r, map[string]secrets.Reader{"inline": inlineFor(map[string]string{"deploy": testSecret})})
	src := Source{URL: "https://git.example.invalid/acme/app.git", Ref: "main", Auth: Auth{Credential: "inline:deploy", User: "bot", Hosts: []string{testHost}}}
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
	c := newClient(t, r, map[string]secrets.Reader{"inline": inlineFor(map[string]string{"deploy": testSecret})})
	src := Source{URL: "https://git.example.invalid/acme/app.git", Ref: "main", Auth: toTestHost("inline:deploy")}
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
	c := newClient(t, credentialRunner(t), map[string]secrets.Reader{"inline": inlineFor(map[string]string{"four": "abcd"})})
	cmds, err := c.session(context.Background(), Source{URL: "https://" + testHost + "/a.git", Auth: toTestHost("inline:four")})
	if err != nil || cmds == nil {
		t.Fatalf("a four-character credential is accepted: %v", err)
	}
}

func TestAClearCredentialRefusalRunsNoCommand(t *testing.T) {
	inline := map[string]secrets.Reader{"inline": inlineFor(map[string]string{"deploy": testSecret, "two": "line-one\nline-two", "nul": "ab\x00cd", "empty": "", "short": "abc"})}
	cases := []struct {
		name      string
		url       string
		cred      string
		resolvers map[string]secrets.Reader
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
		{"a NUL byte", "https://git.example.invalid/a.git", "inline:nul", inline, ErrNoCredential},
		{"empty value", "https://git.example.invalid/a.git", "inline:empty", inline, ErrNoCredential},
		{"missing value", "https://git.example.invalid/a.git", "inline:none", inline, ErrNoCredential},
		{"value shorter than the mask", "https://git.example.invalid/a.git", "inline:short", inline, ErrShortCredential},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := credentialRunner(t)
			c := newClient(t, r, tc.resolvers)
			_, err := c.Clone(context.Background(), Source{URL: tc.url, Ref: "main", Auth: Auth{Credential: tc.cred, Hosts: []string{testHost}}}, filepath.Join(t.TempDir(), "ws"), Checkout{})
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

func TestTheClientNeedsItsRunnerProgramAndScratch(t *testing.T) {
	if _, err := New(context.Background(), Config{Program: testGit, Scratch: t.TempDir()}); err == nil {
		t.Fatal("no runner is refused")
	}
	if _, err := New(context.Background(), Config{Runner: execRunner{}, Scratch: t.TempDir()}); err == nil {
		t.Fatal("no program is refused")
	}
	if _, err := New(context.Background(), Config{Runner: execRunner{}, Program: testGit}); err == nil {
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

// countingStore is a reader that counts the reads of a value. hosts is the credential's own list for a clone through it.
type countingStore struct {
	inner secrets.Reader
	hosts []string
	reads int
}

func (s *countingStore) Read(ctx context.Context, key, field string) (string, error) {
	s.reads++
	return s.inner.Read(ctx, key, field)
}

// TestACredentialIsRefusedForAHostItIsNotBoundTo: a credential for host A, offered for host B, is refused before its value is read
// and before any command runs. A credential with no host listed goes nowhere, and a port that is not listed is another host.
func TestACredentialIsRefusedForAHostItIsNotBoundTo(t *testing.T) {
	store := &countingStore{inner: inlineFor(map[string]string{"deploy": testSecret})}
	bound := []string{testHost, "other.example.invalid:8443"}
	cases := []struct {
		name  string
		url   string
		hosts []string
		want  error
	}{
		{"another host", "https://attacker.example.invalid/x.git", bound, ErrCredentialHost},
		{"a subdomain of the host", "https://evil." + testHost + "/x.git", bound, ErrCredentialHost},
		{"the host on another port", "https://" + testHost + ":8443/x.git", bound, ErrCredentialHost},
		{"a credential with no hosts", "https://" + testHost + "/x.git", nil, ErrCredentialHost},
		{"the listed host", "https://" + testHost + "/x.git", bound, nil},
		{"the listed host in capitals", "https://GIT.Example.Invalid:443/x.git", bound, nil},
		{"the listed host and port", "https://other.example.invalid:8443/x.git", bound, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := credentialRunner(t)
			store.reads = 0
			c := newClient(t, r, map[string]secrets.Reader{"inline": store})
			_, err := c.Clone(context.Background(), Source{URL: tc.url, Ref: "main", Auth: Auth{Credential: "inline:deploy", Hosts: tc.hosts}}, filepath.Join(t.TempDir(), "ws"), Checkout{})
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

// cloneWith runs a clone of the address with the credential, against a store that counts reads, and returns the error, the commands
// that ran and the reads.
func cloneWith(t *testing.T, store *countingStore, addr string) ([]Command, int, error) {
	t.Helper()
	r := credentialRunner(t)
	c := newClient(t, r, map[string]secrets.Reader{"inline": store})
	_, err := c.Clone(context.Background(), Source{URL: addr, Ref: "main", Auth: Auth{Credential: "inline:deploy", Hosts: store.hosts}}, filepath.Join(t.TempDir(), "ws"), Checkout{})
	return r.calls(), store.reads, err
}

func storeFor(entries ...string) *countingStore {
	return &countingStore{inner: inlineFor(map[string]string{"deploy": testSecret}), hosts: entries}
}

// TestACredentialIsBoundToAPathPrefix: an entry with a prefix covers the prefix and what is under it at a segment boundary, and an
// address whose path can be read two ways is refused and not normalized. Every refusal comes before the value is read.
func TestACredentialIsBoundToAPathPrefix(t *testing.T) {
	const base = "https://" + testHost + ":8443"
	entry := testHost + ":8443/team/app"
	cases := []struct {
		name string
		url  string
		want error
	}{
		{"under the prefix", base + "/team/app/x.git", nil},
		{"the prefix itself", base + "/team/app", nil},
		{"deeper under the prefix", base + "/team/app/a/b.git", nil},
		{"a sibling with the same string prefix", base + "/team/app-evil/x.git", ErrCredentialHost},
		{"a longer name", base + "/team/application", ErrCredentialHost},
		{"the same name with a suffix", base + "/team/app.git", ErrCredentialHost},
		{"another repository of the host", base + "/team/other.git", ErrCredentialHost},
		{"the parent", base + "/team", ErrCredentialHost},
		{"no path", base, ErrCredentialHost},
		{"another case in the path", base + "/TEAM/app/x.git", ErrCredentialHost},
		{"a dot-dot segment", base + "/team/app/../other/x.git", ErrCredentialPath},
		{"a dot segment", base + "/team/app/./x.git", ErrCredentialPath},
		{"an encoded dot-dot", base + "/team/app/%2e%2e/other/x.git", ErrCredentialPath},
		{"an encoded slash", base + "/team/app%2fx.git", ErrCredentialPath},
		{"an encoded slash in capitals", base + "/team%2Fapp/x.git", ErrCredentialPath},
		{"an encoded backslash", base + "/team/app%5cx.git", ErrCredentialPath},
		{"a backslash", base + `/team/app\x.git`, ErrCredentialPath},
		{"a double slash", base + "//team/app/x.git", ErrCredentialPath},
		{"a double slash inside", base + "/team//app/x.git", ErrCredentialPath},
		{"one trailing slash", base + "/team/app/", nil},
		{"two trailing slashes", base + "/team/app//", ErrCredentialPath},
		{"an encoded percent", base + "/team/app/a%25b.git", ErrCredentialPath},
		{"an encoded space", base + "/team/app/my%20app.git", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := storeFor(entry)
			cmds, reads, err := cloneWith(t, store, tc.url)
			if tc.want == nil {
				if errors.Is(err, ErrCredentialHost) || errors.Is(err, ErrCredentialPath) {
					t.Fatalf("an address under the prefix is accepted: %v", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("refused with %v, want %v", err, tc.want)
			}
			if reads != 0 || len(cmds) != 0 {
				t.Fatalf("the value was read %d times and %d commands ran", reads, len(cmds))
			}
		})
	}
}

// TestTheHeaderIsScopedToTheEntrysPrefix: git itself sends the header only under the prefix, so a submodule on the same host outside the
// prefix gets none. The test reads the config the child is given.
func TestTheHeaderIsScopedToTheEntrysPrefix(t *testing.T) {
	cmds, _, err := cloneWith(t, storeFor(testHost+":8443/team/app", testHost+"/wide"), "https://"+testHost+":8443/team/app/x.git")
	if err == nil || len(cmds) == 0 {
		t.Fatalf("the scripted origin refuses the clone after the check: %v", err)
	}
	if _, ok := configValue(cmds[0].Env, "http.https://"+testHost+":8443/team/app/.extraHeader"); !ok {
		t.Fatalf("the header is scoped to the entry's address with its prefix: %v", cmds[0].Env)
	}
	for _, kv := range cmds[0].Env {
		if strings.Contains(kv, ".extraHeader") && !strings.Contains(kv, "/team/app/.extraHeader") {
			t.Fatalf("no header is scoped wider than the prefix: %s", kv)
		}
	}
	cmds, _, err = cloneWith(t, storeFor(testHost), "https://"+testHost+"/any/x.git")
	if err == nil || len(cmds) == 0 {
		t.Fatalf("the scripted origin refuses the clone after the check: %v", err)
	}
	if _, ok := configValue(cmds[0].Env, "http.https://"+testHost+"/.extraHeader"); !ok {
		t.Fatal("an entry without a prefix is the whole host, as before")
	}
}

func TestTheMostSpecificMatchingEntryScopesTheHeader(t *testing.T) {
	cmds, _, err := cloneWith(t, storeFor(testHost, testHost+"/team"), "https://"+testHost+"/team/x.git")
	if err == nil || len(cmds) == 0 {
		t.Fatalf("the scripted origin refuses the clone after the check: %v", err)
	}
	if _, ok := configValue(cmds[0].Env, "http.https://"+testHost+"/team/.extraHeader"); !ok {
		t.Fatalf("the narrower entry scopes the header: %v", cmds[0].Env)
	}
}

func TestIPv6LiteralsAreBoundLikeHosts(t *testing.T) {
	cases := []struct {
		name  string
		entry string
		url   string
		want  error
	}{
		{"with a port", "[2001:db8::1]:8443", "https://[2001:db8::1]:8443/x.git", nil},
		{"without a port", "[2001:db8::1]", "https://[2001:db8::1]/x.git", nil},
		{"with a prefix", "[2001:db8::1]:8443/team", "https://[2001:db8::1]:8443/team/x.git", nil},
		{"another port", "[2001:db8::1]:8443", "https://[2001:db8::1]/x.git", ErrCredentialHost},
		{"another address", "[2001:db8::1]", "https://[2001:db8::2]/x.git", ErrCredentialHost},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := storeFor(tc.entry)
			cmds, reads, err := cloneWith(t, store, tc.url)
			if tc.want == nil {
				if err == nil || len(cmds) == 0 {
					t.Fatalf("the literal is accepted and reaches git: %v", err)
				}
				return
			}
			if !errors.Is(err, tc.want) || reads != 0 || len(cmds) != 0 {
				t.Fatalf("refused with %v before any read, got reads %d, commands %d", err, reads, len(cmds))
			}
		})
	}
}

func TestATrailingDotHostIsRefused(t *testing.T) {
	cmds, reads, err := cloneWith(t, storeFor(testHost), "https://"+testHost+"./x.git")
	if !errors.Is(err, ErrCredentialHost) || reads != 0 || len(cmds) != 0 {
		t.Fatalf("a host with a trailing dot is another host: %v (reads %d)", err, reads)
	}
}

func TestAnAddressWithAUserNameAndACredentialIsRefusedBeforeTheRead(t *testing.T) {
	cmds, reads, err := cloneWith(t, storeFor(testHost, "evil.example.invalid"), "https://"+testHost+"@evil.example.invalid/x.git")
	if !errors.Is(err, ErrURL) || reads != 0 || len(cmds) != 0 {
		t.Fatalf("user information is refused before the value is read: %v (reads %d)", err, reads)
	}
}

func TestAFileStoreCredentialIsBoundEndToEnd(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "deploy"), []byte(testSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := secrets.FileReader{Dir: dir}
	for _, addr := range []string{"https://attacker.example.invalid/acme/x.git", "https://" + testHost + "/other/x.git"} {
		r := credentialRunner(t)
		c := newClient(t, r, map[string]secrets.Reader{"file": store})
		_, err := c.Clone(context.Background(), Source{URL: addr, Ref: "main", Auth: Auth{Credential: "file:deploy", Hosts: []string{testHost + "/acme"}}}, filepath.Join(t.TempDir(), "ws"), Checkout{})
		if !errors.Is(err, ErrCredentialHost) || len(r.calls()) != 0 {
			t.Fatalf("%s is refused before any command: %v", addr, err)
		}
	}
	r := credentialRunner(t)
	c := newClient(t, r, map[string]secrets.Reader{"file": store})
	_, err := c.Clone(context.Background(), Source{URL: "https://" + testHost + "/acme/x.git", Ref: "main", Auth: Auth{Credential: "file:deploy", Hosts: []string{testHost + "/acme"}}}, filepath.Join(t.TempDir(), "ws"), Checkout{})
	if err == nil || len(r.calls()) == 0 || !slicesContain(r.calls()[0].Env, "GIT_CONFIG_VALUE_1=Authorization: Bearer "+testSecret) {
		t.Fatalf("the bound address reaches git with the header: %v", err)
	}
}

func TestPlainHTTPIsAllowedToGitOnlyWhenTheSourceOptsIn(t *testing.T) {
	for _, allow := range []bool{false, true} {
		r := credentialRunner(t)
		c := newClient(t, r, nil)
		if _, err := c.Clone(context.Background(), Source{URL: "https://" + testHost + "/a.git", Ref: "main", AllowHTTP: allow}, filepath.Join(t.TempDir(), "ws"), Checkout{}); err == nil {
			t.Fatal("the clone is refused")
		}
		want, other := "protocol.http.allow=never", "protocol.http.allow=always"
		if allow {
			want, other = other, want
		}
		if !allArgsHas(r.calls(), want) || allArgsHas(r.calls(), other) {
			t.Fatalf("with AllowHTTP %v git is given %s: %s", allow, want, allArgs(r.calls()))
		}
	}
}

func TestTheOriginAddressComesAfterADoubleDashInRemoteAdd(t *testing.T) {
	const sha = "9f8e7d6c5b4a39281706f5e4d3c2b1a098765432"
	r := &recorder{next: scripted(func(c Command) error {
		if subcommand(c) == "ls-remote" {
			_, err := c.Stdout.Write([]byte(sha + "\trefs/heads/main\n"))
			return err
		}
		if subcommand(c) == "init" {
			return nil
		}
		return errors.New("exit status 1")
	})}
	c := newClient(t, r, nil)
	if _, err := c.Clone(context.Background(), Source{URL: "-oops", Ref: sha}, filepath.Join(t.TempDir(), "ws"), Checkout{}); err == nil {
		t.Fatal("the scripted git stops after remote add")
	}
	for _, cmd := range r.calls() {
		if subcommand(cmd) == "remote" {
			n := len(cmd.Args)
			if n < 3 || cmd.Args[n-3] != "--" || cmd.Args[n-2] != "origin" || cmd.Args[n-1] != "-oops" {
				t.Fatalf("remote add puts -- before the name and the address: %v", cmd.Args)
			}
			return
		}
	}
	t.Fatalf("remote add did not run: %s", allArgs(r.calls()))
}

func TestTheGitProgramMustBeAnAbsolutePath(t *testing.T) {
	_, err := New(context.Background(), Config{Runner: execRunner{}, Program: "git", Scratch: t.TempDir()})
	if !errors.Is(err, ErrProgram) {
		t.Fatalf("a relative program is refused: %v", err)
	}
	_, err = New(context.Background(), Config{Runner: execRunner{}, Program: "./bin/git", Scratch: t.TempDir()})
	if !errors.Is(err, ErrProgram) {
		t.Fatalf("a program under the working directory is refused: %v", err)
	}
}

// TestASubmoduleOnTheCredentialsHostKeepsTheCredentialsScope: a submodule on the origin's host is held to the rules of the origin's
// address. Its path must be plain, and it must be under the prefix the header is keyed to. Each refusal comes before any command and
// does not read the value again.
func TestASubmoduleOnTheCredentialsHostKeepsTheCredentialsScope(t *testing.T) {
	const base = "https://" + testHost
	cases := []struct {
		name string
		sub  string
		want error
	}{
		{"an encoded slash that climbs", base + "/team/app/x%2F..%2F..%2Fevil.git", ErrCredentialPath},
		{"an encoded dot", base + "/team/app/%2e%2e/evil.git", ErrCredentialPath},
		{"a dot-dot segment", base + "/team/app/../evil.git", ErrCredentialPath},
		{"a sibling repository outside the prefix", base + "/team/other.git", ErrSubmoduleScope},
		{"a relative ../other.git resolved by git against the origin", base + "/team/other.git", ErrSubmoduleScope},
		{"the same string prefix", base + "/team/app-evil/x.git", ErrSubmoduleScope},
		{"under the prefix", base + "/team/app/lib.git", nil},
		{"the prefix itself", base + "/team/app", nil},
		{"another host on the list", "https://libs.example.invalid/x/lib.git", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := storeFor(testHost + "/team/app")
			r := credentialRunner(t)
			c := newClient(t, r, map[string]secrets.Reader{"inline": store})
			s, err := c.session(context.Background(), Source{URL: base + "/team/app/repo.git",
				Auth: Auth{Credential: "inline:deploy", Hosts: store.hosts}, SubmoduleHosts: []string{"libs.example.invalid"}})
			if err != nil {
				t.Fatal(err)
			}
			readsBefore := store.reads
			err = s.checkSubmoduleURL(tc.sub)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("accepted: %v", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("refused with %v, want %v", err, tc.want)
			}
			if store.reads != readsBefore || len(r.calls()) != 0 {
				t.Fatalf("the value was read again or a command ran: reads %d to %d, commands %d", readsBefore, store.reads, len(r.calls()))
			}
		})
	}
}

// TestASubmoduleUnderThePrefixIsUnderTheHeadersKey: the key the header is given is the entry's prefix, so git itself sends it to a
// submodule under the prefix and to nothing outside.
func TestASubmoduleUnderThePrefixIsUnderTheHeadersKey(t *testing.T) {
	store := storeFor(testHost + "/team/app")
	c := newClient(t, credentialRunner(t), map[string]secrets.Reader{"inline": store})
	s, err := c.session(context.Background(), Source{URL: "https://" + testHost + "/team/app/repo.git", Auth: Auth{Credential: "inline:deploy", Hosts: store.hosts}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := configValue(s.env, "http.https://"+testHost+"/team/app/.extraHeader"); !ok {
		t.Fatal("the header is keyed to the prefix")
	}
	if err := s.checkSubmoduleURL("https://" + testHost + "/team/app/lib.git"); err != nil {
		t.Fatalf("a submodule under the key is accepted: %v", err)
	}
}

// layerClient is a client over a layer the test made, for the tests of the Station's ceiling.
func layerClient(t *testing.T, r Runner, layer *secrets.Layer) *Client {
	t.Helper()
	c, err := New(context.Background(), Config{Runner: versioned{next: r}, Program: testGit, Scratch: t.TempDir(), Secrets: layer, AllowLocal: true})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestTheStationsCeilingNarrowsWhereAGitCredentialGoes: the credential's own list allows the whole host, the Station's ceiling only one
// path under it. An address outside the ceiling is refused before the value is read and before any command, and the header for one
// inside is keyed to the ceiling's prefix.
func TestTheStationsCeilingNarrowsWhereAGitCredentialGoes(t *testing.T) {
	ceiling, err := secrets.NewCeiling([]secrets.Rule{{Stores: []string{"inline"}, Keys: []string{"deploy"}, Uses: []secrets.Use{secrets.UseGit}, Hosts: []string{testHost + "/acme"}}})
	if err != nil {
		t.Fatal(err)
	}
	store := &countingStore{inner: inlineFor(map[string]string{"deploy": testSecret})}
	run := func(path string) (*recorder, error) {
		r := credentialRunner(t)
		c := layerClient(t, r, secrets.NewLayer(map[string]secrets.Reader{"inline": store}, ceiling))
		_, err := c.Clone(context.Background(), Source{URL: "https://" + testHost + path, Ref: "main", Auth: toTestHost("inline:deploy")}, filepath.Join(t.TempDir(), "ws"), Checkout{})
		return r, err
	}
	r, runErr := run("/other/x.git")
	if !errors.Is(runErr, secrets.ErrNotAllowed) || store.reads != 0 || len(r.calls()) != 0 {
		t.Fatalf("outside the ceiling: %v, reads %d, commands %d", runErr, store.reads, len(r.calls()))
	}
	r, runErr = run("/acme/x.git")
	if runErr == nil || len(r.calls()) == 0 {
		t.Fatalf("inside the ceiling the clone reaches git: %v", runErr)
	}
	if _, ok := configValue(r.calls()[0].Env, "http.https://"+testHost+"/acme/.extraHeader"); !ok {
		t.Fatalf("the header is keyed to the ceiling's prefix: %v", r.calls()[0].Env)
	}
}

func TestACredentialWithNoStoreLayerIsRefusedBeforeAnyCommand(t *testing.T) {
	r := credentialRunner(t)
	c := layerClient(t, r, nil)
	_, err := c.Clone(context.Background(), Source{URL: "https://" + testHost + "/a.git", Ref: "main", Auth: toTestHost("inline:deploy")}, filepath.Join(t.TempDir(), "ws"), Checkout{})
	if !errors.Is(err, ErrUnknownStore) || len(r.calls()) != 0 {
		t.Fatalf("no layer, no credential: %v, commands %d", err, len(r.calls()))
	}
}

// A credential limited to a repository, a branch and an event is read only for the run that Auth names.
func TestACredentialLimitedToARunIsReadOnlyForThatRun(t *testing.T) {
	ceiling, err := secrets.NewCeiling([]secrets.Rule{{Stores: []string{"inline"}, Keys: []string{"deploy"}, Uses: []secrets.Use{secrets.UseGit}, Hosts: []string{"*"},
		Repositories: []string{"acme/app"}, Branches: []string{"main"}, Events: []string{secrets.EventPush}}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(context.Background(), Config{Runner: versioned{next: credentialRunner(t)}, Program: testGit, Scratch: t.TempDir(),
		Secrets: secrets.NewLayer(map[string]secrets.Reader{"inline": inlineFor(map[string]string{"deploy": testSecret})}, ceiling), AllowLocal: true})
	if err != nil {
		t.Fatal(err)
	}
	src := func(a Auth) Source {
		a.Credential, a.Hosts = "inline:deploy", []string{testHost}
		return Source{URL: "https://git.example.invalid/acme/app.git", Ref: "main", Auth: a}
	}
	if _, err = c.session(context.Background(), src(Auth{Repository: "acme/app", Branch: "main", Event: "push"})); err != nil {
		t.Fatalf("the run the rule names: %v", err)
	}
	for name, a := range map[string]Auth{
		"no run":         {},
		"another branch": {Repository: "acme/app", Branch: "dev", Event: "push"},
		"another event":  {Repository: "acme/app", Branch: "main", Event: "manual"},
		"another repo":   {Repository: "acme/other", Branch: "main", Event: "push"},
	} {
		if _, err = c.session(context.Background(), src(a)); err == nil {
			t.Errorf("%s was allowed", name)
		}
	}
}
