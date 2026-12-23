package git

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jk-magic-creations/launchway-kernel/station/mask"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// session is one source's settings for the git commands that read it: the environment and the -c settings of every child, and the
// masker that hides the credential's value in everything git writes.
type session struct {
	c      *Client
	url    string
	argv   []string
	env    []string
	masker *mask.Masker
	// auth says the source carries a credential.
	auth bool
	// pins are the host pins of the source; a submodule of a pinned source must be on one of them.
	pins []pin
	// credHost and credPrefix are where a credential was keyed: the origin's host and port, and the path prefix of the entry that
	// matched ("" for the whole host). They are set only for a source with a credential.
	credHost   pin
	credPrefix string
	// allowHTTP says the source opted in to plain http, for the origin and for its submodules.
	allowHTTP bool
	// submoduleHosts are the hosts a submodule may be on: the origin's host and port, and the source's allow-list. A source made for a
	// local origin has none, and a submodule that is local is not held to them.
	submoduleHosts []pin
}

// pin is one host pin of a source: the host and the port the origin was checked at.
type pin struct {
	host, port string
}

// target is the commit a ref names, and the branch or tag a shallow clone must fetch to reach it ("" for the remote's HEAD).
type target struct {
	branch string
	sha    string
	kind   RefKind
}

// session builds the settings for a source. The credential is resolved here, and its value goes only into env, as the extraHeader of
// the origin.
func (c *Client) session(ctx context.Context, src Source) (*session, error) {
	u, err := url.Parse(src.URL)
	if err != nil || u.User != nil || hasSecretQuery(u) {
		return nil, ErrURL
	}
	s := &session{c: c, url: src.URL, argv: c.argv(src.AllowHTTP), auth: src.Auth.Credential != "" || src.Auth.Token != "", allowHTTP: src.AllowHTTP}
	if err = s.checkAddress(u, c.cfg.AllowLocal); err != nil {
		return nil, err
	}
	if err = s.checkPins(u, src); err != nil {
		return nil, err
	}
	// A redirect could carry the header to another host, or leave a pinned address for one that was never checked, or lead from https
	// to http or to a private address, so git follows none.
	cfg := []string{"http.followRedirects", "false"}
	if c.cfg.CAFile != "" {
		cfg = append(cfg, "http.sslCAInfo", c.cfg.CAFile)
	}
	allow, masked := "", []string(nil)
	if src.Auth.Credential != "" || src.Auth.Token != "" {
		var credCfg []string
		if allow, s.credPrefix, credCfg, masked, err = c.authSettings(ctx, src.Auth, u); err != nil {
			return nil, err
		}
		s.credHost, _ = hostPort(u)
		cfg = append(cfg, credCfg...)
	}
	for _, p := range src.Pin {
		cfg = append(cfg, "http.curloptResolve", p)
	}
	if s.masker, err = mask.New(masked...); err != nil {
		return nil, err
	}
	s.env = c.env(allow, cfg)
	return s, nil
}

// submoduleHostList is the hosts a submodule may be on: the origin's host and port, then each entry of the source's list.
func submoduleHostList(u *url.URL, extra []string) ([]pin, error) {
	origin, _ := hostPort(u)
	hosts := []pin{origin}
	for _, h := range extra {
		p, ok := parseHost(h, "443")
		if !ok {
			return nil, fmt.Errorf("%w: %q", ErrSubmoduleHostList, h)
		}
		hosts = append(hosts, p)
	}
	return hosts, nil
}

// credentialSettings checks that the credential may go to the address, resolves it, and returns the protocols git is allowed (only
// https, set in the environment: the environment list also overrides protocol.file.allow, so anonymous sources do not use it), the
// path prefix the header is keyed to, the config entries that carry the header, and the values to mask.
func (c *Client) credentialSettings(ctx context.Context, auth Auth, u *url.URL) (allow, prefix string, cfg, masked []string, err error) {
	if u.Host == "" {
		return "", "", nil, nil, ErrURL
	}
	path, err := plainPath(u)
	if err != nil {
		return "", "", nil, nil, err
	}
	store, key, ok := strings.Cut(auth.Credential, ":")
	if !ok || key == "" {
		return "", "", nil, nil, fmt.Errorf("%w: %q is not a store:key reference", ErrNoCredential, auth.Credential)
	}
	if c.cfg.Secrets == nil {
		return "", "", nil, nil, secrets.ErrUnknownStore
	}
	want, _ := hostPort(u)
	// The layer checks the store, the Station's ceiling and the credential's list, and only then reads the value: an address that is
	// not allowed never causes a read.
	grant, err := c.cfg.Secrets.Resolve(ctx, secrets.Request{
		Ref: secrets.Ref{Store: store, Key: key}, Use: secrets.UseGit, Host: want.host, Port: want.port, Path: path, Hosts: auth.Hosts,
		Repository: auth.Repository, Branch: auth.Branch, Event: auth.Event,
	})
	if err != nil {
		return "", "", nil, nil, credentialError(err, auth.Credential)
	}
	// A credential is one header value: a line break would end the header, so a value of several lines is not one.
	if strings.ContainsAny(grant.Value, "\r\n") {
		return "", "", nil, nil, fmt.Errorf("%w: %q", ErrNoCredential, auth.Credential)
	}
	scope := grant.Scope
	// A credential made for this address (a codecommit store) brings its own user name, which holds a session token.
	if grant.User != "" {
		if strings.ContainsAny(grant.User, "\r\n:") {
			return "", "", nil, nil, fmt.Errorf("%w: %q", ErrNoCredential, auth.Credential)
		}
		auth.User = grant.User
	}
	header, masked, err := c.credential(auth, grant.Value)
	if err != nil {
		return "", "", nil, nil, err
	}
	if grant.User != "" {
		masked = append(masked, grant.User)
	}
	// The header is scoped to the entry's address, prefix included, so git itself sends it only under that prefix: a submodule on the
	// same host outside the prefix gets none.
	return "https", scope, []string{"http.https://" + u.Host + scope + "/.extraHeader", header}, masked, nil
}

// checkPins reads the pins of a source and the hosts its submodules may be on, and refuses a pin that leaves the origin to be resolved by git.
func (s *session) checkPins(u *url.URL, src Source) (err error) {
	if s.pins, err = parsePins(src.Pin); err != nil {
		return err
	}
	// A pinned source pins its own origin too: a pin for some other host leaves the origin to be resolved by git.
	if len(s.pins) > 0 && !isLocal(u) && !s.pinned(u) {
		return ErrOriginNotPinned
	}
	if !isLocal(u) {
		s.submoduleHosts, err = submoduleHostList(u, src.SubmoduleHosts)
	}
	return err
}

// authSettings is the settings of the credential of a source, whether it is a reference to the Station's stores or a token the caller holds.
func (c *Client) authSettings(ctx context.Context, auth Auth, u *url.URL) (allow, prefix string, cfg, masked []string, err error) {
	if auth.Token != "" {
		return c.tokenSettings(auth, u)
	}
	return c.credentialSettings(ctx, auth, u)
}

// tokenSettings is credentialSettings for a token the caller holds: there is no store to read and no list to check, so the header is scoped
// to the address itself, its host and port and its path, and git sends it nowhere else. The value is one line of at least four characters,
// as a stored one is, so it can be hidden in git's output.
func (c *Client) tokenSettings(auth Auth, u *url.URL) (allow, prefix string, cfg, masked []string, err error) {
	if u.Host == "" || u.Scheme != "https" || auth.Credential != "" {
		return "", "", nil, nil, ErrURL
	}
	path, err := plainPath(u)
	if err != nil {
		return "", "", nil, nil, err
	}
	switch {
	case path == "":
		return "", "", nil, nil, ErrCredentialPath // a token is for one repository's address, never for a whole host
	case auth.Token == "" || strings.ContainsAny(auth.Token, "\r\n\x00"):
		return "", "", nil, nil, ErrNoCredential
	case len(auth.Token) < 4:
		return "", "", nil, nil, ErrShortCredential
	}
	header, masked, err := c.credential(auth, auth.Token)
	if err != nil {
		return "", "", nil, nil, err
	}
	return "https", path, []string{"http.https://" + u.Host + path + "/.extraHeader", header}, masked, nil
}

// credentialError turns the layer's answer into this package's errors. Every cause the layer gives carries no text from a store; the
// reference is a name and not a secret.
func credentialError(err error, ref string) error {
	switch {
	case errors.Is(err, secrets.ErrNotFound), errors.Is(err, secrets.ErrEmptyValue), errors.Is(err, secrets.ErrNulByte), errors.Is(err, secrets.ErrInvalidReference):
		return fmt.Errorf("%w: %q", ErrNoCredential, ref)
	case errors.Is(err, secrets.ErrTooShort):
		return fmt.Errorf("%w: %q", ErrShortCredential, ref)
	}
	return err
}

// plainPath returns the path of an address that a credential is to be sent to, as "/a/b" or "" for none. An address with a ".." or "."
// segment, an empty segment (a double slash, or more than one trailing slash), a backslash, a NUL, or a percent-encoded slash,
// backslash, dot or percent is refused and not normalized: two readers could take its path differently. Other percent-encoded
// characters, such as %20, are accepted.
func plainPath(u *url.URL) (string, error) {
	lower := strings.ToLower(u.EscapedPath())
	if strings.ContainsAny(u.Path, "\\\x00") || strings.Contains(lower, "%2f") || strings.Contains(lower, "%5c") || strings.Contains(lower, "%2e") {
		return "", ErrCredentialPath
	}
	// Exactly one trailing slash is dropped, so a clone address that ends in a slash has the path without it; a second is an empty
	// segment and is refused below.
	p := u.Path
	if len(p) > 1 {
		p = strings.TrimSuffix(p, "/")
	}
	if p == "" || p == "/" {
		return "", nil
	}
	if !strings.HasPrefix(p, "/") || !secrets.PlainSegments(strings.TrimPrefix(p, "/")) {
		return "", ErrCredentialPath
	}
	return p, nil
}

// hostPort returns the lower-case host and the port of an address, with the port of its scheme when it names none.
func hostPort(u *url.URL) (pin, bool) {
	port := u.Port()
	if port == "" {
		switch u.Scheme {
		case "https":
			port = "443"
		case "http":
			port = "80"
		}
	}
	return pin{host: strings.ToLower(u.Hostname()), port: port}, u.Hostname() != ""
}

// parseHost reads a list entry, "host" or "host:port", with defaultPort for a host alone.
func parseHost(entry, defaultPort string) (pin, bool) {
	host, port, ok := secrets.ParseHostPort(entry, defaultPort)
	return pin{host: host, port: port}, ok
}

// credential resolves the credential of auth into the Authorization header git sends, and returns the values to mask: the secret, and
// with a user name the encoded basic credential.
func (*Client) credential(auth Auth, value string) (string, []string, error) {
	if auth.User == "" {
		return "Authorization: Bearer " + value, []string{value}, nil
	}
	basic := base64.StdEncoding.EncodeToString([]byte(auth.User + ":" + value))
	return "Authorization: Basic " + basic, []string{value, basic}, nil
}

// parsePins checks the host pins of a source, each HOST:PORT:ADDRESS, and returns the host and port of each.
func parsePins(list []string) ([]pin, error) {
	var pins []pin
	for _, p := range list {
		parts := strings.SplitN(p, ":", 3)
		if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" || strings.ContainsAny(p, " \t\r\n\x00") {
			return nil, ErrPin
		}
		pins = append(pins, pin{host: parts[0], port: parts[1]})
	}
	return pins, nil
}

// checkAddress applies the scheme rules to a clone address: a credential goes only to https, and a local repository is refused unless
// local is set.
func (s *session) checkAddress(u *url.URL, local bool) error {
	if s.auth && u.Scheme != "https" {
		return ErrCredentialScheme
	}
	// Every scheme but http and https is refused, and so is a Windows drive path, which parses as a scheme of one letter. An empty
	// scheme is a plain path and file is a local address; both are refused again below unless local repositories are allowed.
	switch u.Scheme {
	case "http", "https", "", "file":
	default:
		return fmt.Errorf("%w: %q", ErrScheme, u.Scheme)
	}
	if isLocal(u) && !local {
		return ErrLocal
	}
	if u.Scheme == "http" && !s.allowHTTP {
		return ErrPlainHTTP
	}
	return nil
}

// isLocal reports whether a clone address names a local repository: a plain path, or a file:// address.
func isLocal(u *url.URL) bool {
	return u.Scheme == "" || u.Scheme == "file"
}

// submodules checks out the submodules of the checkout in dir, and then those of each of them, one level at a time. A level's addresses
// are read after `submodule init` has copied them from .gitmodules and made any relative one absolute, and they are all checked before
// that level is updated.
func (s *session) submodules(ctx context.Context, dir string) error {
	if _, err := s.git(ctx, dir, localTimeout, "submodule", "init"); err != nil {
		return err
	}
	urls, err := s.submoduleURLs(ctx, dir)
	if err != nil {
		return err
	}
	for _, raw := range urls {
		if err = s.checkSubmoduleURL(raw); err != nil {
			return err
		}
	}
	if len(urls) == 0 {
		return nil
	}
	// A .gitmodules entry of the form `update = !command` would run a command: the Station relies on git, at or above the minimum version
	// it enforces (MinVersion), refusing that setting from .gitmodules.
	if _, err = s.git(ctx, dir, networkTimeout, "submodule", "update", "--quiet"); err != nil {
		return err
	}
	links, err := s.gitlinks(ctx, dir)
	if err != nil {
		return err
	}
	for _, link := range links {
		sub := filepath.Join(dir, link)
		// A submodule with no address in .gitmodules is not initialized, so it has no checkout to look into.
		_, err := os.Stat(filepath.Join(sub, ".git"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := s.submodules(ctx, sub); err != nil {
			return err
		}
	}
	return nil
}

// submoduleURLs returns the address of each submodule that the checkout in dir has initialized.
func (s *session) submoduleURLs(ctx context.Context, dir string) ([]string, error) {
	out, err := s.git(ctx, dir, localTimeout, "config", "--local", "-z", "--list")
	if err != nil {
		return nil, err
	}
	var urls []string
	for _, rec := range strings.Split(string(out), "\x00") {
		key, value, _ := strings.Cut(rec, "\n")
		if strings.HasPrefix(key, "submodule.") && strings.HasSuffix(key, ".url") {
			urls = append(urls, value)
		}
	}
	return urls, nil
}

// gitlinks returns the path of each submodule entry in the index of dir.
func (s *session) gitlinks(ctx context.Context, dir string) ([]string, error) {
	out, err := s.git(ctx, dir, localTimeout, "ls-files", "-z", "-s")
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, rec := range strings.Split(string(out), "\x00") {
		meta, p, ok := strings.Cut(rec, "\t")
		if ok && strings.HasPrefix(meta, "160000 ") {
			paths = append(paths, p)
		}
	}
	return paths, nil
}

// checkSubmoduleURL holds a submodule's address to the source's rules, before the submodule is updated: the scheme rules of a clone
// address apply, and under a pinned source the host and port must be pinned.
func (s *session) checkSubmoduleURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || hasSecretQuery(u) {
		return ErrURL
	}
	// A submodule may be local only where the client is made for tests, as the file transport of a submodule is refused otherwise.
	if err := s.checkAddress(u, s.c.fileSubmodules); err != nil {
		return err
	}
	if len(s.pins) > 0 && !s.pinned(u) {
		return ErrSubmoduleHost
	}
	if !isLocal(u) && !s.submoduleAllowed(u) {
		return ErrSubmoduleHost
	}
	return s.checkCredentialScope(u)
}

// checkCredentialScope holds a submodule on the credential's own host and port to the rules of the origin's address: its path must be
// plain, and it must lie inside the prefix the header was keyed to. Git sends the header by its own matching, so a submodule outside
// the prefix would go without it; this refuses it plainly instead, and refuses a path that git and a server could read differently.
func (s *session) checkCredentialScope(u *url.URL) error {
	if !s.auth {
		return nil
	}
	if at, _ := hostPort(u); at != s.credHost {
		return nil
	}
	path, err := plainPath(u)
	if err != nil {
		return err
	}
	if s.credPrefix != "" && path != s.credPrefix && !strings.HasPrefix(path, s.credPrefix+"/") {
		return fmt.Errorf("%w: %q is not under %q", ErrSubmoduleScope, path, s.credPrefix)
	}
	return nil
}

// submoduleAllowed reports whether a submodule's host and port are the origin's or are on the source's allow-list.
func (s *session) submoduleAllowed(u *url.URL) bool {
	want, _ := hostPort(u)
	return slices.Contains(s.submoduleHosts, want)
}

// pinned reports whether the host and port of the address are pinned by the source.
func (s *session) pinned(u *url.URL) bool {
	want, _ := hostPort(u)
	for _, p := range s.pins {
		if strings.EqualFold(p.host, want.host) && p.port == want.port {
			return true
		}
	}
	return false
}

// httpAllow is git's setting for the http protocol: plain http only for a source that opted in.
func httpAllow(allowHTTP bool) string {
	if allowHTTP {
		return "always"
	}
	return "never"
}

// argv is the -c settings every git command takes before its subcommand. They carry no credential. Each one turns off a setting that
// can run a program or change what the workspace gets: a hook, the fsmonitor, a credential helper, an ssh command, a repository's
// own protocol choices. A submodule's file transport is refused unless the client was made for tests.
func (c *Client) argv(allowHTTP bool) []string {
	args := []string{
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "core.fsmonitor=false",
		"-c", "core.askPass=",
		"-c", "credential.helper=",
		"-c", "core.protectNTFS=true",
		"-c", "core.protectHFS=true",
		// Only https and http are allowed by default. A local path is allowed for the origin when the client allows local repositories,
		// and the file transport of a submodule is refused: git allows the file transport only for a command the user runs.
		"-c", "protocol.allow=never",
		"-c", "protocol.https.allow=always",
		"-c", "protocol.http.allow=" + httpAllow(allowHTTP),
		"-c", "protocol.file.allow=user",
		"-c", "protocol.ext.allow=never",
		"-c", "gc.auto=0",
		"-c", "maintenance.auto=false",
		"-c", "advice.detachedHead=false",
		"-c", "transfer.fsckObjects=true",
		"-c", "submodule.recurse=false",
	}
	if c.fileSubmodules {
		args = append(args, "-c", "protocol.file.allow=always")
	}
	return args
}

// env is the whole environment of a git child: nothing is inherited. The config entries (key and value pairs, passed by
// GIT_CONFIG_COUNT) and, with a credential, the allowed protocols are the only settings that vary per source.
func (c *Client) env(allow string, cfg []string) []string {
	env := []string{
		pathEnv,
		"HOME=" + c.home,
		"XDG_CONFIG_HOME=" + c.home + "/.config",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS=/bin/false",
		"SSH_ASKPASS_REQUIRE=never",
		"GIT_PAGER=cat",
		"LC_ALL=C",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_NO_REPLACE_OBJECTS=1",
		fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(cfg)/2),
	}
	if allow != "" {
		env = append(env, "GIT_ALLOW_PROTOCOL="+allow)
	}
	for i := 0; i < len(cfg); i += 2 {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i/2, cfg[i]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i/2, cfg[i+1]))
	}
	return env
}

// git runs git with the arguments in dir. Its standard output is captured, masked, and returned; its standard error is masked and kept
// for an error message. Every error it returns is masked and redacted.
func (s *session) git(ctx context.Context, dir string, timeout time.Duration, args ...string) ([]byte, error) {
	out := &capture{limit: maxOutput, fail: true}
	errOut := &capture{limit: maxStderr}
	stdout := s.masker.Writer(out)
	stderr := s.masker.Writer(errOut)
	err := s.c.cfg.Runner.Run(ctx, Command{
		Program: s.c.cfg.Program,
		Args:    append(slices.Clone(s.argv), args...),
		Env:     s.env,
		Dir:     dir,
		Stdout:  stdout,
		Stderr:  stderr,
		Timeout: timeout,
	})
	err = errors.Join(err, stdout.Flush(), stderr.Flush())
	if err != nil {
		return nil, s.failure(ctx, args[0], err, errOut.buf.Bytes())
	}
	return out.buf.Bytes(), nil
}

// CommandError is a git command that failed. Output is what git wrote to its standard error, with the credential's value masked and
// every URL redacted, and cut to the message's size; it is empty when git wrote nothing. Cause is the runner's own error, which Unwrap
// returns.
type CommandError struct {
	Op     string
	Output string
	Cause  error
	// said is all of Output before its cut. refused reads it, so a refusal near the end of git's message is still seen.
	said string
}

// Error is the message of the failure: the command and what git said.
func (e *CommandError) Error() string {
	if e.Output == "" {
		return "git " + e.Op + " failed"
	}
	return "git " + e.Op + ": " + e.Output
}

// Unwrap returns the runner's error.
func (e *CommandError) Unwrap() error { return e.Cause }

// failure is the error of a git command that failed. A cancelled context is reported as the context's error.
func (s *session) failure(ctx context.Context, op string, err error, stderr []byte) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("git %s: %w", op, ctxErr)
	}
	said := s.diagnostic(stderr)
	return &CommandError{Op: op, Output: cutMessage(said), Cause: err, said: said}
}

// diagnostic is what git wrote to its standard error, with the credential's value and every URL's credential hidden. It is done
// before the message is cut, so a cut cannot leave part of a credential. Text that filled the capture may end inside a URL, so its last
// word is dropped.
func (s *session) diagnostic(stderr []byte) string {
	text := strings.TrimSpace(string(stderr))
	if len(stderr) >= maxStderr {
		text = text[:max(strings.LastIndexAny(text, " \t\r\n"), 0)]
	}
	return s.clean(text)
}

// cutMessage keeps the first maxMessage bytes of text, and no part of a character.
func cutMessage(text string) string {
	if len(text) <= maxMessage {
		return text
	}
	n := maxMessage
	for !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n]
}

// clean hides the credential's value and any credential in a URL.
func (s *session) clean(text string) string {
	return redactURLs(s.masker.Mask(text))
}

// listRefs returns the refs the origin advertises, in the order it lists them.
func (s *session) listRefs(ctx context.Context) ([]ref, error) {
	out, err := s.git(ctx, s.c.home, networkTimeout, "ls-remote", "--", s.url)
	if err != nil {
		return nil, err
	}
	var refs []ref
	for _, line := range strings.Split(string(bytes.TrimSpace(out)), "\n") {
		sha, name, ok := strings.Cut(line, "\t")
		if ok {
			refs = append(refs, ref{name: name, sha: sha})
		}
	}
	return refs, nil
}

// ref is one ref the origin advertises. A peeled tag is listed as "refs/tags/NAME^{}" with the commit it names.
type ref struct {
	name string
	sha  string
}

// resolve finds the commit a ref names. An empty ref is the origin's HEAD, and a commit id is taken as it is: whether the origin holds
// it is checked where it is fetched.
func (s *session) resolve(ctx context.Context, want string) (target, error) {
	if isSHA(want) {
		return target{sha: want, kind: RefCommit}, nil
	}
	refs, err := s.listRefs(ctx)
	if err != nil {
		return target{}, err
	}
	if want == "" {
		for _, r := range refs {
			if r.name == "HEAD" {
				return target{sha: r.sha, kind: RefBranch}, nil
			}
		}
		return target{}, ErrNoRef
	}
	for i, name := range []string{"refs/heads/" + want, "refs/tags/" + want + "^{}", "refs/tags/" + want} {
		for _, r := range refs {
			if r.name == name {
				kind := RefTag
				if i == 0 {
					kind = RefBranch
				}
				return target{branch: want, sha: r.sha, kind: kind}, nil
			}
		}
	}
	return target{}, fmt.Errorf("%w: %q", ErrNoRef, want)
}

// initRepo makes the repository dir, with the origin as its remote. The origin's address is not a credential: a credential is in
// the environment of each command, never in the repository.
func (s *session) initRepo(ctx context.Context, dir string) error {
	if _, err := s.git(ctx, s.c.home, localTimeout, "init", "--quiet", dir); err != nil {
		return err
	}
	_, err := s.git(ctx, dir, localTimeout, "remote", "add", "--", "origin", s.url)
	return err
}

// cloneCommit checks out a commit id that the ref names: the repository is made with the origin, the commit is fetched, and the
// caller checks it out. Only the commit is fetched at depth one; when the origin will not serve it alone, the whole history is fetched,
// and the caller is told so in one line.
func (s *session) cloneCommit(ctx context.Context, dir, sha string, co Checkout) error {
	if err := s.initRepo(ctx, dir); err != nil {
		return err
	}
	fellBack, err := s.fetchCommit(ctx, dir, sha, co.History == HistoryPartial)
	if err != nil {
		return err
	}
	if err := s.commitExists(ctx, dir, sha); err != nil {
		return err
	}
	if fellBack && co.Note != nil {
		if _, err := fmt.Fprintf(co.Note, "git: the origin would not serve commit %s alone, so its whole history was fetched\n", sha); err != nil {
			return err
		}
	}
	return nil
}

// fetchCommit fetches the commit at depth one from the origin. A partial checkout also filters blobs, and an origin that refuses the
// filter is asked without it. When the origin refuses the commit alone, the whole history is fetched instead, and fellBack reports it.
// Any other failure, of the address, the authentication or the network, is returned as it is. A commit the origin does not hold is not
// an error here: commitExists names it.
func (s *session) fetchCommit(ctx context.Context, dir, sha string, filter bool) (bool, error) {
	var first error
	if filter {
		first = s.fetch(ctx, dir, "--depth=1", "--filter=blob:none", "origin", sha)
		if refused(first, "filter") {
			first = s.fetch(ctx, dir, "--depth=1", "origin", sha)
		}
	} else {
		first = s.fetch(ctx, dir, "--depth=1", "origin", sha)
	}
	if first == nil {
		return false, nil
	}
	if !refusedCommit(first) {
		return false, first
	}
	if _, err := s.git(ctx, dir, networkTimeout, "fetch", "--quiet", "--tags", "origin"); err != nil {
		return false, err
	}
	return true, nil
}

// fetch runs a fetch of the origin with the arguments, in dir.
func (s *session) fetch(ctx context.Context, dir string, args ...string) error {
	_, err := s.git(ctx, dir, networkTimeout, append([]string{"fetch", "--quiet", "--no-tags"}, args...)...)
	return err
}

// commitExists fails with ErrNoCommit when the repository does not hold the commit.
func (s *session) commitExists(ctx context.Context, dir, sha string) error {
	if _, err := s.git(ctx, dir, localTimeout, "cat-file", "-e", sha+"^{commit}"); err != nil {
		return fmt.Errorf("%w: %s", ErrNoCommit, sha)
	}
	return nil
}

// refusedCommit reports whether an origin refused a commit the fetch asked for. Git says "unadvertised object" under protocol version 0,
// and "not our ref" under version 2, which refuses a commit the origin does not hold. Git's own refusal settings, uploadpack.allowAnySHA1InWant
// and the others, are not named in these messages, so the messages are what is matched.
func refusedCommit(err error) bool {
	return refused(err, "unadvertised object") || refused(err, "not our ref")
}

// Refused reports whether a command failed because the server refused its credential, or asked for one it was not given: HTTP 401 or
// 403, or git finding no way to ask a person for one.
func Refused(err error) bool {
	return anyOf(err, "authentication failed", "returned error: 401", "returned error: 403", "could not read username", "could not read password")
}

// NoRepository reports whether the server said there is no repository at the address (HTTP 404).
func NoRepository(err error) bool {
	return !Refused(err) && anyOf(err, "' not found", "returned error: 404")
}

// Unreachable reports whether a command failed because the server could not be reached (its name, its address or its certificate) or stopped
// while it answered.
func Unreachable(err error) bool {
	return !Refused(err) && anyOf(err, "could not resolve host", "failed to connect", "couldn't connect", "connection refused", "connection timed out",
		"connection reset", "operation timed out", "empty reply from server", "early eof", "unexpected disconnect", "ssl certificate problem", "ssl connect error", "returned error: 502", "returned error: 503", "returned error: 504")
}

func anyOf(err error, words ...string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return refused(err, w) })
}

// refused reports whether err is a command's failure whose standard error names word.
func refused(err error, word string) bool {
	var ce *CommandError
	return errors.As(err, &ce) && strings.Contains(strings.ToLower(cmp.Or(ce.said, ce.Output)), word)
}

// largeFiles fetches the Git LFS objects of a checkout whose root .gitattributes names filter=lfs. Only the root file is read.
func (s *session) largeFiles(ctx context.Context, dir, sha string) error {
	listing, err := s.git(ctx, dir, localTimeout, "ls-tree", "-z", sha, "--", ".gitattributes")
	if err != nil || len(listing) == 0 {
		return err
	}
	attrs, aerr := s.git(ctx, dir, localTimeout, "cat-file", "blob", sha+":.gitattributes")
	if aerr != nil || !usesLFS(attrs) {
		return aerr
	}
	if _, err := s.git(ctx, dir, localTimeout, "lfs", "version"); err != nil {
		return ErrNoLFS
	}
	// The clone has no LFS filter (the checkout left the pointers), so the filter is set in the workspace's own configuration first.
	if _, err := s.git(ctx, dir, localTimeout, "lfs", "install", "--local", "--skip-repo"); err != nil {
		return err
	}
	_, pullErr := s.git(ctx, dir, networkTimeout, append(s.lfsAddress(), "lfs", "pull")...)
	return pullErr
}

// lfsAddress is the setting that asks for the large files of an origin at a web address at that address: without it a .lfsconfig in the
// repository would choose where the Station's machine connects, outside what keeps a step from the machine's own services.
func (s *session) lfsAddress() []string {
	if !strings.HasPrefix(s.url, "https://") && !strings.HasPrefix(s.url, "http://") {
		return nil
	}
	at := strings.TrimSuffix(s.url, "/")
	if !strings.HasSuffix(at, ".git") {
		at += ".git"
	}
	return []string{"-c", "lfs.url=" + at + "/info/lfs"}
}

// usesLFS reports whether an attributes file names the LFS filter for any path.
func usesLFS(attrs []byte) bool {
	for _, line := range strings.Split(string(attrs), "\n") {
		if slices.Contains(strings.Fields(line), "filter=lfs") {
			return true
		}
	}
	return false
}
