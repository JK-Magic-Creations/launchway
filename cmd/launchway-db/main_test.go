//go:build unix

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway/internal/dbadapter"
	"github.com/jk-magic-creations/launchway/internal/dbadapter/pgsession"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

const (
	revA = "1a2b3c4d5e6f"
	revB = "2b3c4d5e6f70"
	revC = "3c4d5e6f7081"
	revD = "4d5e6f708192"
	// a password that every parser splits differently
	oddPassword = "p/ss#w rd9!x"
)

// alembicTestdata is absolute: the tests change directory.
var alembicTestdata = func() string {
	p, err := filepath.Abs("../../internal/dbadapter/alembic/testdata")
	if err != nil {
		panic(err)
	}
	return p
}()

func rnd() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// world is a working directory, a project, a fake alembic and a database.
type world struct {
	t        *testing.T
	work     string // the step's working directory
	proj     string
	fakeDir  string
	outputs  string
	admin    *pgx.Conn
	base     *url.URL
	db       string
	role     string
	url      string
	password string
}

func newWorld(t *testing.T, project string) *world {
	t.Helper()
	if !testdb.Postgres() {
		t.Skip("needs PostgreSQL: set " + testdb.EnvVar)
	}
	w := &world{t: t, work: t.TempDir(), fakeDir: t.TempDir()}
	w.work, _ = filepath.EvalSymlinks(w.work)
	w.proj = filepath.Join(w.work, "app")
	if err := os.CopyFS(w.proj, os.DirFS(filepath.Join(alembicTestdata, "proj", project))); err != nil {
		t.Fatal(err)
	}
	t.Chdir(w.work)
	w.outputs = filepath.Join(w.work, "outputs")
	t.Setenv("LAUNCHWAY_OUTPUTS", w.outputs)
	t.Setenv("FAKE_DIR", w.fakeDir)

	base, err := url.Parse(os.Getenv(testdb.EnvVar))
	if err != nil {
		t.Fatal(err)
	}
	w.base = base
	ctx := context.Background()
	if w.admin, err = pgx.Connect(ctx, base.String()); err != nil {
		t.Fatal(err)
	}
	w.db, w.role, w.password = "lwdb_"+rnd(), "lwrole_"+rnd(), oddPassword
	w.sql("CREATE DATABASE " + w.db)
	w.sql("REVOKE CONNECT ON DATABASE " + w.db + " FROM PUBLIC")
	w.makeRole(w.role, "")
	t.Cleanup(func() {
		_, _ = w.admin.Exec(ctx, "DROP DATABASE IF EXISTS "+w.db+" WITH (FORCE)")
		_, _ = w.admin.Exec(ctx, "DROP OWNED BY "+w.role)
		_, _ = w.admin.Exec(ctx, "DROP ROLE IF EXISTS "+w.role)
		_ = w.admin.Close(ctx)
	})
	w.url = w.urlFor(w.role)
	w.recorded("heads.out", "linear-heads.stdout")
	w.recorded("history.out", "linear-history.stdout")
	w.recorded("current.out", "empty-current.stdout")
	return w
}

func (w *world) sql(q string) {
	w.t.Helper()
	if _, err := w.admin.Exec(context.Background(), q); err != nil {
		w.t.Fatalf("%s: %v", q, err)
	}
}

func (w *world) makeRole(name, opts string) {
	w.sql("CREATE ROLE " + name + " LOGIN PASSWORD '" + w.password + "' " + opts)
	w.sql("GRANT CONNECT ON DATABASE " + w.db + " TO " + name)
	w.sql("ALTER ROLE " + name + " SET lock_timeout = '5s'")
	w.sql("ALTER ROLE " + name + " SET statement_timeout = '1min'")
}

func (w *world) urlFor(role string) string {
	u := *w.base
	u.User = url.UserPassword(role, w.password)
	u.Path = "/" + w.db
	return u.String()
}

func (w *world) recorded(name, fixture string) {
	b, err := os.ReadFile(filepath.Join(alembicTestdata, "1.20.1", fixture))
	if err != nil {
		w.t.Fatal(err)
	}
	w.put(name, strings.ReplaceAll(string(b), "/app", w.proj))
}

func (w *world) put(name, content string) {
	if err := os.WriteFile(filepath.Join(w.fakeDir, name), []byte(content), 0o755); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) calls() string {
	b, _ := os.ReadFile(filepath.Join(w.fakeDir, "calls"))
	return string(b)
}

type outcome struct {
	code           int
	stdout, stderr string
}

// run runs the helper as a step would: the address in DB_URL, the working
// directory the world's, the fake alembic as the engine.
func (w *world) run(verb string, extra ...string) outcome {
	w.t.Helper()
	w.t.Setenv("DB_URL", w.url)
	script, err := filepath.Abs(filepath.Join(alembicTestdata, "fake", "alembic"))
	if err != nil {
		w.t.Fatal(err)
	}
	args := append([]string{verb, "--engine", "alembic", "--dir", "app", "--command", script,
		"--url-from", "DB_URL", "--url-to", "DATABASE_URL", "--pass-env", "FAKE_DIR",
		"--lock-wait", "1s", "--result", "db-result.json", "--sql", "db-preview.sql", "--outputs"}, extra...)
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return outcome{code, out.String(), errb.String()}
}

func (w *world) result() dbadapter.Result {
	w.t.Helper()
	r, err := dbadapter.ReadResult(filepath.Join(w.work, "db-result.json"))
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

func (w *world) readOutputs() string {
	b, _ := os.ReadFile(w.outputs)
	return string(b)
}

func TestSelfCheck(t *testing.T) {
	var out bytes.Buffer
	// it starts itself as a child, so it needs the built binary
	bin := filepath.Join(t.TempDir(), "launchway-db")
	if o, err := exec.Command("go", "build", "-ldflags", "-X main.version=9.9.9", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, o)
	}
	// a program that does not answer "version" as this build does fails the check
	if p := selfCheckProblems("/bin/true"); len(p) == 0 {
		t.Error("a wrong child passed the self-check")
	}
	if p := selfCheckProblems(filepath.Join(t.TempDir(), "missing")); len(p) == 0 {
		t.Error("a missing child passed the self-check")
	}
	o, err := exec.Command(bin, "self-check").CombinedOutput()
	if err != nil || !strings.Contains(string(o), "ok (9.9.9,") {
		t.Fatalf("%v: %s", err, o)
	}
	_ = out
}

func TestApplyWithNothingPending(t *testing.T) {
	w := newWorld(t, "linear")
	w.recorded("current.out", "linear-current-head.stdout")
	o := w.run("apply")
	if o.code != 0 {
		t.Fatalf("%+v", o)
	}
	r := w.result()
	if !r.OK || len(r.Changes) != 0 || r.RevisionAfter[0] != revC {
		t.Errorf("%+v", r)
	}
	if strings.Contains(w.calls(), "upgrade") {
		t.Errorf("upgrade ran: %q", w.calls())
	}
	if got := w.readOutputs(); !strings.Contains(got, "outcome=no_change\n") || !strings.Contains(got, "changes=0\n") {
		t.Errorf("outputs:\n%s", got)
	}
}

func TestApplyOneChangeSetOnTheRealDatabase(t *testing.T) {
	w := newWorld(t, "linear")
	w.recorded("current.out.2", "linear-current-head.stdout")
	w.put("preview.out", "BEGIN;\nCREATE TABLE orders ();\nCOMMIT;\n")
	w.put("upgrade.sh", `echo "INFO  [alembic.runtime.migration] Will assume transactional DDL." >&2
echo "INFO  [alembic.runtime.migration] Running upgrade  -> 1a2b3c4d5e6f, create shop tables" >&2
`)
	o := w.run("apply")
	if o.code != 0 {
		t.Fatalf("%+v", o)
	}
	r := w.result()
	if !r.OK || len(r.Changes) != 3 || r.RevisionAfter[0] != revC || len(r.RevisionBefore) != 0 {
		t.Fatalf("%+v", r)
	}
	if !r.Changes[0].Transactional || r.Changes[0].Checksum == "" || r.SQLFile != "db-preview.sql" {
		t.Errorf("%+v", r.Changes[0])
	}
	if err := dbadapter.VerifySQL(filepath.Join(w.work, "db-preview.sql"), r.SQLSHA256); err != nil {
		t.Error(err)
	}
	got := w.readOutputs()
	for _, want := range []string{"outcome=applied\n", "revision_before=\n", "revision_after=" + revC + "\n", "changes=3\n", "sql_sha256=" + r.SQLSHA256 + "\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("outputs lack %q:\n%s", want, got)
		}
	}
	// the lock was released with the session
	s, err := pgsession.Open(context.Background(), pgsession.Options{URL: w.url, LockWait: time.Second})
	if err != nil {
		t.Fatalf("the lock was not released: %v", err)
	}
	s.Close(context.Background())
}

func TestAnUnsafeRoleIsRefusedBeforeAlembicIsAsked(t *testing.T) {
	w := newWorld(t, "linear")
	su := "lwsuper_" + rnd()
	w.makeRole(su, "SUPERUSER")
	t.Cleanup(func() { _, _ = w.admin.Exec(context.Background(), "DROP ROLE IF EXISTS "+su) })
	w.url = w.urlFor(su)
	o := w.run("apply")
	if o.code != 2 {
		t.Fatalf("%+v", o)
	}
	if r := w.result(); r.OK || r.Error.Kind != dbadapter.ErrUnsafeRole {
		t.Errorf("%+v", r)
	}
	if c := w.calls(); c != "" {
		t.Errorf("alembic was run before the checks: %q", c)
	}
}

func TestABusyDatabaseIsRefusedBeforeAlembicIsAsked(t *testing.T) {
	w := newWorld(t, "linear")
	held, err := pgsession.Open(context.Background(), pgsession.Options{URL: w.url, LockWait: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close(context.Background())
	o := w.run("apply", "--lock-wait", "400ms")
	if o.code != 2 {
		t.Fatalf("%+v", o)
	}
	if r := w.result(); r.OK || r.Error.Kind != dbadapter.ErrBusy {
		t.Errorf("%+v", r)
	}
	if c := w.calls(); c != "" {
		t.Errorf("alembic was run without the lock: %q", c)
	}
}

func TestAnUnknownRevisionExitsTwoAndNeverUpgrades(t *testing.T) {
	w := newWorld(t, "linear")
	w.recorded("current.out", "unknown-current.stdout")
	w.put("current.exit", "255")
	o := w.run("apply")
	if o.code != 2 {
		t.Fatalf("%+v", o)
	}
	if r := w.result(); r.OK || r.Error.Kind != dbadapter.ErrUnknownRevision {
		t.Errorf("%+v", r)
	}
	if c := w.calls(); strings.Contains(c, "upgrade") {
		t.Errorf("upgrade ran: %q", c)
	}
	if got := w.readOutputs(); !strings.Contains(got, "outcome=unknown_revision\n") {
		t.Errorf("outputs:\n%s", got)
	}
}

func TestTwoHeadsExitTwo(t *testing.T) {
	w := newWorld(t, "branch")
	w.recorded("heads.out", "branch-heads.stdout")
	w.recorded("history.out", "branch-history.stdout")
	o := w.run("apply")
	if o.code != 2 || w.result().Error.Kind != dbadapter.ErrMultipleHeads || strings.Contains(w.calls(), "upgrade") {
		t.Fatalf("%+v %q", o, w.calls())
	}
}

func TestReadOnlyVerbs(t *testing.T) {
	w := newWorld(t, "linear")
	w.recorded("current.out", "linear-current-mid.stdout")
	if o := w.run("current"); o.code != 0 || len(w.result().RevisionBefore) != 1 || w.result().RevisionBefore[0] != revB {
		t.Fatalf("current %+v %+v", o, w.result())
	}
	if o := w.run("pending"); o.code != 0 || len(w.result().Changes) != 1 || w.result().Changes[0].ID != revC {
		t.Fatalf("pending %+v %+v", o, w.result())
	}
	w.put("preview.out", "BEGIN;\nCOMMIT;\n")
	if o := w.run("preview"); o.code != 0 || w.result().SQLSHA256 == "" {
		t.Fatalf("preview %+v %+v", o, w.result())
	}
	w.put("preview.exit", "255")
	if o := w.run("preview"); o.code != 3 || w.result().Error.Kind != dbadapter.ErrNotSupported {
		t.Fatalf("a preview that cannot be made is exit 3: %+v %+v", o, w.result())
	}
	if o := w.run("verify"); o.code != 0 {
		t.Fatalf("verify %+v", o)
	}
	w.put("version.out", "alembic 1.20.1\n")
	if o := w.run("describe"); o.code != 0 || w.result().Describe == nil || w.result().Describe.EngineVersion != "1.20.1" {
		t.Fatalf("describe %+v", o)
	}
	for _, v := range []string{"revert", "mark"} {
		if o := w.run(v); o.code != 3 || w.result().Error.Kind != dbadapter.ErrNotSupported {
			t.Errorf("%s: %+v", v, o)
		}
	}
	if o := w.run("apply", "--engine", "flyway"); o.code != 3 {
		t.Errorf("another engine: %+v", o)
	}
}

func TestInputIsRefusedWithExitTwoAndNothingIsRun(t *testing.T) {
	w := newWorld(t, "linear")
	cases := map[string][]string{
		"no dir":           {"--dir", ""},
		"missing dir":      {"--dir", "no-such-dir"},
		"option target":    {"--target", "--sql"},
		"relative target":  {"--target", "+1"},
		"sql outside":      {"--sql", "../escape.sql"},
		"result outside":   {"--result", "../escape.json"},
		"absolute outside": {"--sql", filepath.Join(os.TempDir(), "x-"+rnd()+".sql")},
	}
	for name, extra := range cases {
		os.Remove(filepath.Join(w.work, "db-result.json"))
		o := w.run("apply", extra...)
		if o.code != 2 {
			t.Errorf("%s: %+v", name, o)
		}
		if c := w.calls(); c != "" {
			t.Errorf("%s: alembic was run: %q", name, c)
		}
		if _, err := os.Stat(filepath.Join(w.work, "..", "escape.json")); err == nil {
			t.Errorf("%s: a result was written outside", name)
		}
	}
	// a short password cannot be hidden safely
	u := *w.base
	u.User = url.UserPassword("app", "short")
	w.url = u.String()
	o := w.run("apply")
	if o.code != 2 || strings.Contains(o.stdout+o.stderr, "short@") {
		t.Errorf("short password: %+v", o)
	}
	if r := w.result(); r.OK || !strings.Contains(r.Error.Message, "fewer than") {
		t.Errorf("%+v", r)
	}
	// an empty address
	w.url = ""
	if o := w.run("apply"); o.code != 2 {
		t.Errorf("empty address: %+v", o)
	}
}

func TestASymbolicLinkIsNotAnOutputPath(t *testing.T) {
	w := newWorld(t, "linear")
	target := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"db-preview.sql", "db-result.json"} {
		if err := os.Symlink(target, filepath.Join(w.work, name)); err != nil {
			t.Fatal(err)
		}
	}
	w.recorded("current.out", "linear-current-head.stdout")
	flag := "--sql"
	if o := w.run("apply", flag, "db-preview.sql"); o.code != 2 || !strings.Contains(o.stdout, "symbolic link") {
		t.Fatalf("%+v", o)
	}
	if b, _ := os.ReadFile(target); string(b) != "keep" {
		t.Fatalf("the link target was overwritten: %q", b)
	}
	// a directory that is a link to outside is refused too
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(w.work, "out")); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(w.work, "db-result.json"))
	if o := w.run("apply", "--sql", "out/p.sql"); o.code != 2 {
		t.Fatalf("%+v", o)
	}
	if _, err := os.Stat(filepath.Join(outside, "p.sql")); err == nil {
		t.Error("a file was written through a linked directory")
	}
}

// Every artifact and every line the helper prints, grepped for the address and each form of its password.
func TestTheAddressIsInNoArtifactAndNoLog(t *testing.T) {
	w := newWorld(t, "linear")
	w.recorded("current.out.2", "linear-current-head.stdout")
	// the engine echoes the address in its output and its errors, as a careless one might
	echo := `echo "connecting to $DATABASE_URL as password $(echo "$DATABASE_URL" | sed 's/.*://; s/@.*//')" >&2
echo "INFO Running upgrade  -> 1a2b3c4d5e6f, first" >&2
echo "$DATABASE_URL" >&2
`
	w.put("preview.out", "-- target "+"$DATABASE_URL"+"\nBEGIN;\nCOMMIT;\n")
	w.put("preview.sh", `echo "-- for $DATABASE_URL"; echo BEGIN\n`)
	w.put("upgrade.sh", echo+"echo \"FAILED: $DATABASE_URL\"\nexit 1\n")
	o := w.run("apply")
	if o.code != 1 {
		t.Fatalf("%+v", o)
	}
	forms := dbadapter.URLSecrets(w.url)
	forms = append(forms, w.password, url.QueryEscape(w.password), url.PathEscape(w.password), w.role, w.base.Hostname())
	var artifacts []string
	for _, p := range []string{"db-result.json", "db-preview.sql", "outputs"} {
		b, _ := os.ReadFile(filepath.Join(w.work, p))
		artifacts = append(artifacts, p+"\n"+string(b))
	}
	artifacts = append(artifacts, "stdout\n"+o.stdout, "stderr\n"+o.stderr)
	// and nothing the helper left in its working directory
	_ = filepath.WalkDir(w.work, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && !strings.Contains(p, string(filepath.Separator)+"app"+string(filepath.Separator)) {
			b, _ := os.ReadFile(p)
			artifacts = append(artifacts, p+"\n"+string(b))
		}
		return nil
	})
	for _, text := range artifacts {
		for _, f := range forms {
			if f != "" && strings.Contains(text, f) {
				t.Errorf("%q is in %s", f, strings.SplitN(text, "\n", 2)[0])
			}
		}
	}
	if r := w.result(); r.OK || r.Error.Kind != dbadapter.ErrFailed {
		t.Errorf("%+v", r)
	}
	// the helper's own environment no longer has the address
	if os.Getenv("DB_URL") != "" {
		t.Error("--url-from was left in the helper's environment")
	}
}

func TestAResultIsWrittenWhenTheHelperPanics(t *testing.T) {
	w := newWorld(t, "linear")
	beforeExecute = func() { panic("boom with " + w.url) }
	defer func() { beforeExecute = func() {} }()
	o := w.run("current")
	if o.code != 1 {
		t.Fatalf("%+v", o)
	}
	r := w.result()
	if r.OK || r.Error == nil || !strings.Contains(r.Error.Message, "internal error") {
		t.Errorf("%+v", r)
	}
	if strings.Contains(o.stdout+o.stderr+r.Error.Message, w.password) || strings.Contains(r.Error.Message, w.base.Hostname()) {
		t.Errorf("the panic text carried the address: %q", r.Error.Message)
	}
}

func TestSIGTERMStopsAlembicAndAResultIsWritten(t *testing.T) {
	w := newWorld(t, "linear")
	w.put("upgrade.sh", `
trap 'echo stopped > "$FAKE_DIR/got-term"; exit 143' TERM
echo started > "$FAKE_DIR/started"
sleep 30 &
wait
`)
	done := make(chan outcome, 1)
	go func() { done <- w.run("apply") }()
	deadline := time.Now().Add(15 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(w.fakeDir, "started")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("alembic never started")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// the signal goes to this process, as the runner's would go to the helper
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case o := <-done:
		if o.code != 1 {
			t.Errorf("%+v", o)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the helper did not stop on SIGTERM")
	}
	if _, err := os.Stat(filepath.Join(w.fakeDir, "got-term")); err != nil {
		t.Error("alembic was not sent SIGTERM")
	}
	if r := w.result(); r.OK || r.Error == nil {
		t.Errorf("%+v", r)
	}
	// the session was closed: the lock is free
	s, err := pgsession.Open(context.Background(), pgsession.Options{URL: w.urlFor(w.role), LockWait: 5 * time.Second})
	if err != nil {
		t.Fatalf("the lock was left held: %v", err)
	}
	s.Close(context.Background())
}

func TestNotPostgreSQLIsNotSupportedForApply(t *testing.T) {
	w := newWorld(t, "linear")
	w.url = "sqlite:///" + filepath.Join(w.work, "x.db")
	if o := w.run("apply"); o.code != 3 {
		t.Fatalf("%+v", o)
	}
}

// The session that holds the lock is checked before the engine upgrades: when
// the lock is gone (the server ended the session), nothing is run.
func TestAnUpgradeDoesNotRunWhenTheLockWasLost(t *testing.T) {
	w := newWorld(t, "linear")
	w.recorded("history.out", "linear-history.stdout")
	w.put("history.sh", "cat \"$FAKE_DIR/history.out\"\nsleep 2\n") // time to end the session
	done := make(chan outcome, 1)
	go func() { done <- w.run("apply") }()
	deadline := time.Now().Add(15 * time.Second)
	for !strings.Contains(w.calls(), "history") {
		if time.Now().After(deadline) {
			t.Fatal("alembic never read the history")
		}
		time.Sleep(20 * time.Millisecond)
	}
	w.sql("select pg_terminate_backend(pid) from pg_stat_activity where application_name = 'launchway-db' and datname = '" + w.db + "'")
	o := <-done
	if o.code != 1 {
		t.Fatalf("%+v", o)
	}
	if strings.Contains(w.calls(), "upgrade heads") {
		t.Errorf("the upgrade ran without the lock: %q", w.calls())
	}
	if r := w.result(); r.OK || !strings.Contains(r.Error.Message, "lock") {
		t.Errorf("%+v", r)
	}
}

// The same, through the command line: --pass-env cannot bring back LAUNCHWAY_* or the --url-from variable.
func TestPassEnvCannotLetSecretsThrough(t *testing.T) {
	w := newWorld(t, "linear")
	t.Setenv("STORE_SECRET_SENTINEL", "store-sentinel-value")
	t.Setenv("LAUNCHWAY_X", "lwx-sentinel")
	t.Setenv("LISTED_BY_CALLER", "listed-ok")
	w.recorded("current.out", "linear-current-head.stdout")
	o := w.run("current", "--pass-env", "LAUNCHWAY_X", "--pass-env", "DB_URL", "--pass-env", "LISTED_BY_CALLER")
	if o.code != 0 {
		t.Fatalf("%+v", o)
	}
	b, err := os.ReadFile(filepath.Join(w.fakeDir, "env.current.1"))
	if err != nil {
		t.Fatal(err)
	}
	env := string(b)
	for _, bad := range []string{"STORE_SECRET_SENTINEL", "store-sentinel-value", "LAUNCHWAY_X", "lwx-sentinel", "LAUNCHWAY_OUTPUTS", "DB_URL="} {
		if strings.Contains(env, bad) {
			t.Errorf("%q reached the engine:\n%s", bad, env)
		}
	}
	if !strings.Contains(env, "LISTED_BY_CALLER=listed-ok") || !strings.Contains(env, "DATABASE_URL=") {
		t.Errorf("what is allowed is missing:\n%s", env)
	}
}

// The read verbs never open a session, so nothing checks the helper's own environment for them: a PG* variable
// that --pass-env names must not reach the engine either (PGOPTIONS, PGSERVICE and the like change what the
// engine's driver sends), except the three the driver may read.
func TestPassEnvCannotBringBackPGVariablesOnAReadVerb(t *testing.T) {
	w := newWorld(t, "linear")
	for _, kv := range [][2]string{{"PGOPTIONS", "-c lock_timeout=0"}, {"PGSERVICE", "svc-sentinel"}, {"PGHOST", "host-sentinel"},
		{"PGSSLROOTCERT", "/ca.pem"}, {"PGAPPNAME", "app"}, {"PGSSLMODE", "require"}} {
		t.Setenv(kv[0], kv[1])
	}
	w.recorded("current.out", "linear-current-head.stdout")
	o := w.run("current", "--pass-env", "PGOPTIONS", "--pass-env", "PGSERVICE", "--pass-env", "PGHOST", "--pass-env", "PGSSLROOTCERT", "--pass-env", "PGAPPNAME")
	if o.code != 0 {
		t.Fatalf("%+v", o)
	}
	b, err := os.ReadFile(filepath.Join(w.fakeDir, "env.current.1"))
	if err != nil {
		t.Fatal(err)
	}
	env := string(b)
	for _, bad := range []string{"PGOPTIONS", "PGSERVICE", "PGHOST", "svc-sentinel", "host-sentinel", "lock_timeout"} {
		if strings.Contains(env, bad) {
			t.Errorf("%q reached the engine:\n%s", bad, env)
		}
	}
	for _, want := range []string{"PGSSLROOTCERT=/ca.pem", "PGAPPNAME=app", "PGSSLMODE=require"} {
		if !strings.Contains(env, want) {
			t.Errorf("%q is missing:\n%s", want, env)
		}
	}
}

// When the runner says that the step reads a limited store (LAUNCHWAY_STORE_LIMITED), the helper refuses the
// flags that name a program to run, and --dir and --config that are not paths inside the workspace.
func TestALimitedStoresStepMayNotNameAProgramOrALocationOutsideTheWorkspace(t *testing.T) {
	w := newWorld(t, "linear")
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(w.work, "link")); err != nil {
		t.Fatal(err)
	}
	// the engine is found on the path, as a step that is not allowed --command would find it
	t.Setenv("PATH", filepath.Dir(mustAbs(t, filepath.Join(alembicTestdata, "fake", "alembic")))+string(os.PathListSeparator)+os.Getenv("PATH"))
	call := func(extra ...string) (int, dbadapter.Result) {
		t.Setenv("DB_URL", w.url) // the helper unsets it once it has read it
		args := append([]string{"current", "--engine", "alembic", "--url-from", "DB_URL", "--lock-wait", "1s", "--pass-env", "FAKE_DIR", "--result", "db-result.json"}, extra...)
		var out, errb bytes.Buffer
		code := run(args, &out, &errb)
		return code, w.result()
	}
	t.Setenv("LAUNCHWAY_STORE_LIMITED", "1")
	for name, extra := range map[string][]string{
		"--command":            {"--dir", "app", "--command", "alembic"},
		"--dir absolute":       {"--dir", w.proj},
		"--dir leaves":         {"--dir", "../" + filepath.Base(w.work) + "/app"},
		"--dir through a link": {"--dir", "link"},
		"--config absolute":    {"--dir", "app", "--config", "/etc/hosts"},
		"--config leaves":      {"--dir", "app", "--config", "../x.ini"},
	} {
		code, r := call(extra...)
		if code != 2 || r.OK || r.Error == nil || r.Error.Kind != dbadapter.ErrInvalidInput || !strings.Contains(r.Error.Message, "LAUNCHWAY_STORE_LIMITED") {
			t.Errorf("%s: %d %+v", name, code, r)
		}
	}
	// inside the workspace, and without --command, it runs
	if code, r := call("--dir", "app"); code != 0 || !r.OK {
		t.Errorf("a plain call was refused: %d %+v", code, r)
	}
	// not set: the same flags are accepted
	t.Setenv("LAUNCHWAY_STORE_LIMITED", "")
	if code, r := call("--dir", w.proj, "--command", "alembic"); code != 0 || !r.OK {
		t.Errorf("unset marker: %d %+v %+v", code, r, r.Error)
	}
}

func mustAbs(t *testing.T, p string) string {
	t.Helper()
	a, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestExitCodeAlwaysMatchesTheKindInTheResult(t *testing.T) {
	w := newWorld(t, "linear")
	for name, extra := range map[string][]string{
		"bad target":  {"--target", "--sql"},
		"missing dir": {"--dir", "nope"},
		"bad url-to":  {"--url-to", "lower_case"},
	} {
		o := w.run("apply", extra...)
		r := w.result()
		if r.Error == nil || r.Error.Kind != dbadapter.ErrInvalidInput || o.code != 2 || r.ExitCode() != o.code {
			t.Errorf("%s: exit %d, result %+v", name, o.code, r.Error)
		}
	}
	// the database cannot be reached: nothing was touched, exit 2, kind unavailable
	u := *w.base
	u.Host = "127.0.0.1:1"
	u.User = url.UserPassword(w.role, w.password)
	u.Path = "/" + w.db
	w.url = u.String()
	o := w.run("apply")
	r := w.result()
	if o.code != 2 || r.Error == nil || r.Error.Kind != dbadapter.ErrUnavailable || r.ExitCode() != 2 {
		t.Errorf("unreachable: exit %d, %+v", o.code, r.Error)
	}
	if c := w.calls(); c != "" {
		t.Errorf("alembic ran: %q", c)
	}
}

func TestOutputPathsAreCheckedBeforeAnythingIsWritten(t *testing.T) {
	w := newWorld(t, "linear")
	// a refused --sql does not clear a valid --result: the refusal is reported in it
	o := w.run("apply", "--sql", "../elsewhere.sql")
	if o.code != 2 {
		t.Fatalf("%+v", o)
	}
	if r := w.result(); r.Error == nil || !strings.Contains(r.Error.Message, "outside") {
		t.Errorf("the result does not carry the refusal: %+v", r)
	}
	// an unknown verb with an unacceptable --result path writes nothing anywhere
	outside := filepath.Join(filepath.Dir(w.work), "must-not-exist-"+rnd()+".json")
	os.Remove(filepath.Join(w.work, "db-result.json"))
	o = w.run("explode", "--result", outside)
	if o.code != 2 {
		t.Fatalf("%+v", o)
	}
	if _, err := os.Stat(outside); err == nil {
		t.Error("a result was written to a path that was never checked")
	}
	if _, err := os.Stat(filepath.Join(w.work, "db-result.json")); err == nil {
		t.Error("a result was written for a refused path")
	}
	// an unknown verb with good paths still carries its refusal
	o = w.run("explode")
	if o.code != 2 {
		t.Fatalf("%+v", o)
	}
}

// A helper killed with SIGKILL cannot clean up; the kernel kills its engine.
func TestAKilledHelperTakesItsEngineWithIt(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the command")
	}
	work := t.TempDir()
	bin := filepath.Join(work, "launchway-db")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	fakeDir := t.TempDir()
	script, _ := filepath.Abs(filepath.Join(alembicTestdata, "fake", "alembic"))
	if err := os.WriteFile(filepath.Join(fakeDir, "current.sh"), []byte("echo $$ > \"$FAKE_DIR/engine.pid\"\nsleep 60 &\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(work, "app")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "current", "--dir", proj, "--command", script, "--url-from", "DB_URL", "--pass-env", "FAKE_DIR")
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "FAKE_DIR="+fakeDir, "DB_URL=postgresql://app:long-enough-pw1@127.0.0.1/shop?sslmode=disable")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var pid int
	for i := 0; i < 500 && pid == 0; i++ {
		if b, err := os.ReadFile(filepath.Join(fakeDir, "engine.pid")); err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pid <= 1 {
		_ = cmd.Process.Kill()
		t.Fatal("the engine never started")
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	deadline := time.Now().Add(10 * time.Second)
	for syscall.Kill(pid, 0) == nil && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if syscall.Kill(pid, 0) == nil {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatal("the engine outlived the killed helper")
	}
}
