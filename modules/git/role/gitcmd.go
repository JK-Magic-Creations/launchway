package role

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// ErrProtocol is wrapped by the refusal of a Git-Protocol header.
var ErrProtocol = errors.New("role: the Git protocol header is not valid")

// The Git protocol version the server passes on when a client asks for none.
const defaultProtocol = ""

var protocolEntry = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}=[A-Za-z0-9._-]{0,32}$`)

// checkProtocol validates the Git-Protocol header of a request and returns the value to pass to Git: only the version entry. The
// header is a colon-separated list of key=value entries; a client that wants protocol version 2 sends version=2. Any entry that
// is not of that shape, more than a few entries, a header over 128 bytes or a version other than 0, 1 or 2 is refused, so
// nothing a client writes reaches Git's environment but a number from a closed set. An empty header asks for nothing.
func checkProtocol(header string) (string, error) {
	if header == "" {
		return defaultProtocol, nil
	}
	if len(header) > 128 {
		return "", fmt.Errorf("%w: it is longer than 128 bytes", ErrProtocol)
	}
	entries := strings.Split(header, ":")
	if len(entries) > 8 {
		return "", fmt.Errorf("%w: it has more than 8 entries", ErrProtocol)
	}
	version := ""
	for _, e := range entries {
		if !protocolEntry.MatchString(e) {
			return "", fmt.Errorf("%w: %q is not a key=value entry", ErrProtocol, e)
		}
		if v, ok := strings.CutPrefix(e, "version="); ok {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 2 || strconv.Itoa(n) != v {
				return "", fmt.Errorf("%w: version %q is not 0, 1 or 2", ErrProtocol, v)
			}
			version = "version=" + v
		}
	}
	return version, nil
}

// gitCommand is one invocation of git by the server.
type gitCommand struct {
	// repo is the repository's absolute path, empty for a command that makes one.
	repo string
	// args follow the fixed settings: the subcommand first.
	args []string
	// protocol is a checked Git-Protocol value, or empty.
	protocol string
	// maxInput is the most a push may send, as a setting Git itself enforces too; zero for none.
	maxInput int64
	// gitDir is the repository's absolute path, given to Git as GIT_DIR, for every command but the two pack services, which are
	// given the path as their argument. With safe.bareRepository=explicit a command that is given neither finds no repository.
	gitDir string
	// fsyncAll makes Git flush every file it writes, loose objects and refs included, before it answers: an import's data is not in any other
	// copy, so it is put on disk before the import is said to be done.
	fsyncAll bool
	// denyNonFastForward refuses every non-fast-forward update of the push, on the command line (see Storage.touchesDefault).
	denyNonFastForward bool
	// clientPush closes the server's own refs (ServerRefs) to the push of a client. What the server writes itself does not come this
	// way.
	clientPush bool
	// work is where a commit the server makes itself is put together, or nil (see workArea).
	work *workArea
}

// hookEvents are every hook event Git knows, those of its documentation of hooks, the ones for its Perforce bridge, and the one the
// release after 2.56 adds. A hook
// can also be defined in a repository's configuration (hook.<name>.event and hook.<name>.command), where core.hooksPath does not
// reach it and its name is whatever the repository says, so the only switch is the one for the event, hook.<event>.enabled. Each is
// switched off whether or not the server's commands run it, so that no event is left that a new use of Git could reach. The
// configuration that could name a hook is also never served (see checkConfig); this is the second defense. A test fails if the
// Git program knows an event that is not in this list.
func hookEvents() []string {
	return []string{"applypatch-msg", "pre-applypatch", "post-applypatch", "pre-commit", "pre-merge-commit", "prepare-commit-msg",
		"commit-msg", "post-commit", "pre-rebase", "post-checkout", "post-merge", "pre-push", "pre-receive", "update", "proc-receive",
		"post-receive", "post-update", "reference-transaction", "push-to-checkout", "pre-auto-gc", "post-rewrite", "sendemail-validate",
		"fsmonitor-watchman", "post-index-change", "p4-changelist", "p4-prepare-changelist", "p4-post-changelist", "p4-pre-submit", "receive-report"}
}

// supportedFilters are the object filters a client may ask for in a partial clone. Every other filter is refused: a filter is
// work that the server does for a client, and each kind has a different cost. The tree depth filter and the sparse filter are
// not offered.
func supportedFilters() []string { return []string{"blob:none", "blob:limit"} }

// pinnedConfig is what Git is told on its command line. A setting given there beats every configuration file, so a repository's
// own config cannot turn any of these back: hooks never run, nothing is fetched or run for a filter or a monitor, objects received
// by a push are checked, and nothing runs in the background after a push (maintenance is the server's, not a side effect of a push
// that outlives its request). transfer.fsckObjects does not make upload-pack fsck the objects it sends.
//
// The command line cannot remove a setting, and some settings that matter have no safe value to pin (a list of ref prefixes that
// hand updates to a program, the program that fills a filter's blobs, an include of another file): those are kept out of a
// repository by serving only a configuration the server wrote.
func pinnedConfig(maxInput int64) []string {
	pairs := []string{
		"core.hooksPath=/dev/null",
		// A repository that is a bare repository is found only when Git is told where it is, which is the default of Git 3.0 and
		// is run under today: a command that is given no repository finds none.
		"safe.bareRepository=explicit",
		"core.fsmonitor=false",
		"core.askPass=",
		// With the warning on, Git looks up a ref's name every way it could be read and, for one that two refs answer to (a branch
		// named "refs/heads/main" beside "main"), `git bundle create` leaves the ref out and exits 0. Off, a full name is that ref.
		"core.warnAmbiguousRefs=false",
		"core.sshCommand=/bin/false",
		"core.protectNTFS=true",
		"core.protectHFS=true",
		"credential.helper=",
		"protocol.allow=never",
		"protocol.ext.allow=never",
		"protocol.file.allow=never",
		"gc.auto=0",
		"receive.autogc=false",
		"maintenance.auto=false",
		"transfer.fsckObjects=true",
		"receive.fsckObjects=true",
		"receive.advertisePushOptions=false",
		"uploadpack.allowFilter=true",
		"uploadpackfilter.allow=false",
		"uploadpack.allowRefInWant=false",
		"uploadpack.allowAnySHA1InWant=false",
		"uploadpack.allowTipSHA1InWant=false",
		"uploadpack.allowReachableSHA1InWant=false",
		"gpg.program=/bin/false",
		"gpg.ssh.program=/bin/false",
		"gpg.x509.program=/bin/false",
		// During a push Git reads the repository's own objects as an alternate of the directory the push is held in, and then runs
		// this command (through a shell) if the repository's configuration names one.
		"core.alternateRefsCommand=/bin/true",
	}
	for _, f := range supportedFilters() {
		pairs = append(pairs, "uploadpackfilter."+f+".allow=true")
	}
	for _, e := range hookEvents() {
		pairs = append(pairs, "hook."+e+".enabled=false")
	}
	if maxInput > 0 {
		pairs = append(pairs, "receive.maxInputSize="+strconv.FormatInt(maxInput, 10))
	}
	out := make([]string, 0, 2*len(pairs))
	for _, p := range pairs {
		out = append(out, "-c", p)
	}
	return out
}

// git builds the processes the server runs. Its environment is a short fixed list: no variable of the server's own is passed,
// so nothing an operator's shell happens to hold (a pager, an external diff, an askpass, a proxy command, a trace file, an
// alternate template or exec path) reaches Git, and no configuration file of the system or of a user is read.
type git struct {
	binary string
	runner Runner
	home   string
	temp   string
}

var errBinary = errors.New("role: the Git binary must be given as an absolute path")

func newGit(binary string, runner Runner, home, temp string) (*git, error) {
	if !filepath.IsAbs(binary) {
		return nil, fmt.Errorf("%w: %q", errBinary, binary)
	}
	if runner == nil {
		return nil, errors.New("role: a Runner is needed")
	}
	return &git{binary: binary, runner: runner, home: home, temp: temp}, nil
}

func (g *git) environment(c gitCommand) []string {
	env := []string{
		"PATH=" + filepath.Dir(g.binary),
		"HOME=" + g.home,
		"XDG_CONFIG_HOME=" + filepath.Join(g.home, ".config"),
		"TMPDIR=" + g.temp,
		"TZ=UTC",
		"LC_ALL=C",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS=/bin/false",
		"GIT_PAGER=cat",
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_NO_REPLACE_OBJECTS=1",
		// A repository that was cloned with a filter may name a remote to fetch the objects it lacks from: neither upload-pack nor
		// receive-pack may go and fetch for a request, and no transport may be started by any process Git starts.
		"GIT_NO_LAZY_FETCH=1",
		"GIT_ALLOW_PROTOCOL=",
		"GIT_CEILING_DIRECTORIES=" + filepath.Dir(g.home),
	}
	if c.protocol != "" {
		env = append(env, "GIT_PROTOCOL="+c.protocol)
	}
	if c.gitDir != "" {
		env = append(env, "GIT_DIR="+c.gitDir)
	}
	if c.work != nil {
		env = append(env, c.work.environment(c.gitDir)...)
	}
	return env
}

// process makes the Process for a command with the streams given.
func (g *git) process(c gitCommand, stdin io.Reader, stdout, stderr io.Writer) Process {
	pinned := pinnedConfig(c.maxInput)
	if c.denyNonFastForward {
		// Git checks ancestry itself, inside its receive, against the objects of the push. Given here it beats the repository's own
		// configuration, and it is the one place a push's non-fast-forward updates are refused.
		pinned = append(pinned, "-c", "receive.denyNonFastForwards=true")
	}
	if c.clientPush {
		pinned = append(pinned, serverRefsClosed()...)
	}
	if c.fsyncAll {
		pinned = append(pinned, "-c", "core.fsync=all", "-c", "core.fsyncMethod=fsync")
	}
	args := append(pinned, c.args...)
	dir := c.repo
	if dir == "" {
		dir = g.temp
	}
	return Process{Path: g.binary, Args: args, Env: g.environment(c), Dir: dir, Stdin: stdin, Stdout: stdout, Stderr: stderr}
}
