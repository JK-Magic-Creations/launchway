package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

var (
	// ErrCheckout is returned for a Checkout whose history is not one of the three, or whose sparse paths are not relative.
	ErrCheckout = errors.New("git: the checkout options are not usable")
	// ErrURL is returned for a clone address that carries a user name or a token, or for a credential given to an address with no host.
	// A credential is a reference, given in Source.Auth, never part of the address.
	ErrURL = errors.New("git: the clone address is not usable: it may not carry a user name or token")
	// ErrCredentialScheme is returned for a credential given to an address that is not https: the value is never sent in the clear.
	ErrCredentialScheme = errors.New("git: a credential is sent only to an https address")
	// ErrLocal is returned for an origin that is a local repository, as a plain path or a file:// address, when the Station does not allow
	// local repositories.
	ErrLocal = errors.New("git: the origin is a local repository, and this Station does not allow local repositories")
	// ErrNoRef is returned when the ref is not a branch, tag or commit of the repository.
	ErrNoRef = errors.New("git: the ref is not a branch, tag or commit of the repository")
	// ErrNoCommit is returned when the origin does not hold the commit the ref names.
	ErrNoCommit = errors.New("git: the origin has no commit with that id")
	// ErrNoFile is returned when the file is not in the repository at the ref.
	ErrNoFile = errors.New("git: the file is not in the repository at that ref")
	// ErrTooLarge is returned by FetchFile for a file larger than MaxFile.
	ErrTooLarge = errors.New("git: the file is larger than 256 KiB")
	// ErrNotEmpty is returned when the directory a checkout goes into already has files in it.
	ErrNotEmpty = errors.New("git: the workspace directory is not empty")
	// ErrPath is returned for a path that is not a relative path inside the repository.
	ErrPath = errors.New("git: the path must be a relative path inside the repository")
	// ErrNoLFS is returned when the repository keeps large files in Git LFS and git-lfs is not installed on the Station.
	ErrNoLFS = errors.New("git: the repository keeps large files in Git LFS (filter=lfs in .gitattributes), and git-lfs is not installed on this Station: install git-lfs on the Station, or check out without LargeFiles")
	// ErrOutputTooLarge is returned when a command writes more standard output than the client keeps.
	ErrOutputTooLarge = errors.New("git: a command wrote more output than the client keeps")
	// ErrPin is returned for a host pin that is not HOST:PORT:ADDRESS, or has a space, a tab, a line break or a NUL.
	ErrPin = errors.New("git: a host pin is not usable")
	// ErrSubmoduleHost is returned for a submodule of a pinned source whose host and port are not pinned.
	ErrSubmoduleHost = errors.New("git: a submodule of a pinned source must be on a pinned host and port")
	// ErrCredentialPath is returned for an address with a credential whose path is not plain: it holds a "." or ".." segment, an empty
	// segment (one trailing slash is dropped first), a backslash, a NUL, or a percent-encoded slash, backslash, dot or percent. Other
	// percent-encoded characters, such as %20, are accepted.
	ErrCredentialPath = errors.New("git: the address of a credentialed source must have a plain path")
	// ErrSubmoduleScope is returned for a submodule on the credential's own host whose path is outside the prefix the credential was
	// keyed to: git would send it no header, so the checkout is refused instead of going on without one.
	ErrSubmoduleScope = errors.New("git: a submodule on the credential's host must be under the path prefix the credential is limited to")
	// ErrProgram is returned by New for a git program that is not an absolute path.
	ErrProgram = errors.New("git: the git program must be an absolute path")
	// ErrScheme is returned for a clone address whose scheme is not http or https (a local path and a file:// address have their own
	// error). A Windows drive path such as C:/x parses as a scheme of one letter and is refused here.
	ErrScheme = errors.New("git: the clone address must be an https or http address")
	// ErrPlainHTTP is returned for an http address when the source did not opt in to plain http.
	ErrPlainHTTP = errors.New("git: the address is plain http, and the source did not allow plain http")
	// ErrOriginNotPinned is returned for a pinned source whose own host and port are not among its pins.
	ErrOriginNotPinned = errors.New("git: a pinned source must pin the host and port of its own address")
	// ErrSubmoduleHostList is returned for an entry of a source's submodule host list that is not a host or host:port.
	ErrSubmoduleHostList = errors.New("git: a submodule host is not a host or host:port")
	// ErrGitVersion is returned by New when git is older than the minimum, or its version cannot be read. Older git ignores the
	// per-source settings this package depends on, so its protections would silently be absent.
	ErrGitVersion = errors.New("git: the git program is older than the minimum this Station requires")
)

// MaxFile is the largest file FetchFile returns.
const MaxFile = 256 << 10

const (
	// maxOutput is the most standard output one command may write into memory.
	maxOutput = 16 << 20
	// maxStderr is how much standard error of a failed command is read. The error message keeps maxMessage of it, after the credential is
	// hidden and every URL redacted.
	maxStderr  = 64 << 10
	maxMessage = 2 << 10
	// networkTimeout bounds a command that talks to the origin, localTimeout one that reads or writes the local repository.
	networkTimeout = 30 * time.Minute
	localTimeout   = 5 * time.Minute
	// pathEnv is the PATH git runs its helpers under: the system directories only, never the Station's own PATH.
	pathEnv = "PATH=/usr/bin:/bin"
)

// Config is what a Client needs. The caller sets every field: this package reads no setting from anywhere else.
type Config struct {
	// Runner starts git.
	Runner Runner
	// Program is the absolute path of the git program.
	Program string
	// Scratch is a directory the Station owns. The Client makes its HOME in it, which holds nothing, and FetchFile's temporary
	// repositories.
	Scratch string
	// Secrets is the Station's one store layer. A credential is read through it, checked against the Station's ceiling and the
	// credential's own list before any value is read. A source with a credential and no layer is refused.
	Secrets *secrets.Layer
	// AllowLocal lets an origin be a local repository, as a plain path or a file:// address. Off, such an origin is refused before git
	// runs. Production leaves it off.
	AllowLocal bool
	// CAFile is the absolute path of a PEM bundle of certificate authorities Git verifies HTTPS servers with: made by TrustBundle, so it holds
	// the system's as well as the Station owner's. Empty leaves Git with the system's alone. There is no setting that turns verification off.
	CAFile string
}

// Client materializes repositories and reads files from them. It is safe for concurrent use.
type Client struct {
	cfg  Config
	home string
	// fileSubmodules lets a submodule use a local path. Production never sets it: a submodule's file transport is refused, as in the
	// old product. Tests set it, because a submodule in a test is a local repository.
	fileSubmodules bool
}

// New returns a client for the configuration. It runs `git version` under ctx and refuses a git older than MinVersion.
func New(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.Runner == nil || cfg.Program == "" || cfg.Scratch == "" {
		return nil, errors.New("git: a client needs a runner, the git program and a scratch directory")
	}
	if !filepath.IsAbs(cfg.Program) {
		return nil, fmt.Errorf("%w: %q", ErrProgram, cfg.Program)
	}
	home := filepath.Join(cfg.Scratch, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, fmt.Errorf("git: making the HOME of git: %w", err)
	}
	c := &Client{cfg: cfg, home: home}
	if err := c.checkVersion(ctx); err != nil {
		return nil, err
	}
	return c, nil
}

// MinVersion returns the oldest git this package runs against: the Station's git update policy. Every per-source setting rides on
// GIT_CONFIG_COUNT and the pins on http.curloptResolve, and older git ignores both without a word.
func MinVersion() [3]int { return [3]int{2, 55, 1} }

// checkVersion runs `git version` and refuses a git older than MinVersion.
func (c *Client) checkVersion(ctx context.Context) error {
	var out, errOut capture
	out.limit, errOut.limit = maxStderr, maxStderr
	err := c.cfg.Runner.Run(ctx, Command{
		Program: c.cfg.Program, Args: []string{"version"}, Env: c.env("", nil), Dir: c.home,
		Stdout: &out, Stderr: &errOut, Timeout: localTimeout,
	})
	if err != nil {
		return fmt.Errorf("%w: git version failed: %w", ErrGitVersion, err)
	}
	got, ok := parseVersion(out.buf.String())
	if !ok {
		return fmt.Errorf("%w: cannot read a version from %q", ErrGitVersion, strings.TrimSpace(out.buf.String()))
	}
	if least := MinVersion(); slices.Compare(got[:], least[:]) < 0 {
		return fmt.Errorf("%w: found %d.%d.%d, need %d.%d.%d", ErrGitVersion, got[0], got[1], got[2], least[0], least[1], least[2])
	}
	return nil
}

// parseVersion reads "git version 2.55.1" and the forms with a suffix ("2.39.5 (Apple Git-154)", "2.55.1.windows.1"): the first
// three numbers. A missing third number is 0.
func parseVersion(text string) ([3]int, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(text), "git version ")
	if !ok {
		return [3]int{}, false
	}
	var v [3]int
	parts := strings.Split(strings.Fields(rest + " ")[0], ".")
	for i := range v {
		if i >= len(parts) {
			if i < 2 {
				return [3]int{}, false
			}
			break
		}
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			if i < 2 {
				return [3]int{}, false
			}
			break
		}
		v[i] = n
	}
	return v, true
}

// Source is the repository to read, and how to reach it.
type Source struct {
	// URL is the clone address. It carries no user name and no token; a credential is named in Auth.
	URL string
	// Ref is a commit, a branch or a tag. Empty means the remote's HEAD.
	Ref string
	// Auth names the credential the origin takes. The zero value is anonymous.
	Auth Auth
	// Pin lists the addresses the origin's host was checked at, as git's http.curloptResolve entries (HOST:PORT:ADDRESS[,ADDRESS]),
	// so that git connects to them and does not resolve the host again.
	Pin []string
	// AllowHTTP lets the origin, and the submodules of the checkout, be reached over plain http. Off, an http address is refused. A
	// credential is never sent over http, whatever this says.
	AllowHTTP bool
	// SubmoduleHosts are the hosts a submodule may be on besides the origin's own, each "host" (port 443) or "host:port". The server
	// sets them; a repository cannot add to them.
	SubmoduleHosts []string
}

// Auth is a credential for an origin. Credential is a reference, "store:key" of the Station's store layer: the value is sent as a bearer token, or with User as
// HTTP basic authentication. The value is sent only to the origin of the URL, and redirects are refused.
type Auth struct {
	Credential string
	// Token is a credential the caller holds in memory (the read credential the server made for one item): it is sent as Credential is,
	// to the one address of the URL and below its path only, and masked from every output. It is given instead of Credential, never with it.
	Token string
	User  string
	// Hosts is the list the platform holds for the credential's entry: the addresses it may be sent to, each "host", "host:port" or
	// either followed by a path prefix of one or more segments ("github.com/acme"). A prefix limits the credential to addresses whose
	// path is the prefix or is under it at a segment boundary. An empty list sends the credential nowhere. The Station's ceiling
	// narrows it further and the header is scoped to the narrower prefix.
	Hosts []string
	// Repository, Branch and Event say which run asks for the credential, for the rules of the Station's ceiling that limit a credential to
	// a repository, a branch and an event. They are the bare names the ceiling documents (the branch is main, never refs/heads/main); empty
	// ones match no limited rule.
	Repository, Branch, Event string
}

// History is how much of the repository's history a checkout fetches.
type History int

const (
	// HistoryShallow fetches the one commit at the tip of the ref. It is the default.
	HistoryShallow History = iota
	// HistoryFull fetches the whole history.
	HistoryFull
	// HistoryPartial fetches the whole history without file contents (--filter=blob:none). If the origin refuses filters, it fetches
	// the shallow history instead.
	HistoryPartial
)

// Checkout is what a clone brings to the workspace. The zero value is a shallow checkout of the whole tree, with no LFS.
type Checkout struct {
	History History
	// Sparse limits the checkout to these directories and the files directly in the root (cone mode). Empty means the whole tree.
	Sparse []string
	// Submodules initializes and checks out the submodules at the commit, recursively. Each level's addresses are checked against the
	// source's rules before that level is fetched.
	Submodules bool
	// LargeFiles fetches the Git LFS objects when the root .gitattributes names filter=lfs. It needs git-lfs on the Station and fails
	// with ErrNoLFS without it. Off, the large files stay as their pointers, as the old product left them.
	LargeFiles bool
	// Note receives one line when a commit id was checked out by fetching the whole history, because the origin would not serve that
	// commit alone. Nil discards it.
	Note io.Writer
	// CommittedAt receives when the commit checked out was committed, and stays as it is when that cannot be read: a repository that was
	// imported from elsewhere may hold commits of a year or a time zone there is not. Nil discards it.
	CommittedAt *time.Time
}

func (co Checkout) check() error {
	switch co.History {
	case HistoryShallow, HistoryFull, HistoryPartial:
	default:
		return fmt.Errorf("%w: history %d", ErrCheckout, co.History)
	}
	for _, p := range co.Sparse {
		if !validRelPath(p) {
			return fmt.Errorf("%w: sparse path %q", ErrPath, p)
		}
	}
	return nil
}

// Clone checks out the source's ref into dir, which must be absolute and absent or empty. It returns the commit checked out. The
// checkout is shallow unless co says otherwise.
func (c *Client) Clone(ctx context.Context, src Source, dir string, co Checkout) (string, error) {
	if err := co.check(); err != nil {
		return "", err
	}
	if err := emptyDir(dir); err != nil {
		return "", err
	}
	s, err := c.session(ctx, src)
	if err != nil {
		return "", err
	}
	t, err := s.resolve(ctx, src.Ref)
	if err != nil {
		return "", err
	}
	if err := s.materialize(ctx, dir, src.Ref, t, co); err != nil {
		return "", err
	}
	if len(co.Sparse) > 0 {
		args := append([]string{"sparse-checkout", "set", "--cone", "--"}, co.Sparse...)
		if _, err := s.git(ctx, dir, localTimeout, args...); err != nil {
			return "", err
		}
	}
	if _, err := s.git(ctx, dir, localTimeout, "checkout", "--quiet", "--detach", t.sha); err != nil {
		return "", err
	}
	// A clone with no checkout initializes no submodule, so they are initialized here, at the commit checked out, a level at a time.
	if co.Submodules {
		if err := s.submodules(ctx, dir); err != nil {
			return "", err
		}
	}
	if co.LargeFiles {
		if err := s.largeFiles(ctx, dir, t.sha); err != nil {
			return "", err
		}
	}
	s.committedAt(ctx, dir, t.sha, co.CommittedAt)
	return t.sha, ctx.Err()
}

// committedAt reads when a commit was committed, for a caller that asked. A date that cannot be read is no reason to refuse the checkout.
func (s *session) committedAt(ctx context.Context, dir, sha string, into *time.Time) {
	if into == nil {
		return
	}
	out, err := s.git(ctx, dir, localTimeout, "show", "--no-patch", "--format=%cI", sha)
	if err != nil {
		return
	}
	if at, perr := time.Parse(time.RFC3339, strings.TrimSpace(string(out))); perr == nil && at.Unix() > 0 { // Git reads a number that is too large as 1970
		*into = at
	}
}

// materialize gets the commit into dir: a commit id is fetched alone where the history allows it, and anything else is cloned.
func (s *session) materialize(ctx context.Context, dir, want string, t target, co Checkout) error {
	if isSHA(want) && co.History != HistoryFull {
		return s.cloneCommit(ctx, dir, t.sha, co)
	}
	if err := s.clone(ctx, dir, t, co.History); err != nil {
		return err
	}
	if s.commitExists(ctx, dir, t.sha) == nil {
		return nil
	}
	// A commit that no branch and no tag has is not in a clone: the merge a pull request is tested with is kept under a ref of its own.
	if _, err := s.git(ctx, dir, networkTimeout, "fetch", "--quiet", "origin", t.sha); err != nil && !refusedCommit(err) {
		return err
	}
	return s.commitExists(ctx, dir, t.sha)
}

// clone runs the clone for the history asked. A partial clone that the origin refuses (its error names the filter) is retried as a
// shallow clone; any other failure is the caller's.
func (s *session) clone(ctx context.Context, dir string, t target, history History) error {
	args := []string{"clone", "--quiet", "--no-checkout"}
	if t.branch != "" {
		args = append(args, "--branch", t.branch)
	}
	shallow := []string{"--depth=1", "--single-branch"}
	var err error
	switch history {
	case HistoryFull:
		_, err = s.git(ctx, s.c.home, networkTimeout, append(args, "--", s.url, dir)...)
	case HistoryPartial:
		_, err = s.git(ctx, s.c.home, networkTimeout, append(args, "--filter=blob:none", "--", s.url, dir)...)
		if refused(err, "filter") {
			_, err = s.git(ctx, s.c.home, networkTimeout, append(append(args, shallow...), "--", s.url, dir)...)
		}
	default:
		_, err = s.git(ctx, s.c.home, networkTimeout, append(append(args, shallow...), "--", s.url, dir)...)
	}
	return err
}

// FetchFile writes the file at name, at the source's ref, to w, and returns the commit it was read from. It fetches that commit at
// depth one into a temporary repository of its own, which is removed when FetchFile returns. A file larger than MaxFile is refused.
func (c *Client) FetchFile(ctx context.Context, src Source, name string, w io.Writer) (sha string, err error) {
	got, err := c.FetchFileRef(ctx, src, name, w)
	return got.Commit, err
}

// RefKind says what a ref named: a branch (the remote's HEAD is a branch), a tag, or a commit id.
type RefKind string

// The kinds of ref.
const (
	RefBranch RefKind = "branch"
	RefTag    RefKind = "tag"
	RefCommit RefKind = "commit"
)

// FileRef is where FetchFileRef read a file: the commit, and the kind of ref that named it.
type FileRef struct {
	Commit string
	Kind   RefKind
}

// FetchFileRef is FetchFile that also says what kind of ref the source's ref was.
func (c *Client) FetchFileRef(ctx context.Context, src Source, name string, w io.Writer) (got FileRef, err error) {
	if !validRelPath(name) {
		return FileRef{}, fmt.Errorf("%w: %q", ErrPath, name)
	}
	s, err := c.session(ctx, src)
	if err != nil {
		return FileRef{}, err
	}
	t, err := s.resolve(ctx, src.Ref)
	if err != nil {
		return FileRef{}, err
	}
	dir, err := os.MkdirTemp(c.cfg.Scratch, "fetch-")
	if err != nil {
		return FileRef{}, fmt.Errorf("git: making the temporary repository: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	if err = s.initRepo(ctx, dir); err != nil {
		return FileRef{}, err
	}
	if _, err = s.fetchCommit(ctx, dir, t.sha, false); err != nil {
		return FileRef{}, err
	}
	if err = s.commitExists(ctx, dir, t.sha); err != nil {
		return FileRef{}, err
	}
	if err = s.checkFileSize(ctx, dir, t.sha, name); err != nil {
		return FileRef{}, err
	}
	data, err := s.git(ctx, dir, localTimeout, "cat-file", "blob", t.sha+":"+name)
	if err != nil {
		return FileRef{}, err
	}
	if _, err = w.Write(data); err != nil {
		return FileRef{}, err
	}
	return FileRef{Commit: t.sha, Kind: t.kind}, nil
}

// checkFileSize refuses a path that is not one file of the commit, or a file larger than MaxFile. ls-tree names the entry without
// reading it. Its path is a pattern, and a directory lists its children, so the answer must be exactly one entry, and that entry must
// be the path asked for.
func (s *session) checkFileSize(ctx context.Context, dir, sha, name string) error {
	listing, err := s.git(ctx, dir, localTimeout, "ls-tree", "-l", "-z", sha, "--", name)
	if err != nil {
		return err
	}
	records := strings.Split(strings.TrimSuffix(string(listing), "\x00"), "\x00")
	meta, entry, _ := strings.Cut(records[0], "\t")
	fields := strings.Fields(meta)
	if len(records) != 1 || entry != name || len(fields) != 4 || fields[1] != "blob" {
		return fmt.Errorf("%w: %s", ErrNoFile, name)
	}
	var size int64
	if _, err := fmt.Sscan(fields[3], &size); err != nil {
		return fmt.Errorf("git: reading the size of %s: %w", name, err)
	}
	if size > MaxFile {
		return ErrTooLarge
	}
	return nil
}

// emptyDir checks that dir is absolute and absent or empty.
func emptyDir(dir string) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("git: the workspace directory must be an absolute path: %q", dir)
	}
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case len(entries) > 0:
		return ErrNotEmpty
	}
	return nil
}

// validRelPath reports whether p is a relative path inside a repository: clean, not the root, and never leaving it.
func validRelPath(p string) bool {
	return p != "" && !path.IsAbs(p) && path.Clean(p) == p && p != "." && p != ".." && !strings.HasPrefix(p, "../") &&
		!strings.ContainsAny(p, "\r\n\x00")
}

// isSHA reports whether s is a full commit id: 40 hexadecimal digits, or 64 for a SHA-256 repository.
func isSHA(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
