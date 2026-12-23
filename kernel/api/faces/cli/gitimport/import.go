// Package gitimport is the command line's "launchway git import": it brings a repository from another host to the platform from the person's own
// machine, with the person's own Git. It clones the source as a mirror, makes the repository, pushes its refs, and compares the two lists of refs. It never overwrites a ref that is there, and it says what it did not carry.
package gitimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces/cli"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// Command is one run of Git.
type Command struct {
	Args           []string
	Env            []string
	Stdout, Stderr io.Writer
	Timeout        time.Duration
}

// Runner starts Git. The program hands it in, as the place that may start a process of hours.
type Runner interface {
	Run(ctx context.Context, c Command) error
}

const (
	// gitTime is the longest one run of Git may take: a large repository over a slow line.
	gitTime = 2 * time.Hour
	// readyTime is how long the new repository is waited for, and readyEvery how often it is read.
	readyTime  = time.Minute
	readyEvery = 500 * time.Millisecond
	// serverRefs is the namespace only a server writes (role.ServerRefs; the command line does not import the role).
	serverRefs = "refs/launchway/"
	// tipsAtOnce bounds the arguments of one search for large files.
	tipsAtOnce = 100
)

const usage = `launchway git import <source-url> <name> brings a repository from another host to this Organization.

It runs on your machine (Linux only for now) with your Git: the source is read with the credentials your Git already has (a credential helper or an SSH
key), never with one in the address. Git has no terminal here, so for SSH connect to the host once with ssh first, and load a key
that has a passphrase into your agent. It makes a mirror clone in your cache folder, makes the repository <name>, pushes the
default branch (in parts when one push would be too large) and then the other refs, and compares the refs on both sides. Refs under refs/launchway/, which only a Launchway server writes, and large files stored with
Git LFS are not carried, and it says so. Run it again to finish an import that stopped: it never overwrites a ref, and only moves
one forward.
`

// Local is the command for the command line: env looks a name up in the person's environment.
func Local(runner Runner, env func(string) (string, bool)) cli.Local {
	return cli.Local{
		Area: "git", Verb: "import", Summary: "Bring a repository from another host, from this machine", Usage: usage,
		Run: func(ctx context.Context, s *cli.Session, args []string) int {
			return importFrom(ctx, s, runner, env, args)
		},
	}
}

// session is what the command takes of the command line's session (*cli.Session).
type session interface {
	Call(ctx context.Context, verb string, in faces.Input) (cli.Answer, error)
	Refused(a cli.Answer) int
	Say(text string) int
	Log() *slog.Logger
	Token() string
	Server() string
	Organization() string
}

func importFrom(ctx context.Context, s session, runner Runner, env func(string) (string, bool), args []string) int {
	if len(args) != 2 {
		s.Log().Error("git import takes the address of the source and the name of the new repository")
		return cli.ExitUsage
	}
	if err := checkSource(args[0]); err != nil {
		s.Log().Error(err.Error())
		return cli.ExitUsage
	}
	dir, release, err := workFolder(env)
	if err != nil {
		s.Log().Error("no folder for the copy of the source could be made, and nothing was made", slog.Any("error", err))
		return cli.ExitFailure
	}
	defer func() {
		if rerr := errors.Join(os.RemoveAll(dir), release()); rerr != nil {
			s.Log().Warn("the temporary copy of the source could not be removed", slog.String("folder", dir), slog.Any("error", rerr))
		}
	}()
	run := &importer{runner: runner, env: personal(env), s: s, source: args[0], name: args[1], mirror: filepath.Join(dir, "mirror")}
	return run.run(ctx)
}

// leastRoom is the free room the copy of a source is not started below.
const leastRoom = 1 << 30

var errNoRoom = errors.New("less than 1 GiB is free where the copy of the source would be: free some room, or set XDG_CACHE_HOME to a folder that has it")

// workFolder makes the folder the source is copied into: in the person's cache folder, which unlike the system's temporary folder is
// not in memory. The folders that runs which ended without removing theirs left there are removed first: a run holds its folder
// while it lives. release lets the folder go.
func workFolder(env func(string) (string, bool)) (dir string, release func() error, err error) {
	cache, _ := env("XDG_CACHE_HOME")
	if !filepath.IsAbs(cache) {
		home, _ := env("HOME")
		if !filepath.IsAbs(home) {
			return "", nil, errors.New("neither XDG_CACHE_HOME nor HOME names a folder")
		}
		cache = filepath.Join(home, ".cache")
	}
	cache = filepath.Join(cache, "launchway")
	if ferr := os.MkdirAll(cache, 0o700); ferr != nil {
		return "", nil, ferr
	}
	if ferr := removeLeft(cache); ferr != nil {
		return "", nil, ferr
	}
	if ferr := enoughRoom(freeRoom(cache)); ferr != nil {
		return "", nil, ferr
	}
	if dir, err = os.MkdirTemp(cache, "import-*"); err != nil {
		return "", nil, err
	}
	if release, err = hold(dir); err != nil {
		return "", nil, errors.Join(err, os.RemoveAll(dir))
	}
	return dir, release, nil
}

// importFolders are the folders of runs in the cache.
func importFolders(cache string) ([]string, error) {
	entries, err := os.ReadDir(cache)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var folders []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "import-") {
			folders = append(folders, filepath.Join(cache, e.Name()))
		}
	}
	return folders, err
}

// removeLeft removes the folders of earlier runs that no run holds.
func removeLeft(cache string) error {
	left, err := importFolders(cache)
	if err != nil {
		return err
	}
	for _, dir := range left {
		release, err := hold(dir)
		if err != nil {
			continue // a run that lives holds it, or it is not a folder
		}
		if err := errors.Join(os.RemoveAll(dir), release()); err != nil {
			return err
		}
	}
	return nil
}

// enoughRoom refuses a folder that is known to have less free than leastRoom.
func enoughRoom(free uint64, known bool) error {
	if known && free < leastRoom {
		return errNoRoom
	}
	return nil
}

var (
	errSourceAddress = errors.New("that is not the address of a repository")
	errSourceSecret  = errors.New("do not put a user name, password or token in the address: your Git's credential helper or SSH key gives it")
)

// checkSource refuses an address that Git would read as an option or that carries a secret, which would be in the list of processes.
func checkSource(source string) error {
	if source == "" || strings.HasPrefix(source, "-") || strings.ContainsAny(source, "\n\r\x00") {
		return errSourceAddress
	}
	if !strings.Contains(source, "://") {
		return nil
	}
	u, err := url.Parse(source)
	if err != nil {
		return errSourceAddress
	}
	// A token is often given as a parameter, and an address of a repository needs none.
	if u.RawQuery != "" || u.ForceQuery {
		return errSourceSecret
	}
	if u.User != nil {
		if _, secret := u.User.Password(); secret || u.Scheme == "http" || u.Scheme == "https" {
			return errSourceSecret
		}
	}
	return nil
}

type importer struct {
	runner               Runner
	env                  []string
	s                    session
	source, name, mirror string
}

type repository struct {
	DefaultBranch string `json:"default_branch"`
	CloneHTTPS    string `json:"clone_https"`
	CloneSSH      string `json:"clone_ssh"`
	Storage       string `json:"storage"`
}

func (i *importer) run(ctx context.Context) int {
	log := i.s.Log()
	log.Info("reading the source")
	if _, err := i.git(ctx, i.env, "clone", "--mirror", "--quiet", "--", i.source, i.mirror); err != nil {
		log.Error("the source cannot be read, and nothing was made"+sshHint(i.source, err), slog.Any("error", err))
		return cli.ExitFailure
	}
	all, err := i.localRefs(ctx)
	if err != nil {
		log.Error("the refs of the source cannot be read, and nothing was made", slog.Any("error", err))
		return cli.ExitFailure
	}
	carried, left := split(all)
	if len(carried) == 0 {
		log.Error("the source has no ref, so nothing was made")
		return cli.ExitRefused
	}
	large := i.usesLargeFiles(ctx, carried)
	if large {
		log.Warn("the source stores large files with Git LFS: they are NOT carried over; the new repository holds only their pointers, so keep the source")
	}
	head := i.head(ctx, carried)
	repo, there, code := i.destination(ctx, head, carried)
	if code != cli.ExitOK {
		return code
	}
	return i.carry(ctx, repo, head, there, carried, left, large)
}

// incomplete says what was left behind when a step fails after the repository was made or taken.
func (i *importer) incomplete(what string, err error) int {
	i.s.Log().Error(what+". The repository is in Launchway and is incomplete: run the same command again to finish it, or remove it with launchway git delete-repository "+i.name, slog.Any("error", err))
	return cli.ExitFailure
}

// destination makes the repository, or takes one of the name that holds nothing the source does not, and waits until it can be
// written.
func (i *importer) destination(ctx context.Context, head string, carried map[string]string) (repository, map[string]string, int) {
	got, err := i.read(ctx)
	switch {
	case err != nil:
		i.s.Log().Error("the server could not be asked, and nothing was made", slog.Any("error", err))
		return repository{}, nil, cli.ExitFailure
	case got.Status == http.StatusNotFound:
		body := map[string]string{"name": i.name}
		if head != "" {
			body["default_branch"] = head
		}
		raw, merr := json.Marshal(body)
		if merr != nil {
			return repository{}, nil, i.incomplete("The request could not be written", merr)
		}
		made, cerr := i.s.Call(ctx, "create-repository", faces.Input{Body: raw})
		if cerr != nil {
			i.s.Log().Error("whether the repository was made is not known: look with launchway git get-repository "+i.name, slog.Any("error", cerr))
			return repository{}, nil, cli.ExitFailure
		}
		if made.Status != http.StatusCreated {
			return repository{}, nil, i.s.Refused(made)
		}
		return i.ready(ctx, carried)
	case got.Status != http.StatusOK:
		return repository{}, nil, i.s.Refused(got)
	}
	i.s.Log().Info("there is a repository of that name: it is filled only if it holds nothing but what the source holds")
	return i.ready(ctx, carried)
}

func (i *importer) read(ctx context.Context) (cli.Answer, error) {
	return i.s.Call(ctx, "get-repository", faces.Input{Args: []string{i.name}})
}

// ready waits for the repository to be on disk and returns the refs it holds. It refuses one that holds a ref the source does not
// have, or has on another history.
func (i *importer) ready(ctx context.Context, carried map[string]string) (repository, map[string]string, int) {
	var repo repository
	var last cli.Answer
	var lastErr error
	within, stop := context.WithTimeout(ctx, readyTime)
	defer stop()
	ended := wait.Every(within, readyEvery, func(ctx context.Context) {
		if last, lastErr = i.read(ctx); lastErr != nil || last.Status != http.StatusOK {
			return
		}
		if lastErr = json.Unmarshal(last.Body, &repo); lastErr == nil && repo.Storage != "preparing" {
			stop()
		}
	})
	if repo.Storage != "ready" {
		return repo, nil, i.incomplete("The repository is not ready to be written (storage "+repo.Storage+")", errors.Join(lastErr, ended))
	}
	there, err := i.remoteRefs(ctx, i.address(repo))
	if err != nil {
		return repo, nil, i.incomplete("The refs of the repository cannot be read", err)
	}
	for _, name := range slices.Sorted(maps.Keys(there)) {
		if carried[name] != there[name] && !i.movedOn(ctx, name, there[name], carried[name]) {
			i.s.Log().Error("the repository already holds a ref the source does not have, or has on another history, so nothing was written", slog.String("ref", name))
			return repo, nil, cli.ExitRefused
		}
	}
	return repo, there, cli.ExitOK
}

// movedOn says the source's commit of a ref follows the one here, so a push moves it forward: an import that is run again after the
// source moved. A tag does not move.
func (i *importer) movedOn(ctx context.Context, name, here, source string) bool {
	if source == "" || strings.HasPrefix(name, "refs/tags/") {
		return false
	}
	// Git ends with an error when it is no ancestor, and when the source does not hold the commit at all.
	_, err := i.git(ctx, i.env, "-C", i.mirror, "merge-base", "--is-ancestor", here, source)
	return err == nil
}

// carry pushes the refs, compares both sides and sets the default branch.
func (i *importer) carry(ctx context.Context, repo repository, head string, before, carried map[string]string, left []string, large bool) int {
	address := i.address(repo)
	i.s.Log().Info("writing", slog.Int("refs", len(carried)))
	// A push that fails in part has still written the rest, so the two sides are compared either way and what is missing is named.
	pushErr := i.push(ctx, address, head, before, carried)
	var refused *tooLargeError
	if errors.As(pushErr, &refused) {
		return i.tooLarge(repo, refused)
	}
	there, err := i.remoteRefs(ctx, address)
	if err != nil {
		return i.incomplete("The refs could not be compared", errors.Join(pushErr, err))
	}
	var differs []string
	for _, name := range slices.Sorted(maps.Keys(carried)) {
		if there[name] != carried[name] {
			differs = append(differs, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(there)) {
		if _, ok := carried[name]; !ok {
			differs = append(differs, name+" (not in the source)")
		}
	}
	if len(differs) > 0 {
		return i.incomplete("These refs differ from the source: "+some(differs), errors.Join(errDiffers, pushErr))
	}
	if pushErr != nil {
		return i.incomplete("The push did not finish", pushErr)
	}
	// A repository that held refs and whose default branch is one of them keeps it: somebody may have chosen it here.
	kept := len(before) > 0 && there["refs/heads/"+repo.DefaultBranch] != "" && head != repo.DefaultBranch
	if head != "" && repo.DefaultBranch != head && !kept {
		if err := i.setDefault(ctx, head); err != nil {
			return i.incomplete("The default branch could not be set to "+head, err)
		}
	}
	return i.s.Say(i.report(repo, head, kept, len(carried), left, large))
}

// report is what an import that finished says.
func (i *importer) report(repo repository, head string, kept bool, refs int, left []string, large bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s is imported: %d refs, the same names and ids on both sides.\n", i.name, refs)
	switch {
	case head != "" && kept:
		fmt.Fprintf(&b, "Default branch: %s, left as it is here (the source's is %s)\n", repo.DefaultBranch, head)
	case head != "":
		fmt.Fprintf(&b, "Default branch: %s\n", head)
	default:
		b.WriteString("The source names no default branch among its branches: it was left as it is.\n")
	}
	if len(left) > 0 {
		fmt.Fprintf(&b, "Not carried, as %s is written only by a server (%d): %s\n", serverRefs, len(left), some(left))
	}
	if large {
		b.WriteString("Not carried: the large files stored with Git LFS. Keep the source.\n")
	}
	return b.String()
}

var errDiffers = errors.New("the two sides are not the same")

// some lists the first few of the names.
func some(names []string) string {
	const most = 10
	if len(names) <= most {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:most], ", "), len(names)-most)
}

func (i *importer) setDefault(ctx context.Context, branch string) error {
	got, err := i.read(ctx)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(map[string]string{"default_branch": branch})
	if err != nil {
		return err
	}
	res, err := i.s.Call(ctx, "update-repository", faces.Input{Args: []string{i.name}, Body: raw, IfMatch: got.Header.Get("ETag")})
	if err == nil && res.Status != http.StatusOK {
		err = fmt.Errorf("the server answered %d", res.Status)
	}
	return err
}

// address is where Git reaches the repository.
func (i *importer) address(repo repository) string {
	if repo.CloneHTTPS != "" {
		return repo.CloneHTTPS
	}
	return i.s.Server() + "/" + url.PathEscape(i.s.Organization()) + "/" + url.PathEscape(i.name) + ".git"
}

// signedIn is the person's environment with the session's token for the one address, in the environment and not in an argument. The
// person's own helpers are not asked for it, and a redirect is not followed with it.
func (i *importer) signedIn(address string) []string {
	return append(slices.Clone(i.env),
		"GIT_CONFIG_COUNT=3",
		"GIT_CONFIG_KEY_0=http."+address+".extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Bearer "+i.s.Token(),
		"GIT_CONFIG_KEY_1=credential.helper", "GIT_CONFIG_VALUE_1=",
		"GIT_CONFIG_KEY_2=http.followRedirects", "GIT_CONFIG_VALUE_2=false")
}

// gitError is a command of Git that failed. said is how it ended and what Git said, without the secrets.
type gitError struct {
	err  error
	said string
}

func (e *gitError) Error() string { return e.said }
func (e *gitError) Unwrap() error { return e.err }

// saidByGit is what Git said of a command that failed, and nothing for any other error.
func saidByGit(err error) string {
	var failed *gitError
	if errors.As(err, &failed) {
		return failed.said
	}
	return ""
}

// git runs one command and returns what it printed; a failure carries what Git said.
func (i *importer) git(ctx context.Context, env []string, args ...string) (string, error) {
	var out, said bytes.Buffer
	err := i.runner.Run(ctx, Command{Args: args, Env: env, Stdout: &out, Stderr: &said, Timeout: gitTime})
	if err != nil {
		err = &gitError{err: err, said: err.Error() + ": " + strings.TrimSpace(withoutSecrets(said.String(), i.s.Token(), env))}
	}
	return out.String(), err
}

func (i *importer) localRefs(ctx context.Context) (map[string]string, error) {
	out, err := i.git(ctx, i.env, "-C", i.mirror, "for-each-ref", "--format=%(objectname) %(refname)")
	return parseRefs(out), err
}

func (i *importer) remoteRefs(ctx context.Context, address string) (map[string]string, error) {
	out, err := i.git(ctx, i.signedIn(address), "ls-remote", "--refs", "--", address)
	there, _ := split(parseRefs(out))
	return there, err
}

// parseRefs reads lines of an object id and a ref name, separated by a space or a tab.
func parseRefs(out string) map[string]string {
	refs := map[string]string{}
	for line := range strings.Lines(out) {
		if f := strings.Fields(line); len(f) == 2 && strings.HasPrefix(f[1], "refs/") {
			refs[f[1]] = f[0]
		}
	}
	return refs
}

// split parts the refs a push may write from a server's own, whose names it returns in order.
func split(all map[string]string) (carried map[string]string, left []string) {
	carried = map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(all)) {
		if strings.HasPrefix(name, serverRefs) {
			left = append(left, name)
		} else {
			carried[name] = all[name]
		}
	}
	return carried, left
}

// head is the source's default branch, or nothing when it is not one of the branches.
func (i *importer) head(ctx context.Context, carried map[string]string) string {
	out, err := i.git(ctx, i.env, "-C", i.mirror, "symbolic-ref", "--quiet", "HEAD")
	name := strings.TrimSpace(out)
	if _, ok := carried[name]; err != nil || !ok {
		return ""
	}
	return strings.TrimPrefix(name, "refs/heads/")
}

// usesLargeFiles says whether an attributes file at the tip of a branch or a tag sends files to Git LFS.
func (i *importer) usesLargeFiles(ctx context.Context, carried map[string]string) bool {
	var tips []string
	for name := range carried {
		if strings.HasPrefix(name, "refs/heads/") || strings.HasPrefix(name, "refs/tags/") {
			tips = append(tips, name)
		}
	}
	slices.Sort(tips)
	for part := range slices.Chunk(tips, tipsAtOnce) {
		args := append([]string{"-C", i.mirror, "grep", "--name-only", "--fixed-strings", "filter=lfs"}, part...)
		// Git ends with an error when it finds nothing: what it printed is the answer.
		out, err := i.git(ctx, i.env, append(args, "--", ":(glob)**/.gitattributes")...)
		if out != "" {
			return true
		}
		if err != nil {
			i.s.Log().Debug("no large files found in these refs", slog.Any("result", err))
		}
	}
	return false
}
