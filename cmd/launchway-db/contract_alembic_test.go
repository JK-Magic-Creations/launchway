//go:build unix

package main

// The real-engine contract test: the real launchway-db program against real Alembic, a real PostgreSQL driver
// (the one the migration project's own env.py uses) and a throwaway database with a least-privilege role it
// creates. The other tests of this package use a fake Alembic and run the helper in-process; this one proves the
// recorded output the parser reads, the exit codes and the safety rules against what the engine really does.
//
// It runs only when LAUNCHWAY_TEST_ALEMBIC=1. When that is set, anything missing (the PostgreSQL address, the
// alembic program, a built helper) is a FAILURE: a pipeline step that sets it must never pass by skipping.
//
//	LAUNCHWAY_TEST_ALEMBIC=1 \
//	LAUNCHWAY_TEST_POSTGRES=postgres://USER:PASSWORD@127.0.0.1:5432/DB?sslmode=disable \
//	  go test -count=1 -run '^TestContract' ./cmd/launchway-db/
//
// alembic must be on PATH, with SQLAlchemy and psycopg2 installed beside it (a virtual environment, activated).
// LAUNCHWAY_TEST_DB_BIN names an already built helper; without it the test builds one with the go program. The
// PostgreSQL user must be able to create roles and databases.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway/internal/dbadapter"
)

const (
	ctEnvGate     = "LAUNCHWAY_TEST_ALEMBIC"
	ctEnvPostgres = "LAUNCHWAY_TEST_POSTGRES"
	ctEnvBin      = "LAUNCHWAY_TEST_DB_BIN"

	ctA = "a1b2c3d4e5f6"
	ctB = "b2c3d4e5f6a7"
	ctC = "c3d4e5f6a7b8"
)

// contractGate decides what the test does from its environment. enabled is false when LAUNCHWAY_TEST_ALEMBIC is not
// "1"; problems lists what is missing when it is. A caller must fail on any problem and never skip.
func contractGate(getenv func(string) string, lookPath func(string) (string, error)) (enabled bool, problems []string) {
	if getenv(ctEnvGate) != "1" {
		return false, nil
	}
	if getenv(ctEnvPostgres) == "" {
		problems = append(problems, ctEnvGate+"=1 needs "+ctEnvPostgres+" (a PostgreSQL address that may create roles and databases)")
	}
	if _, err := lookPath("alembic"); err != nil {
		problems = append(problems, ctEnvGate+"=1 needs the alembic program on PATH: "+err.Error())
	}
	return true, problems
}

// TestContractGateFailsInsteadOfSkipping guards the rule above. It always runs.
func TestContractGateFailsInsteadOfSkipping(t *testing.T) {
	found := func(string) (string, error) { return "/x/alembic", nil }
	missing := func(string) (string, error) { return "", errors.New("not found") }
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	for _, c := range []struct {
		name         string
		env          map[string]string
		path         func(string) (string, error)
		enabled      bool
		wantProblems int
	}{
		{"off", nil, missing, false, 0},
		{"off, not 1", map[string]string{ctEnvGate: "true", ctEnvPostgres: "x"}, found, false, 0},
		{"on, nothing else", map[string]string{ctEnvGate: "1"}, missing, true, 2},
		{"on, no database", map[string]string{ctEnvGate: "1"}, found, true, 1},
		{"on, no alembic", map[string]string{ctEnvGate: "1", ctEnvPostgres: "x"}, missing, true, 1},
		{"on, complete", map[string]string{ctEnvGate: "1", ctEnvPostgres: "x"}, found, true, 0},
	} {
		enabled, problems := contractGate(env(c.env), c.path)
		if enabled != c.enabled || len(problems) != c.wantProblems {
			t.Errorf("%s: enabled=%v problems=%v, want enabled=%v with %d problems", c.name, enabled, problems, c.enabled, c.wantProblems)
		}
	}
}

// ctSuite is what every case shares: the helper program, the alembic program, the administrator's address.
type ctSuite struct {
	bin     string
	alembic string
	admin   *url.URL
}

var (
	ctBuildOnce sync.Once
	ctBuilt     string
	ctBuildErr  error
)

func newSuite(t *testing.T) *ctSuite {
	t.Helper()
	enabled, problems := contractGate(os.Getenv, exec.LookPath)
	if !enabled {
		t.Skip("set " + ctEnvGate + "=1 (and " + ctEnvPostgres + ", and alembic on PATH) to run the real-engine contract test")
	}
	if len(problems) > 0 {
		t.Fatal(strings.Join(problems, "; "))
	}
	s := &ctSuite{}
	s.alembic, _ = exec.LookPath("alembic")
	if s.alembic, _ = filepath.Abs(s.alembic); s.alembic == "" {
		t.Fatal("cannot find alembic")
	}
	var err error
	if s.admin, err = url.Parse(os.Getenv(ctEnvPostgres)); err != nil {
		t.Fatal("the PostgreSQL address cannot be parsed")
	}
	if s.bin = os.Getenv(ctEnvBin); s.bin != "" {
		if s.bin, err = filepath.Abs(s.bin); err != nil {
			t.Fatal(err)
		}
		if st, err := os.Stat(s.bin); err != nil || st.IsDir() {
			t.Fatalf("%s=%s is not a file", ctEnvBin, os.Getenv(ctEnvBin))
		}
		return s
	}
	ctBuildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "launchway-db-contract-")
		if err != nil {
			ctBuildErr = err
			return
		}
		ctBuilt = filepath.Join(dir, "launchway-db")
		out, err := exec.Command("go", "build", "-o", ctBuilt, ".").CombinedOutput()
		if err != nil {
			ctBuildErr = fmt.Errorf("go build: %v\n%s", err, out)
		}
	})
	if ctBuildErr != nil {
		t.Fatalf("no helper to test: set %s to a built launchway-db, or have the go program on PATH: %v", ctEnvBin, ctBuildErr)
	}
	s.bin = ctBuilt
	return s
}

func ctRand() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func ctIdent(s string) string { return pgx.Identifier{s}.Sanitize() }

// ctDB is a throwaway database and a role with only what a migration needs.
type ctDB struct {
	t        *testing.T
	suite    *ctSuite
	admin    *pgx.Conn // the administrator, on the postgres maintenance connection
	name     string
	role     string
	password string
	others   []string // more roles, dropped with the database
}

// newDB creates a database owned by a new role: not a superuser, no CREATEROLE, no CREATEDB, timeouts set on the
// role itself (a lock wait of 1 second, a statement limit of a minute), connect rights for no one else.
func (s *ctSuite) newDB(t *testing.T) *ctDB {
	t.Helper()
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, s.admin.String())
	if err != nil {
		t.Fatalf("cannot connect to %s: %v", ctEnvPostgres, dbadapter.Scrub(err.Error(), s.admin.Hostname()))
	}
	d := &ctDB{t: t, suite: s, admin: admin, name: "ldbc_" + ctRand(), role: "ldbc_migrate_" + ctRand(), password: ctRand() + ctRand()}
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+ctIdent(d.name)+" WITH (FORCE)")
		for _, r := range append([]string{d.role}, d.others...) {
			_, _ = admin.Exec(ctx, "DROP ROLE IF EXISTS "+ctIdent(r))
		}
		_ = admin.Close(ctx)
	})
	d.exec("CREATE ROLE " + ctIdent(d.role) + " LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS PASSWORD '" + d.password + "'")
	d.exec("ALTER ROLE " + ctIdent(d.role) + " SET lock_timeout = '1s'")
	d.exec("ALTER ROLE " + ctIdent(d.role) + " SET statement_timeout = '1min'")
	d.exec("CREATE DATABASE " + ctIdent(d.name) + " OWNER " + ctIdent(d.role))
	d.exec("REVOKE ALL ON DATABASE " + ctIdent(d.name) + " FROM PUBLIC")
	return d
}

func (d *ctDB) exec(q string) {
	d.t.Helper()
	if _, err := d.admin.Exec(context.Background(), q); err != nil {
		d.t.Fatalf("%s: %v", q, err)
	}
}

// urlFor is the address a migration step would hold, in the form SQLAlchemy reads (the driver named in the scheme).
func (d *ctDB) urlFor(user, password string) string {
	u := *d.suite.admin
	u.Scheme = "postgresql+psycopg2"
	u.User = url.UserPassword(user, password)
	u.Path = "/" + d.name
	q := url.Values{}
	q.Set("sslmode", "disable") // an address with no TLS setting is refused unless the host is this machine
	if m := d.suite.admin.Query().Get("sslmode"); m != "" {
		q.Set("sslmode", m)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func (d *ctDB) url() string { return d.urlFor(d.role, d.password) }

// conn opens a session on the throwaway database as the administrator.
func (d *ctDB) conn() *pgx.Conn {
	d.t.Helper()
	u := *d.suite.admin
	u.Path = "/" + d.name
	c, err := pgx.Connect(context.Background(), u.String())
	if err != nil {
		d.t.Fatalf("cannot connect to the throwaway database: %v", err)
	}
	d.t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

func (d *ctDB) scalar(q string) string {
	d.t.Helper()
	c := d.conn()
	var v *string
	if err := c.QueryRow(context.Background(), q).Scan(&v); err != nil {
		d.t.Fatalf("%s: %v", q, err)
	}
	if v == nil {
		return ""
	}
	return *v
}

func (d *ctDB) tables() string {
	return d.scalar("SELECT COALESCE(string_agg(table_name, ',' ORDER BY table_name), '') FROM information_schema.tables WHERE table_schema = 'public'")
}

func (d *ctDB) version() string {
	if !strings.Contains(d.tables(), "alembic_version") {
		return ""
	}
	return d.scalar("SELECT string_agg(version_num, ',' ORDER BY version_num) FROM alembic_version")
}

// ctRun is one run of the helper.
type ctRun struct {
	code     int
	stdout   string
	stderr   string
	result   dbadapter.Result
	raw      []byte
	sql      string
	outputs  string
	calls    []string // the arguments of every alembic command that ran, one line each
	elapsed  time.Duration
	workDir  string
	resultOK bool
}

func (r ctRun) upgrades() int {
	n := 0
	for _, c := range r.calls {
		if strings.HasPrefix(c, "upgrade") && !strings.Contains(c, "--sql") {
			n++
		}
	}
	return n
}

// ctOpts says how to start the helper.
type ctOpts struct {
	url      string   // the address in DB_URL; the throwaway role's when empty
	extra    []string // more flags
	noSQL    bool
	noResult bool
	delay    time.Duration // wait this long before starting the program (a slow start, to show the tests do not depend on speed)
}

// helper runs the real program as a step would: a working directory of its own, the address in DB_URL, a copy of the
// project, and a wrapper around alembic that records what the helper asked of it. It checks, for every run, that the
// address and the password are in nothing the run left behind.
func (d *ctDB) helper(project, verb string, o ctOpts) ctRun {
	d.t.Helper()
	r, err := d.helperErr(project, verb, o)
	if err != nil {
		d.t.Fatal(err)
	}
	return r
}

// helperErr is helper for a goroutine other than the test's: it reports a problem as an error and never ends the
// test (t.Fatal may be called only from the goroutine of the test).
func (d *ctDB) helperErr(project, verb string, o ctOpts) (ctRun, error) {
	time.Sleep(o.delay)
	work, err := filepath.EvalSymlinks(d.t.TempDir())
	if err != nil {
		return ctRun{}, err
	}
	if err := os.CopyFS(filepath.Join(work, "app"), os.DirFS(filepath.Join("testdata", "alembic", project))); err != nil {
		return ctRun{}, err
	}
	calls := filepath.Join(work, "alembic-calls")
	wrapper := filepath.Join(work, "alembic-wrapper")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$*\" >> '%s'\nexec '%s' \"$@\"\n", calls, d.suite.alembic)
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		return ctRun{}, err
	}
	address := o.url
	if address == "" {
		address = d.url()
	}
	args := []string{verb, "--engine", "alembic", "--dir", "app", "--command", wrapper, "--url-from", "DB_URL", "--lock-wait", "3s", "--outputs"}
	if !o.noResult {
		args = append(args, "--result", "db-result.json")
	}
	if !o.noSQL {
		args = append(args, "--sql", "db-preview.sql")
	}
	args = append(args, o.extra...)
	cmd := exec.Command(d.suite.bin, args...)
	cmd.Dir = work
	cmd.Env = []string{"DB_URL=" + address, "LAUNCHWAY_OUTPUTS=" + filepath.Join(work, "outputs"), "HOME=" + work, "PATH=" + os.Getenv("PATH")}
	if v := os.Getenv("VIRTUAL_ENV"); v != "" {
		cmd.Env = append(cmd.Env, "VIRTUAL_ENV="+v)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	start := time.Now()
	runErr := cmd.Run()
	r := ctRun{stdout: out.String(), stderr: errb.String(), elapsed: time.Since(start), workDir: work}
	var exit *exec.ExitError
	switch {
	case runErr == nil:
	case errors.As(runErr, &exit):
		r.code = exit.ExitCode()
	default:
		return r, fmt.Errorf("cannot run the helper: %v", runErr)
	}
	if b, err := os.ReadFile(filepath.Join(work, "db-result.json")); err == nil {
		r.raw = b
		if r.result, err = dbadapter.ParseResult(b); err != nil {
			return r, fmt.Errorf("the result does not pass the contract's own strict reader: %v\n%s", err, b)
		}
		r.resultOK = true
	}
	if b, err := os.ReadFile(filepath.Join(work, "db-preview.sql")); err == nil {
		r.sql = string(b)
	}
	if b, err := os.ReadFile(filepath.Join(work, "outputs")); err == nil {
		r.outputs = string(b)
	}
	if b, err := os.ReadFile(calls); err == nil {
		r.calls = strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	if r.resultOK && r.code != r.result.ExitCode() {
		d.t.Errorf("exit code %d but the result's error kind says %d", r.code, r.result.ExitCode())
	}
	d.assertNoSecrets(address, work)
	return r, nil
}

// assertNoSecrets looks in everything a run left (its output, its error output, and every file in the working
// directory but the project copy) for the address and the password.
func (d *ctDB) assertNoSecrets(address, work string) {
	d.t.Helper()
	u, _ := url.Parse(address)
	var secrets []string
	secrets = append(secrets, address)
	if u != nil {
		// a short password (the administrator's, in the superuser case) is an ordinary word and would match anywhere
		if pw, ok := u.User.Password(); ok && len(pw) >= 16 {
			secrets = append(secrets, pw)
		}
		secrets = append(secrets, u.User.String()+"@")
	}
	_ = filepath.WalkDir(work, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			if e != nil && e.IsDir() && p == filepath.Join(work, "app") {
				return filepath.SkipDir
			}
			return nil
		}
		b, _ := os.ReadFile(p)
		for _, s := range secrets {
			if bytes.Contains(b, []byte(s)) {
				d.t.Errorf("%s holds the address or the password (%d characters)", filepath.Base(p), len(s))
			}
		}
		return nil
	})
}

func (r ctRun) text() string { return r.stdout + "\n" + r.stderr }

// holdLock holds an ACCESS EXCLUSIVE lock on a table in a session of its own until release is called.
func (d *ctDB) holdLock(table string) (release func()) {
	d.t.Helper()
	c, err := pgx.Connect(context.Background(), func() string {
		u := *d.suite.admin
		u.Path = "/" + d.name
		return u.String()
	}())
	if err != nil {
		d.t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := c.Exec(ctx, "BEGIN"); err != nil {
		d.t.Fatal(err)
	}
	if _, err := c.Exec(ctx, "LOCK TABLE "+ctIdent(table)+" IN ACCESS EXCLUSIVE MODE"); err != nil {
		d.t.Fatal(err)
	}
	var once sync.Once
	release = func() {
		once.Do(func() {
			_, _ = c.Exec(ctx, "ROLLBACK")
			_ = c.Close(ctx)
		})
	}
	d.t.Cleanup(release)
	return release
}

// releaseAfterFirstTimeout lets go of the lock once a migration statement has waited for it and given up: it
// watches for a session waiting on a lock and then for that wait to end, so the order does not depend on how fast
// the machine starts a program.
func (d *ctDB) releaseAfterFirstTimeout(release func()) {
	u := *d.suite.admin
	u.Path = "/" + d.name
	go func() {
		defer release()
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		c, err := pgx.Connect(ctx, u.String())
		if err != nil {
			return
		}
		defer c.Close(context.Background())
		const q = "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND pid <> pg_backend_pid()"
		waiting := func() int {
			var n int
			if c.QueryRow(ctx, q).Scan(&n) != nil {
				return -1
			}
			return n
		}
		for waiting() == 0 && ctx.Err() == nil {
			time.Sleep(20 * time.Millisecond)
		}
		for waiting() > 0 && ctx.Err() == nil {
			time.Sleep(20 * time.Millisecond)
		}
	}()
}

func ctSHA(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func (r ctRun) mustFail(t *testing.T, code int, kind dbadapter.ErrorKind) {
	t.Helper()
	if !r.resultOK {
		t.Fatalf("no result file; stdout %q stderr %q", r.stdout, r.stderr)
	}
	if r.code != code || r.result.OK || r.result.Error == nil || r.result.Error.Kind != kind {
		t.Fatalf("exit %d, ok=%v, error=%+v; want exit %d, kind %s\n%s", r.code, r.result.OK, r.result.Error, code, kind, r.text())
	}
}

func (r ctRun) mustSucceed(t *testing.T) {
	t.Helper()
	if !r.resultOK || r.code != 0 || !r.result.OK {
		t.Fatalf("exit %d, result %+v\n%s", r.code, r.result.Error, r.text())
	}
}

func TestContractDescribe(t *testing.T) {
	s := newSuite(t)
	d := s.newDB(t)
	r := d.helper("two", "describe", ctOpts{})
	r.mustSucceed(t)
	want := dbadapter.Describe{Engine: "alembic", Family: "postgresql", TransactionalDDL: true,
		Verbs: []dbadapter.Verb{"describe", "current", "pending", "preview", "apply", "verify"}}
	got := r.result.Describe
	if got == nil || got.Engine != want.Engine || got.Family != want.Family || got.TransactionalDDL != want.TransactionalDDL || !slices.Equal(got.Verbs, want.Verbs) {
		t.Fatalf("describe = %+v, want %+v", got, want)
	}
	// the version is the one the alembic program on PATH reports
	out, err := exec.Command(s.alembic, "--version").CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	if v := regexp.MustCompile(`\d+\.\d+\.\d+`).FindString(string(out)); v == "" || got.EngineVersion != v {
		t.Fatalf("engine_version = %q, alembic says %q", got.EngineVersion, out)
	}
	if r.result.Format != "launchway-db/1" || r.result.Verb != dbadapter.VerbDescribe {
		t.Fatalf("format %q verb %q", r.result.Format, r.result.Verb)
	}
}

func TestContractCurrentAndPendingOnAnEmptyDatabase(t *testing.T) {
	s := newSuite(t)
	d := s.newDB(t)
	cur := d.helper("two", "current", ctOpts{})
	cur.mustSucceed(t)
	if len(cur.result.RevisionBefore) != 0 || len(cur.result.RevisionAfter) != 0 || len(cur.result.Changes) != 0 {
		t.Fatalf("an empty database is at no revision: %+v", cur.result)
	}
	pend := d.helper("two", "pending", ctOpts{})
	pend.mustSucceed(t)
	ids := []string{}
	for _, c := range pend.result.Changes {
		ids = append(ids, c.ID)
	}
	if !slices.Equal(ids, []string{ctA, ctB}) {
		t.Fatalf("pending changes %v, want [%s %s] oldest first", ids, ctA, ctB)
	}
	for i, c := range pend.result.Changes {
		b, err := os.ReadFile(filepath.Join("testdata", "alembic", "two", c.File))
		if err != nil {
			t.Fatalf("change %s names a file that is not in the project: %q", c.ID, c.File)
		}
		if c.Checksum != ctSHA(b) {
			t.Errorf("change %s checksum %s, want the sha256 of its file %s", c.ID, c.Checksum, ctSHA(b))
		}
		if i == 1 && !slices.Equal(c.Parents, []string{ctA}) {
			t.Errorf("change %s parents %v", c.ID, c.Parents)
		}
	}
	if len(pend.result.RevisionBefore) != 0 || len(pend.result.RevisionAfter) != 0 {
		t.Fatalf("pending changes nothing: before %v after %v", pend.result.RevisionBefore, pend.result.RevisionAfter)
	}
	prev := d.helper("two", "preview", ctOpts{})
	prev.mustSucceed(t)
	if !strings.Contains(prev.sql, "CREATE TABLE shop_item") || !strings.Contains(prev.sql, "ALTER TABLE shop_item ADD COLUMN note") {
		t.Fatalf("the preview SQL does not hold the changes:\n%s", prev.sql)
	}
	if prev.result.SQLSHA256 != ctSHA([]byte(prev.sql)) || prev.result.SQLFile != "db-preview.sql" {
		t.Fatalf("sql_sha256 %q sql_file %q do not describe the file", prev.result.SQLSHA256, prev.result.SQLFile)
	}
	// none of those three changed the database
	if tbl := d.tables(); tbl != "" {
		t.Fatalf("a read verb changed the database: tables %q", tbl)
	}
	if prev.upgrades() != 0 {
		t.Fatalf("a preview ran an upgrade: %v", prev.calls)
	}
}

func TestContractApplyTwoRevisionsThenNothing(t *testing.T) {
	s := newSuite(t)
	d := s.newDB(t)
	r := d.helper("two", "apply", ctOpts{})
	r.mustSucceed(t)
	res := r.result
	if len(res.RevisionBefore) != 0 {
		t.Errorf("revision_before %v", res.RevisionBefore)
	}
	if !slices.Equal(res.RevisionAfter, []string{ctB}) {
		t.Errorf("revision_after %v, want [%s]", res.RevisionAfter, ctB)
	}
	if len(res.Changes) != 2 || res.Changes[0].ID != ctA || res.Changes[1].ID != ctB {
		t.Fatalf("changes %+v", res.Changes)
	}
	for _, c := range res.Changes {
		if !c.Transactional || c.DurationMS < 0 || c.Checksum == "" || c.File == "" {
			t.Errorf("change %+v", c)
		}
	}
	if res.SQLFile != "db-preview.sql" || res.SQLSHA256 != ctSHA([]byte(r.sql)) || r.sql == "" {
		t.Errorf("the preview: file %q sha %q, file holds %d bytes", res.SQLFile, res.SQLSHA256, len(r.sql))
	}
	if res.PreviewError != nil {
		t.Errorf("preview_error %+v on a project that can be previewed", res.PreviewError)
	}
	if !strings.Contains(r.sql, "CREATE TABLE shop_item") {
		t.Errorf("the preview SQL lacks the first change:\n%s", r.sql)
	}
	if !strings.Contains(strings.Join(res.EngineMessages, "\n"), "Running upgrade") {
		t.Errorf("the engine's messages are missing: %v", res.EngineMessages)
	}
	for _, want := range []string{"outcome=applied", "revision_before=\n", "revision_after=" + ctB + "\n", "changes=2\n", "sql_sha256=" + res.SQLSHA256 + "\n"} {
		if !strings.Contains(r.outputs, want) {
			t.Errorf("outputs lack %q:\n%s", want, r.outputs)
		}
	}
	if got := d.version(); got != ctB {
		t.Fatalf("the database is at %q, want %s", got, ctB)
	}
	if d.scalar("SELECT note FROM shop_item WHERE name = 'first'") != "added" {
		t.Error("the second change did not run")
	}

	again := d.helper("two", "apply", ctOpts{})
	again.mustSucceed(t)
	if len(again.result.Changes) != 0 || again.upgrades() != 0 || !strings.Contains(again.outputs, "outcome=no_change") {
		t.Fatalf("a second apply must change nothing: changes %d, upgrades %d, outputs\n%s", len(again.result.Changes), again.upgrades(), again.outputs)
	}
	if !slices.Equal(again.result.RevisionBefore, []string{ctB}) || !slices.Equal(again.result.RevisionAfter, []string{ctB}) {
		t.Errorf("revisions %v -> %v", again.result.RevisionBefore, again.result.RevisionAfter)
	}
	if d.scalar("SELECT count(*)::text FROM shop_item") != "1" {
		t.Error("a second apply ran a change again")
	}
}

func TestContractAPreviewThatNeedsTheDatabaseIsNotSupportedAndTheApplyGoesOn(t *testing.T) {
	s := newSuite(t)
	d := s.newDB(t)
	r := d.helper("inspects", "apply", ctOpts{})
	r.mustSucceed(t)
	if r.result.PreviewError == nil || r.result.PreviewError.Kind != dbadapter.ErrNotSupported || r.sql != "" || r.result.SQLSHA256 != "" {
		t.Fatalf("preview_error %+v, sql %d bytes, sha %q: want not_supported and no SQL", r.result.PreviewError, len(r.sql), r.result.SQLSHA256)
	}
	if d.tables() != "alembic_version,shop_item" {
		t.Fatalf("the migration did not run: tables %q", d.tables())
	}
}

func TestContractAnUnknownRevisionIsRefusedAndUpgradeNeverRuns(t *testing.T) {
	s := newSuite(t)
	d := s.newDB(t)
	c := d.conn()
	for _, q := range []string{
		"CREATE TABLE alembic_version (version_num varchar(32) NOT NULL PRIMARY KEY)",
		"INSERT INTO alembic_version VALUES ('ffffffffffff')",
		"ALTER TABLE alembic_version OWNER TO " + ctIdent(d.role),
	} {
		if _, err := c.Exec(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	r := d.helper("two", "apply", ctOpts{})
	r.mustFail(t, 2, dbadapter.ErrUnknownRevision)
	if r.upgrades() != 0 {
		t.Fatalf("upgrade ran: %v", r.calls)
	}
	if d.version() != "ffffffffffff" || strings.Contains(d.tables(), "shop_item") {
		t.Fatalf("the database was changed: version %q tables %q", d.version(), d.tables())
	}
	if !strings.Contains(r.outputs, "outcome=unknown_revision") {
		t.Errorf("outputs:\n%s", r.outputs)
	}
}

func TestContractTwoHeadsAreRefusedAndUpgradeNeverRuns(t *testing.T) {
	s := newSuite(t)
	d := s.newDB(t)
	r := d.helper("twoheads", "apply", ctOpts{})
	r.mustFail(t, 2, dbadapter.ErrMultipleHeads)
	if r.upgrades() != 0 {
		t.Fatalf("upgrade ran: %v", r.calls)
	}
	for _, id := range []string{ctB, ctC} {
		if !strings.Contains(r.result.Error.Message, id) {
			t.Errorf("the message does not name head %s: %s", id, r.result.Error.Message)
		}
	}
	if d.tables() != "" {
		t.Fatalf("the database was changed: %q", d.tables())
	}
}

// ctSetUpFirstRevision applies only the first revision, so that the second is the pending change.
func ctSetUpFirstRevision(t *testing.T, d *ctDB, project string) {
	t.Helper()
	r := d.helper(project, "apply", ctOpts{extra: []string{"--target", ctA}})
	r.mustSucceed(t)
	if d.version() != ctA {
		t.Fatalf("set-up left the database at %q", d.version())
	}
}

func TestContractALockTimeoutIsReportedWithItsKindAndNothingChanges(t *testing.T) {
	s := newSuite(t)
	d := s.newDB(t)
	ctSetUpFirstRevision(t, d, "two")
	d.holdLock("shop_item")
	r := d.helper("two", "apply", ctOpts{extra: []string{"--retries", "0"}})
	r.mustFail(t, 1, dbadapter.ErrLockTimeout)
	if !slices.Equal(r.result.RevisionBefore, []string{ctA}) || !slices.Equal(r.result.RevisionAfter, []string{ctA}) || r.result.RevisionAfterUnknown {
		t.Errorf("revisions %v -> %v (unknown %v), want the database left at %s", r.result.RevisionBefore, r.result.RevisionAfter, r.result.RevisionAfterUnknown, ctA)
	}
	if r.upgrades() != 1 {
		t.Errorf("with no retries upgrade must run once, ran %d times", r.upgrades())
	}
	if !strings.Contains(r.outputs, "outcome=lock_timeout") {
		t.Errorf("outputs:\n%s", r.outputs)
	}
	if d.version() != ctA {
		t.Errorf("the database moved to %q", d.version())
	}
}

func TestContractALockTimeoutIsNotRetriedWhenTheMigrationCommitsByItself(t *testing.T) {
	s := newSuite(t)
	d := s.newDB(t)
	ctSetUpFirstRevision(t, d, "autocommit")
	d.holdLock("shop_item")
	r := d.helper("autocommit", "apply", ctOpts{extra: []string{"--retries", "5"}})
	r.mustFail(t, 1, dbadapter.ErrLockTimeout)
	if r.upgrades() != 1 {
		t.Fatalf("upgrade ran %d times; a migration that commits by itself must not be run again: %v", r.upgrades(), r.calls)
	}
	if !strings.Contains(r.result.Error.Message, "not retried") {
		t.Errorf("the message does not say why: %s", r.result.Error.Message)
	}
}

func TestContractALockTimeoutIsRetriedWhenNothingChangedAndTheLockGoes(t *testing.T) {
	s := newSuite(t)
	d := s.newDB(t)
	ctSetUpFirstRevision(t, d, "two")
	release := d.holdLock("shop_item")
	d.releaseAfterFirstTimeout(release)
	r := d.helper("two", "apply", ctOpts{extra: []string{"--retries", "4"}})
	r.mustSucceed(t)
	if r.upgrades() < 2 {
		t.Fatalf("expected a retry, upgrade ran %d times", r.upgrades())
	}
	if d.version() != ctB {
		t.Fatalf("the database is at %q, want %s", d.version(), ctB)
	}
}

// waitForAdvisoryLock waits, on one connection of its own, until a session holds the helper's advisory lock on this
// database (the first number of its key is "LWDB"): that is the moment the first apply has the database. It returns
// an error when that does not happen in time.
func (d *ctDB) waitForAdvisoryLock(within time.Duration) error {
	u := *d.suite.admin
	u.Path = "/" + d.name
	ctx, cancel := context.WithTimeout(context.Background(), within)
	defer cancel()
	c, err := pgx.Connect(ctx, u.String())
	if err != nil {
		return err
	}
	defer c.Close(context.Background())
	const q = `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND granted AND classid::bigint = 1280787522
	  AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`
	for {
		var n int
		if err := c.QueryRow(ctx, q).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("the first apply never took the database lock")
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func TestContractASecondConcurrentApplyReportsBusy(t *testing.T) {
	s := newSuite(t)
	d := s.newDB(t)
	type outcome struct {
		r   ctRun
		err error
	}
	first := make(chan outcome, 1)
	go func() {
		// a slow start on purpose: the second apply must still be the one that finds the lock taken
		r, err := d.helperErr("slow", "apply", ctOpts{delay: ctFirstStartDelay})
		first <- outcome{r, err}
	}()
	if err := d.waitForAdvisoryLock(60 * time.Second); err != nil {
		t.Fatal(err)
	}
	second := d.helper("slow", "apply", ctOpts{extra: []string{"--lock-wait", "1s"}})
	second.mustFail(t, 2, dbadapter.ErrBusy)
	if len(second.calls) != 0 {
		t.Errorf("the refused apply still asked alembic: %v", second.calls)
	}
	o := <-first
	if o.err != nil {
		t.Fatal(o.err)
	}
	if r := o.r; !r.resultOK || !r.result.OK || r.code != 0 {
		t.Fatalf("the first apply did not finish: exit %d %+v\n%s", r.code, r.result.Error, r.text())
	}
	if d.version() != ctA {
		t.Fatalf("the database is at %q", d.version())
	}
}

// ctFirstStartDelay is how late the first apply starts: longer than the wait of the old loop, so a test that does
// not wait for the lock fails.
var ctFirstStartDelay = 2 * time.Second

func TestContractAnUnsafeRoleIsRefusedBeforeAlembicIsAsked(t *testing.T) {
	s := newSuite(t)
	d := s.newDB(t)
	// a real superuser, with the timeouts set on it, so that only its power is wrong
	super := "ldbc_super_" + ctRand()
	d.others = append(d.others, super)
	d.exec("CREATE ROLE " + ctIdent(super) + " LOGIN SUPERUSER PASSWORD '" + d.password + "'")
	d.exec("ALTER ROLE " + ctIdent(super) + " SET lock_timeout = '1s'")
	d.exec("ALTER ROLE " + ctIdent(super) + " SET statement_timeout = '1min'")
	r := d.helper("two", "apply", ctOpts{url: d.urlFor(super, d.password)})
	r.mustFail(t, 2, dbadapter.ErrUnsafeRole)
	if !strings.HasPrefix(r.result.Error.Message, "the database role is a superuser") || len(r.calls) != 0 || d.tables() != "" {
		t.Fatalf("a superuser address touched something or was refused for another reason: %q calls %v tables %q", r.result.Error.Message, r.calls, d.tables())
	}

	// a role with no timeouts of its own
	bare := "ldbc_bare_" + ctRand()
	d.others = append(d.others, bare)
	d.exec("CREATE ROLE " + ctIdent(bare) + " LOGIN NOSUPERUSER PASSWORD '" + d.password + "'")
	d.exec("GRANT CONNECT ON DATABASE " + ctIdent(d.name) + " TO " + ctIdent(bare))
	r = d.helper("two", "apply", ctOpts{url: d.urlFor(bare, d.password)})
	r.mustFail(t, 2, dbadapter.ErrUnsafeRole)
	if !strings.Contains(r.result.Error.Message, "ALTER ROLE") || len(r.calls) != 0 {
		t.Fatalf("the refusal must say how to fix the role and ask alembic nothing: %q, calls %v", r.result.Error.Message, r.calls)
	}
}

func TestContractAnAddressWithOptionsIsRefused(t *testing.T) {
	s := newSuite(t)
	d := s.newDB(t)
	r := d.helper("two", "apply", ctOpts{url: d.url() + "&options=-c%20lock_timeout%3D5s"})
	if r.code != 2 || r.result.OK || len(r.calls) != 0 || d.tables() != "" {
		t.Fatalf("exit %d, ok %v, calls %v, tables %q\n%s", r.code, r.result.OK, r.calls, d.tables(), r.text())
	}
}

func TestContractNothingSecretIsLeftBehind(t *testing.T) {
	// every helper run above is checked; this one adds the failure paths whose messages come from the driver
	s := newSuite(t)
	d := s.newDB(t)
	wrongPassword := d.urlFor(d.role, "not-"+d.password)
	// A server that trusts every local connection (the default of the PostgreSQL container image) would let a wrong
	// password in, and this case would prove nothing: that is a problem of the test setup, so it is a failure.
	if c, err := pgx.Connect(context.Background(), strings.Replace(wrongPassword, "postgresql+psycopg2://", "postgres://", 1)); err == nil {
		_ = c.Close(context.Background())
		t.Fatal("the test server accepts a wrong password: its pg_hba.conf trusts local connections; start it with password authentication (initdb --auth-host=scram-sha-256)")
	}
	r := d.helper("two", "apply", ctOpts{url: wrongPassword})
	if r.code == 0 || r.result.OK {
		t.Fatalf("a wrong password succeeded: %+v", r.result)
	}
	for _, kind := range []string{d.password, wrongPassword} {
		if strings.Contains(r.text(), kind) || strings.Contains(string(r.raw), kind) {
			t.Fatal("a password reached the output")
		}
	}
	// a migration that prints its own address: the program must hide it in the result and in everything it prints
	d2 := s.newDB(t)
	r = d2.helper("leaky", "apply", ctOpts{})
	r.mustSucceed(t)
	if !strings.Contains(strings.Join(r.result.EngineMessages, "\n"), "connecting with") || !strings.Contains(strings.Join(r.result.EngineMessages, "\n"), "[redacted]") {
		t.Fatalf("the migration's output did not reach the result, so nothing was tested: %v", r.result.EngineMessages)
	}
	// the worst case for the address: a failure inside the migration, with the driver's own text
	c := d.conn()
	for _, q := range []string{"CREATE TABLE shop_item (id integer)", "ALTER TABLE shop_item OWNER TO " + ctIdent(d.role)} {
		if _, err := c.Exec(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	r = d.helper("two", "apply", ctOpts{})
	if r.result.OK || r.code != 1 || r.result.Error == nil || r.result.Error.Kind != dbadapter.ErrFailed {
		t.Fatalf("a migration that fails must exit 1 with kind failed: exit %d %+v\n%s", r.code, r.result.Error, r.text())
	}
	if len(r.result.RevisionAfter) != 0 {
		t.Errorf("a failed first change must leave no revision: %v", r.result.RevisionAfter)
	}
}

// TestContractTestListMatchesTheSource keeps testdata/contract-tests.txt, the list the pipeline step checks the passed
// tests against, in step with the tests of this file: a test added, renamed or deleted without the list fails here.
// It always runs.
func TestContractTestListMatchesTheSource(t *testing.T) {
	src, err := os.ReadFile("contract_alembic_test.go")
	if err != nil {
		t.Fatal(err)
	}
	var inSource []string
	for _, m := range regexp.MustCompile(`(?m)^func (TestContract[A-Za-z0-9_]*)\(t \*testing\.T\)`).FindAllStringSubmatch(string(src), -1) {
		inSource = append(inSource, m[1])
	}
	list, err := os.ReadFile(filepath.Join("testdata", "contract-tests.txt"))
	if err != nil {
		t.Fatal(err)
	}
	listed := strings.Fields(string(list))
	slices.Sort(inSource)
	if !slices.Equal(listed, inSource) || !slices.IsSorted(listed) {
		t.Fatalf("testdata/contract-tests.txt (sorted, one name per line) lists\n%v\nbut the file has\n%v", listed, inSource)
	}
}
