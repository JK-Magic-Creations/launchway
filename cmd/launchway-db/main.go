//go:build unix

// Command launchway-db is the database delivery helper: a small static
// program that a pipeline step runs to read or change a database through the
// database's own migration engine (Alembic in this release), and that writes
// one result file (internal/dbadapter) saying what it did.
//
//	launchway-db <describe|current|pending|preview|apply|verify|revert|mark> \
//	    --engine alembic --dir /app --url-from DB_URL --url-to DATABASE_URL \
//	    [--config alembic.ini] [--command alembic] [--target heads] \
//	    [--lock-wait 10m] [--retries 10] [--retry-budget 15m] [--timeout 45m] \
//	    [--result db-result.json] [--sql db-preview.sql] [--outputs] [--pass-env NAME]...
//
// Exit codes: 0 done; 1 the engine failed; 2 refused before touching anything
// (bad input, an unsafe role, a database that is busy or cannot be reached, an
// unknown revision); 3 the verb is not supported. The exit code is always the
// one the result's error kind maps to (dbadapter.ErrorKind.ExitCode).
//
// The database address is read from the variable named by --url-from, which
// is then removed from the helper's own environment, and is given to the
// engine in the variable named by --url-to and nowhere else. It never appears
// in the result, the outputs file, standard output or standard error. The
// engine's environment holds only what --pass-env lists and a short list of
// settings (see internal/dbadapter/alembic DefaultPassEnv).
//
// Output files (--result, --sql) must be inside the working directory and must
// not be symbolic links. Revert and mark answer exit 3.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/jk-magic-creations/launchway/internal/dbadapter"
	"github.com/jk-magic-creations/launchway/internal/dbadapter/alembic"
	"github.com/jk-magic-creations/launchway/internal/dbadapter/pgsession"
)

// version is set at build time (-X main.version=…).
var version = "dev"

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

type options struct {
	engine, dir, config, command string
	urlFrom, urlTo, target       string
	lockWait, retryBudget        time.Duration
	timeout                      time.Duration
	retries                      int
	resultPath, sqlPath          string
	outputs                      bool
	passEnv                      listFlag
	set                          map[string]bool // the flags given on the command line
	release                      func()          // set by apply: lets go of the database lock, after the result is written
}

// beforeExecute is called once the input is checked, before anything runs; tests
// replace it to make the helper panic.
var beforeExecute = func() {}

// beforeRelease is called after the result is written and before the database lock is let go; tests replace it to
// look at what exists at that moment.
var beforeRelease = func() {}

var envName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

const refusedBadInput = dbadapter.ExitRefused

// run is main, with its streams: it returns the exit code.
func run(args []string, stdout, stderr io.Writer) (code int) {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: launchway-db <describe|current|pending|preview|apply|verify|revert|mark|self-check> [flags]")
		return refusedBadInput
	}
	verb := dbadapter.Verb(args[0])
	switch args[0] {
	case "version":
		fmt.Fprintln(stdout, version)
		return 0
	case "self-check":
		return selfCheck(stdout, stderr)
	}
	o, ok := parseFlags(args[1:], stderr)
	if !ok {
		return refusedBadInput
	}
	wantResult := o.resultPath
	o.resultPath = "" // nothing is written to it until the path has been checked

	// What the result needs to be scrubbed is known once the address is read;
	// until then nothing secret is in hand.
	var runner *alembic.Runner
	clean := func(s string) string {
		if runner != nil {
			return runner.CleanText(s, false)
		}
		return s
	}
	finishResult := func(r dbadapter.Result) dbadapter.Result {
		if runner != nil {
			return runner.FinishResult(r)
		}
		return r
	}
	res := dbadapter.Result{Format: dbadapter.Format, Verb: verb}
	var cwd string
	emit := func(r dbadapter.Result) int {
		r = finishResult(r)
		exit := r.ExitCode()
		if r.Format == "" {
			r.Format = dbadapter.Format
		}
		line := fmt.Sprintf("launchway-db %s: ok", r.Verb)
		if !r.OK && r.Error != nil {
			line = fmt.Sprintf("launchway-db %s: %s: %s", r.Verb, r.Error.Kind, r.Error.Message)
		}
		fmt.Fprintln(stdout, line)
		for _, m := range r.EngineMessages {
			if strings.HasPrefix(m, "warning: ") {
				fmt.Fprintln(stdout, m)
			}
		}
		if o.resultPath != "" {
			if err := dbadapter.WriteResult(o.resultPath, r); err != nil {
				fmt.Fprintln(stderr, "launchway-db: could not write the result:", clean(err.Error()))
				if exit == 0 {
					exit = dbadapter.ExitEngineFailed
				}
			}
		}
		if o.outputs && cwd != "" {
			if err := writeOutputs(r); err != nil {
				fmt.Fprintln(stderr, "launchway-db: could not write the outputs:", clean(err.Error()))
				if exit == 0 {
					exit = dbadapter.ExitEngineFailed
				}
			}
		}
		return exit
	}
	refuse := func(msg string) int {
		res.OK, res.Error = false, &dbadapter.Error{Kind: dbadapter.ErrInvalidInput, Message: msg}
		return emit(res)
	}
	// The database lock (apply) is let go after the result is written: a helper killed between the two would leave a
	// changed database with no result. Registered first, so it runs last, a panic included.
	defer func() {
		if o.release != nil {
			o.release()
		}
	}()
	// A result is written on every path, a panic included.
	defer func() {
		if rec := recover(); rec != nil {
			res.OK = false
			res.Error = &dbadapter.Error{Kind: dbadapter.ErrFailed, Message: "internal error in launchway-db: " + dbadapter.Scrub(fmt.Sprint(rec))}
			code = emit(res)
		}
	}()

	// The output paths are checked before anything is written. A result goes to
	// --result only once that path itself has passed; a refused --sql does not
	// stop a valid --result from carrying the refusal.
	var err error
	if cwd, err = os.Getwd(); err != nil {
		return refuse("cannot read the working directory")
	}
	pathProblem := checkOutputPaths(cwd, &o, wantResult)
	if pathProblem != nil {
		return refuse(pathProblem.Error())
	}
	if !verb.Valid() {
		return refuse(fmt.Sprintf("unknown verb %q", args[0]))
	}
	if o.engine != "alembic" {
		res.OK, res.Error = false, &dbadapter.Error{Kind: dbadapter.ErrNotSupported, Message: "only the alembic engine is supported"}
		return emit(res)
	}
	if verb == dbadapter.VerbRevert || verb == dbadapter.VerbMark {
		res.OK, res.Error = false, &dbadapter.Error{Kind: dbadapter.ErrNotSupported, Message: string(verb) + " is not supported in this release"}
		return emit(res)
	}
	dir, err := checkInput(o)
	if err != nil {
		return refuse(err.Error())
	}
	if verb == dbadapter.VerbPreview && o.sqlPath == "" {
		return refuse("preview needs --sql, the file to write the SQL to")
	}
	url := os.Getenv(o.urlFrom)
	// The address leaves the helper's own environment now: nothing the helper
	// starts later can inherit it, and nothing can read it back by accident.
	_ = os.Unsetenv(o.urlFrom)
	if url == "" {
		return refuse("the variable named by --url-from is empty or not set")
	}
	runner = &alembic.Runner{
		Command: o.command, Dir: dir, Config: o.config, URL: url, URLVar: o.urlTo,
		Unset: []string{o.urlFrom}, PassEnv: o.passEnv,
	}
	if err := checkAddress(url, o); err != nil {
		return refuse(err.Error())
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()

	beforeExecute()
	res = execute(ctx, runner, verb, &o, url)
	res.Verb = verb
	if res.Format == "" {
		res.Format = dbadapter.Format
	}
	code = emit(res)
	beforeRelease()
	return code
}

// checkAddress refuses an address, or an output request, that no verb may go on with. The rules for the address (no
// options, only known parameters, a TLS setting for a host that is not this machine) hold for every verb: a read verb
// hands the address to the engine just the same. The helper's own PG* variables need no check here: the engine never
// receives them (alembic.Runner), and apply, the one verb that opens a session of its own, refuses them.
func checkAddress(url string, o options) error {
	if err := dbadapter.CheckURL(url); err != nil {
		return err
	}
	if dbadapter.Family(url) == "postgresql" {
		if _, err := pgsession.Normalise(url); err != nil {
			return err
		}
	}
	if o.outputs && os.Getenv("LAUNCHWAY_OUTPUTS") == "" {
		return errors.New("--outputs needs LAUNCHWAY_OUTPUTS")
	}
	return nil
}

// parseFlags reads the flags that follow the verb. It prints its own usage
// errors and says whether to go on.
func parseFlags(args []string, stderr io.Writer) (options, bool) {
	var o options
	fs := flag.NewFlagSet("launchway-db", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.engine, "engine", "alembic", "the migration engine")
	fs.StringVar(&o.dir, "dir", "", "the project directory (absolute, or made absolute)")
	fs.StringVar(&o.config, "config", "", "the engine's configuration file")
	fs.StringVar(&o.command, "command", "alembic", "the engine's program")
	fs.StringVar(&o.urlFrom, "url-from", "DB_URL", "the variable holding the database address")
	fs.StringVar(&o.urlTo, "url-to", alembic.DefaultURLVar, "the variable the engine reads the address from")
	fs.StringVar(&o.target, "target", "heads", "heads, or a full revision id")
	fs.DurationVar(&o.lockWait, "lock-wait", pgsession.DefaultLockWait, "how long to wait for the database lock")
	fs.IntVar(&o.retries, "retries", 10, "retries after a lock timeout")
	fs.DurationVar(&o.retryBudget, "retry-budget", alembic.DefaultRetryBudget, "the longest all retrying may take")
	fs.DurationVar(&o.timeout, "timeout", 45*time.Minute, "the longest the whole run may take")
	fs.StringVar(&o.resultPath, "result", "", "where to write the result JSON")
	fs.StringVar(&o.sqlPath, "sql", "", "where to write the preview SQL")
	fs.BoolVar(&o.outputs, "outputs", false, "append the outputs to $LAUNCHWAY_OUTPUTS")
	fs.Var(&o.passEnv, "pass-env", "a variable the engine may inherit (repeatable)")
	if err := fs.Parse(args); err != nil {
		return o, false
	}
	o.set = map[string]bool{}
	fs.Visit(func(f *flag.Flag) { o.set[f.Name] = true })
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "launchway-db: unexpected arguments")
		return o, false
	}
	return o, true
}

// checkOutputPaths validates --result and --sql, and replaces them in o with
// their absolute forms; one that is refused is cleared, so nothing is written
// to it. It returns the first problem.
func checkOutputPaths(cwd string, o *options, wantResult string) error {
	var problem error
	if wantResult != "" {
		if abs, err := safeOutputPath(cwd, wantResult); err != nil {
			problem = err
		} else {
			o.resultPath = abs
		}
	}
	if o.sqlPath != "" {
		if abs, err := safeOutputPath(cwd, o.sqlPath); err != nil {
			if problem == nil {
				problem = err
			}
			o.sqlPath = ""
		} else {
			o.sqlPath = abs
		}
	}
	return problem
}

// StoreLimitedMarker is set (to 1) by the runner in the environment of a step that reads a secret store
// limited by branch and event. A pipeline cannot name LAUNCHWAY_* variables, so only the runner sets it.
const StoreLimitedMarker = "LAUNCHWAY_STORE_LIMITED"

// checkLimitedStep holds a step that reads a limited store to the flags that cannot start another program: no
// --command, and no .. part in --dir or --config. The project directory and the configuration file may be
// anywhere (the workspace, or the application's own image): they are code that the engine runs wherever it is,
// and the helper keeps the revision files it reads inside the project directory.
func checkLimitedStep(o options) error {
	why := " (the step reads a secret store limited by branch and event: " + StoreLimitedMarker + " is set)"
	if o.set["command"] {
		return errors.New("--command is not allowed" + why)
	}
	for _, p := range []struct{ flag, val string }{{"--dir", o.dir}, {"--config", o.config}} {
		if slices.Contains(strings.Split(filepath.ToSlash(p.val), "/"), "..") {
			return errors.New(p.flag + " must not have a .. part" + why)
		}
	}
	return nil
}

// checkInput validates the flags that name the project and the variables, and
// returns the project directory as an absolute path.
func checkInput(o options) (string, error) {
	if o.dir == "" {
		return "", errors.New("--dir is required")
	}
	if os.Getenv(StoreLimitedMarker) != "" {
		if err := checkLimitedStep(o); err != nil {
			return "", err
		}
	}
	dir, err := filepath.Abs(o.dir)
	if err != nil {
		return "", errors.New("--dir cannot be made absolute")
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "", errors.New("--dir is not a directory")
	}
	if !alembic.ValidTarget(o.target) {
		return "", errors.New("--target must be heads or a revision id")
	}
	if !envName.MatchString(o.urlTo) {
		return "", errors.New("--url-to must be an upper-case variable name (A-Z, 0-9, _)")
	}
	if o.urlFrom == "" || strings.ContainsAny(o.urlFrom, "=\x00") {
		return "", errors.New("--url-from must name a variable")
	}
	return dir, nil
}

func execute(ctx context.Context, r *alembic.Runner, verb dbadapter.Verb, o *options, url string) dbadapter.Result {
	res := dbadapter.Result{Format: dbadapter.Format, Verb: verb, Target: o.target}
	fail := func(e dbadapter.Error) dbadapter.Result { res.OK, res.Error = false, &e; return res }
	switch verb {
	case dbadapter.VerbDescribe:
		d, err := r.Describe(ctx)
		if err != nil {
			return fail(dbadapter.Error{Kind: dbadapter.ErrFailed, Message: err.Error()})
		}
		res.Describe, res.OK = &d, true
		return res
	case dbadapter.VerbCurrent:
		cur, err := r.Current(ctx)
		if err != nil {
			return fail(errOf(err))
		}
		res.RevisionBefore, res.RevisionAfter, res.OK = alembic.IDs(cur), alembic.IDs(cur), true
		return res
	case dbadapter.VerbPending, dbadapter.VerbVerify, dbadapter.VerbPreview:
		p, perr := r.Plan(ctx, o.target)
		res.RevisionBefore, res.RevisionAfter = p.Before, p.Before
		if perr != nil {
			return fail(*perr)
		}
		res.Changes = p.Changes
		if verb == dbadapter.VerbPreview && !p.Done {
			if o.sqlPath == "" {
				return fail(dbadapter.Error{Kind: dbadapter.ErrFailed, Message: "preview needs --sql"})
			}
			r.Preview(ctx, &res, p.Current, o.target, o.sqlPath)
			if res.PreviewError != nil {
				e := *res.PreviewError
				res.PreviewError = nil
				return fail(e)
			}
		}
		res.OK = true
		return res
	case dbadapter.VerbApply:
		return apply(ctx, r, o, url)
	}
	return fail(dbadapter.Error{Kind: dbadapter.ErrNotSupported, Message: string(verb) + " is not supported"})
}

// errOf is the result error of a failed read: the kind the read chose (an
// unknown revision is one) or failed.
func errOf(err error) dbadapter.Error {
	if e, ok := alembic.ErrorOf(err); ok {
		return e
	}
	return dbadapter.Error{Kind: dbadapter.ErrFailed, Message: err.Error()}
}

// apply takes the lock and runs every check before the engine is asked
// anything, and holds the one session until the result is made.
func apply(ctx context.Context, r *alembic.Runner, o *options, url string) dbadapter.Result {
	res := dbadapter.Result{Format: dbadapter.Format, Verb: dbadapter.VerbApply, Target: o.target}
	if dbadapter.Family(url) != "postgresql" {
		res.Error = &dbadapter.Error{Kind: dbadapter.ErrNotSupported, Message: "apply supports PostgreSQL databases only in this release"}
		return res
	}
	sess, err := pgsession.Open(ctx, pgsession.Options{URL: url, LockWait: o.lockWait})
	if err != nil {
		var pe *pgsession.Error
		if errors.As(err, &pe) {
			res.Error = &dbadapter.Error{Kind: pe.Kind, Message: pe.Message}
		} else {
			res.Error = &dbadapter.Error{Kind: dbadapter.ErrUnavailable, Message: "could not open the database session"}
		}
		return res
	}
	o.release = func() { sess.Close(ctx) }
	res = r.Apply(ctx, alembic.ApplyOptions{
		Target: o.target, Transactional: true, Retries: o.retries, SQLPath: o.sqlPath,
		RetryBudget:   o.retryBudget,
		BeforeUpgrade: sess.StillHeld,
	})
	for _, w := range sess.Warnings() {
		res.EngineMessages = append([]string{"warning: " + w}, res.EngineMessages...)
	}
	if len(res.EngineMessages) > dbadapter.MaxEngineMessages {
		res.EngineMessages = res.EngineMessages[:dbadapter.MaxEngineMessages]
	}
	return res
}

// writeOutputs appends the step outputs to $LAUNCHWAY_OUTPUTS.
func writeOutputs(r dbadapter.Result) error {
	path := os.Getenv("LAUNCHWAY_OUTPUTS")
	if path == "" {
		return errors.New("LAUNCHWAY_OUTPUTS is not set")
	}
	outcome := "failed"
	switch {
	case r.OK && len(r.Changes) == 0:
		outcome = "no_change"
	case r.OK:
		outcome = "applied"
	case r.Error != nil:
		outcome = string(r.Error.Kind)
	}
	var b strings.Builder
	for _, kv := range [][2]string{
		{"outcome", outcome},
		{"revision_before", strings.Join(r.RevisionBefore, ",")},
		{"revision_after", strings.Join(r.RevisionAfter, ",")},
		{"changes", fmt.Sprint(len(r.Changes))},
		{"sql_sha256", r.SQLSHA256},
	} {
		fmt.Fprintf(&b, "%s=%s\n", kv[0], strings.NewReplacer("\n", " ", "\r", " ").Replace(kv[1]))
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return errors.New("cannot open the outputs file")
	}
	defer f.Close()
	_, err = f.WriteString(b.String())
	return err
}

// safeOutputPath returns the absolute form of p if it is inside cwd and is not
// (and does not go through) a symbolic link.
func safeOutputPath(cwd, p string) (string, error) {
	root, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return "", errors.New("cannot resolve the working directory")
	}
	abs := p
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, abs)
	}
	abs = filepath.Clean(abs)
	name := filepath.Base(abs)
	parent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", fmt.Errorf("the directory of %s does not exist", name)
	}
	rel, err := filepath.Rel(root, filepath.Join(parent, name))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%s is outside the working directory", name)
	}
	full := filepath.Join(parent, name)
	if st, err := os.Lstat(full); err == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%s is a symbolic link", name)
		}
		if !st.Mode().IsRegular() {
			return "", fmt.Errorf("%s is not a regular file", name)
		}
	}
	return full, nil
}

// selfCheck proves, without a database, that this build can do the helper's
// work: it starts itself as a child through the same runner that starts the
// engine (a process group, a limited environment, an address given by
// variable and scrubbed from what comes back), and runs the contract, the
// address handling and the output parser on built-in samples. A binary that
// is the wrong build (no unix process control, a missing piece) fails here and
// not in a pipeline.
func selfCheck(stdout, stderr io.Writer) int {
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(stderr, "launchway-db self-check: cannot find itself:", err)
		return dbadapter.ExitEngineFailed
	}
	problems := selfCheckProblems(exe)
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(stderr, "launchway-db self-check:", p)
		}
		return dbadapter.ExitEngineFailed
	}
	fmt.Fprintf(stdout, "launchway-db self-check: ok (%s, %s)\n", version, runtime.GOOS+"/"+runtime.GOARCH)
	return 0
}

// selfCheckProblems runs the checks; exe is the program to start as the child.
func selfCheckProblems(exe string) (problems []string) {
	bad := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	// the contract: a result survives a write and a strict read
	if b, err := dbadapter.Marshal(dbadapter.Result{Format: dbadapter.Format, Verb: dbadapter.VerbCurrent, OK: true}); err != nil {
		bad("the contract does not marshal: %v", err)
	} else if _, err := dbadapter.ParseResult(b); err != nil {
		bad("the contract does not read back: %v", err)
	}
	// the address: a password is found and hidden, a remote address with no TLS setting is refused
	const sample = "postgresql+asyncpg://app:Sample-Secret-1@db.example/shop?ssl=true"
	if err := dbadapter.CheckURL(sample); err != nil {
		bad("an address was refused: %v", err)
	}
	if got := dbadapter.Scrub("x Sample-Secret-1 y", dbadapter.URLSecrets(sample)...); strings.Contains(got, "Sample-Secret-1") {
		bad("a password was not hidden")
	}
	if n, err := pgsession.Normalise(sample); err != nil || !strings.Contains(n, "sslmode=verify-full") {
		bad("the address was not normalised: %v", err)
	}
	if _, err := pgsession.Normalise("postgresql://app@db.example/shop"); err == nil {
		bad("an address with no TLS setting was accepted")
	}
	// the parser
	const rev = "Rev: 1a2b (head)\nParent: <base>\nPath: /app/m/v/1a2b_x.py\n\n    first\n"
	if revs, err := alembic.ParseRevisions(rev); err != nil || len(revs) != 1 || !revs[0].Head {
		bad("the output parser failed: %v", err)
	}
	// process control: start this program through the engine runner
	t := &alembic.Runner{Command: exe, URL: sample, Unset: []string{"SELF_CHECK_SECRET"}, CommandTimeout: 20 * time.Second}
	out, err := t.Run(context.Background(), "version")
	switch {
	case err != nil:
		bad("could not start itself as a child: %v", err)
	case out.ExitCode != 0 || strings.TrimSpace(out.Stdout) != version:
		bad("the child answered %q (exit %d), want %q", strings.TrimSpace(out.Stdout), out.ExitCode, version)
	}
	return problems
}
