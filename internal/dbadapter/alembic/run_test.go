package alembic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/dbadapter"
)

const (
	secretURL = "postgresql://app:s3cret@db.example:5432/shop"
	secretPW  = "s3cret"
)

// fake is a project directory plus a directory of canned answers for the
// fake alembic script.
type fake struct {
	t    *testing.T
	proj string
	dir  string
	r    *Runner
}

// newFake copies a recorded project, and answers heads and history from the
// recorded output of release 1.20.1, with the recorded "/app" pointing at the
// copy. The database starts empty.
func newFake(t *testing.T, project string) *fake {
	t.Helper()
	proj := filepath.Join(t.TempDir(), "app")
	if err := os.CopyFS(proj, os.DirFS(filepath.Join("testdata", "proj", project))); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs(filepath.Join("testdata", "fake", "alembic"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{t: t, proj: proj, dir: t.TempDir()}
	t.Setenv("DB_URL", secretURL) // the variable the helper reads the address from
	f.r = &Runner{
		Command: script, Dir: proj, URL: secretURL, Unset: []string{"DB_URL"},
		Env:            append(os.Environ(), "FAKE_DIR="+f.dir),
		PassEnv:        []string{"FAKE_DIR"},
		CommandTimeout: 20 * time.Second, Grace: 500 * time.Millisecond,
	}
	f.recorded("heads.out", "linear-heads.stdout")
	f.recorded("history.out", "linear-history.stdout")
	f.recorded("current.out", "empty-current.stdout")
	return f
}

// recorded puts recorded output at name, with /app replaced by the project.
func (f *fake) recorded(name, fixtureFile string) {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "1.20.1", fixtureFile))
	if err != nil {
		f.t.Fatal(err)
	}
	f.put(name, strings.ReplaceAll(string(b), "/app", f.proj))
}

func (f *fake) put(name, content string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(content), 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fake) calls() []string {
	b, _ := os.ReadFile(filepath.Join(f.dir, "calls"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func (f *fake) called(prefix string) int {
	n := 0
	for _, c := range f.calls() {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (f *fake) env(key string, n int) string {
	b, err := os.ReadFile(filepath.Join(f.dir, fmt.Sprintf("env.%s.%d", key, n)))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

func noSleep(slept *[]time.Duration) func(context.Context, time.Duration) error {
	return func(_ context.Context, d time.Duration) error { *slept = append(*slept, d); return nil }
}

func mustMarshal(t *testing.T, r dbadapter.Result) string {
	t.Helper()
	b, err := dbadapter.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestApplyHappyPath(t *testing.T) {
	f := newFake(t, "linear")
	// "current" is called before the upgrade (empty) and after it (at the head)
	f.recorded("current.out.2", "linear-current-head.stdout")
	f.put("preview.out", "BEGIN;\nCREATE TABLE orders ();\nCOMMIT;\n")
	f.put("upgrade.sh", `
echo "INFO  [alembic.runtime.migration] Running upgrade  -> 1a2b3c4d5e6f, create shop tables" >&2
sleep 0.3
echo "INFO  [alembic.runtime.migration] Running upgrade 1a2b3c4d5e6f -> 2b3c4d5e6f70, add orders" >&2
sleep 0.3
echo "INFO  [alembic.runtime.migration] Running upgrade 2b3c4d5e6f70 -> 3c4d5e6f7081, add order index" >&2
`)
	sqlPath := filepath.Join(t.TempDir(), "db-preview.sql")
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, SQLPath: sqlPath})
	if !res.OK || res.ExitCode() != 0 {
		t.Fatalf("%+v", res)
	}
	if len(res.RevisionBefore) != 0 || len(res.RevisionAfter) != 1 || res.RevisionAfter[0] != c {
		t.Errorf("revisions: %v -> %v", res.RevisionBefore, res.RevisionAfter)
	}
	if len(res.Changes) != 3 || res.Changes[0].ID != a || res.Changes[2].ID != c {
		t.Fatalf("changes: %+v", res.Changes)
	}
	for i, ch := range res.Changes {
		if ch.Checksum == "" || !ch.Transactional || !strings.HasPrefix(ch.File, "migrations/versions/") {
			t.Errorf("change %d: %+v", i, ch)
		}
	}
	if d := res.Changes[0].DurationMS; d < 250 || d > 3000 {
		t.Errorf("first change took %d ms, want about 300", d)
	}
	if d := res.Changes[1].DurationMS; d < 250 || d > 3000 {
		t.Errorf("second change took %d ms, want about 300", d)
	}
	if res.SQLFile != "db-preview.sql" || res.SQLSHA256 == "" || res.PreviewError != nil {
		t.Errorf("preview: %+v", res)
	}
	if err := dbadapter.VerifySQL(sqlPath, res.SQLSHA256); err != nil {
		t.Error(err)
	}
	// the order: read the state, preview, upgrade, check
	want := []string{"current -v", "heads -v", "history -v -r base:heads", "upgrade base:heads --sql", "upgrade heads", "current -v"}
	if got := f.calls(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("calls:\n got %q\nwant %q", got, want)
	}
}

func TestChildGetsTheAddressAndNothingLeaks(t *testing.T) {
	f := newFake(t, "linear")
	f.recorded("current.out.2", "linear-current-head.stdout")
	f.put("upgrade.err", "connecting to "+secretURL+" as app with password "+secretPW+"\n")
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true})
	if !res.OK {
		t.Fatalf("%+v", res)
	}
	env := f.env("upgrade", 1)
	if !strings.Contains(env, "\nDATABASE_URL="+secretURL+"\n") && !strings.HasPrefix(env, "DATABASE_URL="+secretURL+"\n") {
		t.Errorf("the child did not get DATABASE_URL")
	}
	if strings.Contains(env, "DB_URL=") {
		t.Errorf("the variable the address was read from reached the child")
	}
	if got := f.calls(); strings.Contains(strings.Join(got, " "), "s3cret") || strings.Contains(strings.Join(got, " "), "postgresql") {
		t.Errorf("the address is on a command line: %q", got)
	}
	out := mustMarshal(t, res)
	for _, bad := range []string{secretPW, "db.example", secretURL, "app:"} {
		if strings.Contains(out, bad) {
			t.Errorf("%q is in the result:\n%s", bad, out)
		}
	}
	if !strings.Contains(out, "[redacted]") {
		t.Errorf("the engine message was dropped, not scrubbed:\n%s", out)
	}
}

func TestAFailureMessageNeverHasTheAddress(t *testing.T) {
	f := newFake(t, "linear")
	f.put("upgrade.err", "psycopg.OperationalError: connection to "+secretURL+" failed: password authentication failed for user app (password "+secretPW+")\n")
	f.put("upgrade.exit", "1")
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true})
	if res.OK || res.Error == nil || res.Error.Kind != dbadapter.ErrFailed || res.ExitCode() != 1 {
		t.Fatalf("%+v", res)
	}
	out := mustMarshal(t, res)
	if strings.Contains(out, secretPW) || strings.Contains(out, "db.example") {
		t.Errorf("secret in result:\n%s", out)
	}
	// the same for a failure to run the program at all
	g := newFake(t, "linear")
	g.r.Command = filepath.Join(g.dir, "does-not-exist-"+secretPW)
	res = g.r.Apply(context.Background(), ApplyOptions{})
	if res.OK || strings.Contains(mustMarshal(t, res), secretPW) {
		t.Errorf("%+v", res)
	}
}

func TestNothingPendingRunsNothing(t *testing.T) {
	f := newFake(t, "linear")
	f.recorded("current.out", "linear-current-head.stdout")
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, SQLPath: filepath.Join(t.TempDir(), "p.sql")})
	if !res.OK || len(res.Changes) != 0 || res.RevisionAfter[0] != c {
		t.Fatalf("%+v", res)
	}
	if f.called("upgrade") != 0 {
		t.Errorf("upgrade ran: %q", f.calls())
	}
}

func TestUnknownRevisionRefusesAndNeverUpgrades(t *testing.T) {
	f := newFake(t, "linear")
	f.recorded("current.out", "unknown-current.stdout")
	f.put("current.exit", "255")
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, SQLPath: filepath.Join(t.TempDir(), "p.sql")})
	if res.OK || res.Error.Kind != dbadapter.ErrUnknownRevision || res.ExitCode() != dbadapter.ExitRefused {
		t.Fatalf("%+v", res)
	}
	if !strings.Contains(res.Error.Message, "ffffffffffff") {
		t.Errorf("message: %q", res.Error.Message)
	}
	if f.called("upgrade") != 0 {
		t.Errorf("upgrade ran: %q", f.calls())
	}
}

func TestTwoHeadsRefuseAndNeverUpgrade(t *testing.T) {
	f := newFake(t, "branch")
	f.recorded("heads.out", "branch-heads.stdout")
	f.recorded("history.out", "branch-history.stdout")
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true})
	if res.OK || res.Error.Kind != dbadapter.ErrMultipleHeads || res.ExitCode() != 2 {
		t.Fatalf("%+v", res)
	}
	if !strings.Contains(res.Error.Message, b) || !strings.Contains(res.Error.Message, d) {
		t.Errorf("message: %q", res.Error.Message)
	}
	if f.called("upgrade") != 0 {
		t.Errorf("upgrade ran: %q", f.calls())
	}
}

func TestAPreviewThatFailsIsRecordedAndTheApplyGoesOn(t *testing.T) {
	f := newFake(t, "linear")
	f.recorded("current.out.2", "linear-current-head.stdout")
	f.put("preview.exit", "255")
	f.put("preview.out", "FAILED: This migration inspects the database; offline mode cannot\n")
	sqlPath := filepath.Join(t.TempDir(), "p.sql")
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, SQLPath: sqlPath})
	if !res.OK {
		t.Fatalf("%+v", res)
	}
	if res.PreviewError == nil || res.PreviewError.Kind != dbadapter.ErrNotSupported || !strings.Contains(res.PreviewError.Message, "offline mode") {
		t.Errorf("preview error: %+v", res.PreviewError)
	}
	if res.SQLFile != "" || res.SQLSHA256 != "" {
		t.Errorf("a failed preview left a file name: %+v", res)
	}
	if _, err := os.Stat(sqlPath); err == nil {
		t.Error("a failed preview wrote a file")
	}
	if f.called("upgrade heads") != 1 {
		t.Errorf("the upgrade did not run: %q", f.calls())
	}
}

const (
	lockText = "sqlalchemy.exc.OperationalError: (psycopg.errors.LockNotAvailable) canceling statement due to lock timeout\n" +
		"[SQL: ALTER TABLE orders ADD COLUMN note text]\n(Background on this error at: https://sqlalche.me/e/20/e3q8)\n"
	// what Alembic logs before it runs anything, when its connection can do transactional DDL
	txLog   = "INFO  [alembic.runtime.migration] Context impl PostgresqlImpl.\nINFO  [alembic.runtime.migration] Will assume transactional DDL.\n"
	runLine = "INFO  [alembic.runtime.migration] Running upgrade  -> 1a2b3c4d5e6f, create shop tables\n"
)

func lockFailures(f *fake, n int) {
	for i := 1; i <= n; i++ {
		f.put(fmt.Sprintf("upgrade.err.%d", i), txLog+runLine+"Traceback (most recent call last):\n  File \"x.py\", line 1\n"+lockText)
		f.put(fmt.Sprintf("upgrade.exit.%d", i), "1")
	}
}

func TestLockTimeoutIsRetriedWhenTransactionalAndUnchanged(t *testing.T) {
	f := newFake(t, "linear")
	lockFailures(f, 2) // the third try works
	// calls of "current": 1 before, 2 and 3 after the two failures (still empty), 4 the final check
	f.recorded("current.out.4", "linear-current-head.stdout")
	var slept []time.Duration
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, Retries: 5, Sleep: noSleep(&slept)})
	if !res.OK {
		t.Fatalf("%+v", res)
	}
	if f.called("upgrade heads") != 3 || len(slept) != 2 {
		t.Errorf("upgrades %d, waits %v", f.called("upgrade heads"), slept)
	}
}

func TestLockTimeoutIsNotRetriedWhenTheDDLIsNotTransactional(t *testing.T) {
	f := newFake(t, "linear")
	lockFailures(f, 3)
	var slept []time.Duration
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: false, Retries: 5, Sleep: noSleep(&slept)})
	if res.OK || res.Error.Kind != dbadapter.ErrLockTimeout || res.ExitCode() != 1 {
		t.Fatalf("%+v", res)
	}
	if f.called("upgrade heads") != 1 || len(slept) != 0 {
		t.Errorf("upgrades %d, waits %v", f.called("upgrade heads"), slept)
	}
}

func TestLockTimeoutIsNotRetriedWhenTheRevisionMoved(t *testing.T) {
	f := newFake(t, "linear")
	lockFailures(f, 3)
	f.recorded("current.out.2", "linear-current-mid.stdout") // after the failure the database is at b
	var slept []time.Duration
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, Retries: 5, Sleep: noSleep(&slept)})
	if res.OK || res.Error.Kind != dbadapter.ErrLockTimeout {
		t.Fatalf("%+v", res)
	}
	if f.called("upgrade heads") != 1 || len(slept) != 0 {
		t.Errorf("upgrades %d, waits %v", f.called("upgrade heads"), slept)
	}
	if len(res.RevisionAfter) != 1 || res.RevisionAfter[0] != b {
		t.Errorf("revision_after not re-read: %v", res.RevisionAfter)
	}
}

func TestRetriesAreBounded(t *testing.T) {
	f := newFake(t, "linear")
	lockFailures(f, 10)
	var slept []time.Duration
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, Retries: 2, Sleep: noSleep(&slept)})
	if res.OK || res.Error.Kind != dbadapter.ErrLockTimeout {
		t.Fatalf("%+v", res)
	}
	if f.called("upgrade heads") != 3 || len(slept) != 2 {
		t.Errorf("upgrades %d, waits %v", f.called("upgrade heads"), slept)
	}
}

func TestOtherFailuresAreNeverRetried(t *testing.T) {
	f := newFake(t, "linear")
	f.put("upgrade.err", "sqlalchemy.exc.ProgrammingError: relation \"orders\" already exists\n")
	f.put("upgrade.exit", "1")
	var slept []time.Duration
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, Retries: 5, Sleep: noSleep(&slept)})
	if res.OK || res.Error.Kind != dbadapter.ErrFailed || f.called("upgrade heads") != 1 {
		t.Fatalf("%+v", res)
	}
}

func TestTheDatabaseMustBeAtTheTargetAfterwards(t *testing.T) {
	f := newFake(t, "linear") // the upgrade "works" but current still says empty
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true})
	if res.OK || res.Error.Kind != dbadapter.ErrFailed || !strings.Contains(res.Error.Message, "not at") {
		t.Fatalf("%+v", res)
	}
}

func TestBackoffGrowsAndIsBounded(t *testing.T) {
	var total time.Duration
	prev := time.Duration(0)
	for n := 1; n <= 10; n++ {
		d := DefaultBackoff(n)
		if d < 5*time.Second || d > 150*time.Second {
			t.Errorf("retry %d waits %s", n, d)
		}
		if n <= 4 && d < prev {
			t.Errorf("retry %d waits %s, less than %s", n, d, prev)
		}
		prev = d
		total += d
	}
	if total > 16*time.Minute {
		t.Errorf("ten retries wait %s", total)
	}
}

func TestOutputIsCapped(t *testing.T) {
	f := newFake(t, "linear")
	f.put("heads.sh", "head -c 6000000 /dev/zero | tr '\\0' 'x'; echo\nhead -c 3000000 /dev/zero | tr '\\0' 'e' >&2\n")
	f.r.StdoutCap, f.r.StderrCap = 1000, 500
	out, err := f.r.Run(context.Background(), "heads")
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Stdout) != 1000 || !out.StdoutTruncated || len(out.Stderr) != 500 || !out.StderrTruncated || out.ExitCode != 0 {
		t.Errorf("stdout %d (%v), stderr %d (%v), exit %d", len(out.Stdout), out.StdoutTruncated, len(out.Stderr), out.StderrTruncated, out.ExitCode)
	}
	// a state read that does not fit is refused, not parsed
	if _, err := f.r.Heads(context.Background()); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("a truncated read was accepted: %v", err)
	}
}

func TestACommandThatRunsTooLongIsStopped(t *testing.T) {
	f := newFake(t, "linear")
	f.put("upgrade.sh", "sleep 30\n")
	f.r.CommandTimeout = 300 * time.Millisecond
	start := time.Now()
	_, err := f.r.Run(context.Background(), "upgrade", "heads")
	if err == nil || !strings.Contains(err.Error(), "did not finish") {
		t.Fatalf("%v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
}

func TestStoppingTheHelperSendsSIGTERMToAlembic(t *testing.T) {
	f := newFake(t, "linear")
	f.put("upgrade.sh", `
trap 'echo stopped > "$FAKE_DIR/got-term"; exit 143' TERM
echo started > "$FAKE_DIR/started"
sleep 30 &
wait
`)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan dbadapter.Result, 1)
	go func() { done <- f.r.Apply(ctx, ApplyOptions{Transactional: true}) }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(f.dir, "started")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("alembic never started")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case res := <-done:
		if res.OK || res.Error == nil || res.Error.Kind != dbadapter.ErrFailed {
			t.Errorf("%+v", res)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Apply did not return after the cancel")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "got-term")); err != nil {
		t.Error("alembic was not sent SIGTERM")
	}
}

func TestAChildThatIgnoresSIGTERMIsKilled(t *testing.T) {
	f := newFake(t, "linear")
	f.put("upgrade.sh", `
trap '' TERM
echo started > "$FAKE_DIR/started"
while true; do sleep 1; done
`)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := f.r.Run(ctx, "upgrade", "heads"); done <- err }()
	for i := 0; i < 500; i++ {
		if _, err := os.Stat(filepath.Join(f.dir, "started")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Error("no error")
		}
	case <-time.After(15 * time.Second):
		t.Fatal("a child that ignores SIGTERM was never killed")
	}
}

func TestDescribe(t *testing.T) {
	f := newFake(t, "linear")
	f.put("version.out", "alembic 1.14.1\n")
	d, err := f.r.Describe(context.Background())
	if err != nil || d.Engine != "alembic" || d.EngineVersion != "1.14.1" || d.Family != "postgresql" || !d.TransactionalDDL {
		t.Fatalf("%+v %v", d, err)
	}
	b, _ := json.Marshal(d)
	if strings.Contains(string(b), secretPW) {
		t.Error("secret in describe")
	}
	f.put("version.exit", "1")
	if _, err := f.r.Describe(context.Background()); err == nil {
		t.Error("a failing --version was accepted")
	}
}

func TestConfigFileIsPassedWithDashC(t *testing.T) {
	f := newFake(t, "linear")
	// a program that records its raw arguments
	script := filepath.Join(f.dir, "args")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"$@\" > \"$FAKE_DIR/raw\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.r.Command, f.r.Config = script, "ops/alembic.ini"
	if _, err := f.r.Run(context.Background(), "heads", "-v"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(f.dir, "raw")); strings.TrimSpace(string(b)) != "-c ops/alembic.ini heads -v" {
		t.Errorf("%q", b)
	}
}

func TestRunnerRefusesAMissingProgram(t *testing.T) {
	r := &Runner{Command: "no-such-program-here", URL: secretURL}
	if _, err := r.Run(context.Background(), "heads"); err == nil {
		t.Fatal("ran a missing program")
	} else if strings.Contains(err.Error(), secretPW) {
		t.Fatal(err)
	}
}

func TestRunReturnsRawTextAndCleanHidesSecrets(t *testing.T) {
	f := newFake(t, "linear")
	f.put("heads.out", "url "+secretURL+" pw "+secretPW+"\n")
	out, err := f.r.Run(context.Background(), "heads")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Stdout, secretPW) {
		t.Fatal("Run must return the raw text, so that parsing is not changed by a password")
	}
	got := f.r.CleanText(out.Stdout, false)
	if strings.Contains(got, secretPW) || strings.Contains(got, "db.example") || strings.Contains(got, secretURL) {
		t.Errorf("Clean left a secret: %q", got)
	}
}

// A password that is also a word in the output must not change what is parsed.
func TestAShortOrCommonPasswordDoesNotBreakParsing(t *testing.T) {
	for _, pw := range []string{"head", "Rev", "Parent", "a", "1a2b3c4d5e6f"} {
		f := newFake(t, "linear")
		f.recorded("current.out.2", "linear-current-head.stdout")
		f.r.URL = "postgresql://" + pw + ":" + pw + "@db.example/shop"
		res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true})
		if !res.OK || len(res.Changes) != 3 || res.RevisionAfter[0] != c {
			t.Errorf("password %q: %+v", pw, res)
		}
	}
}

func TestACutSecretIsHiddenAtTheCap(t *testing.T) {
	f := newFake(t, "linear")
	f.r.URL = "postgresql://app:Zq9xLongSecret77@db.example/shop"
	// the output is cut in the middle of the password, then the rest is discarded
	f.put("heads.sh", `printf 'pre fix Zq9xLongSe'; head -c 100000 /dev/zero | tr '\0' 'x'`+"\n")
	f.r.StdoutCap = len("pre fix Zq9xLongSe")
	out, err := f.r.Run(context.Background(), "heads")
	if err != nil || !out.StdoutTruncated {
		t.Fatal(err, out.StdoutTruncated)
	}
	if got := f.r.CleanText(out.Stdout, out.StdoutTruncated); strings.Contains(got, "Zq9x") {
		t.Errorf("the first half of the password was kept: %q", got)
	}
	if got := f.r.CleanText(out.Stdout, false); !strings.Contains(got, "Zq9x") {
		t.Error("control: the test no longer shows what the truncation flag is for")
	}
}

func TestHostAndUserAreHiddenInMessages(t *testing.T) {
	f := newFake(t, "linear")
	f.put("upgrade.err", "FATAL: no pg_hba.conf entry for host db.example, user app, database shop\nbut the application goes on\n")
	f.put("upgrade.exit", "1")
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true})
	out := mustMarshal(t, res)
	if strings.Contains(out, "db.example") || strings.Contains(out, "user app,") {
		t.Errorf("host or user in the result:\n%s", out)
	}
	if !strings.Contains(out, "application") {
		t.Errorf("a word that contains the user name was damaged:\n%s", out)
	}
}

func TestNoRetryWhenAlembicDidNotAssumeTransactionalDDL(t *testing.T) {
	f := newFake(t, "linear")
	for i := 1; i <= 3; i++ { // the family says transactional, but this project's connection is not
		f.put(fmt.Sprintf("upgrade.err.%d", i), "INFO  [alembic.runtime.migration] Will assume non-transactional DDL.\n"+runLine+lockText)
		f.put(fmt.Sprintf("upgrade.exit.%d", i), "1")
	}
	var slept []time.Duration
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, Retries: 5, Sleep: noSleep(&slept)})
	if res.OK || res.Error.Kind != dbadapter.ErrLockTimeout || f.called("upgrade heads") != 1 || len(slept) != 0 {
		t.Fatalf("upgrades %d: %+v", f.called("upgrade heads"), res)
	}
}

func TestNoRetryWhenAMigrationAlreadyFinished(t *testing.T) {
	f := newFake(t, "linear")
	for i := 1; i <= 3; i++ { // two "Running upgrade" lines: the first change ran to its end
		f.put(fmt.Sprintf("upgrade.err.%d", i), txLog+runLine+"INFO  [alembic.runtime.migration] Running upgrade 1a2b3c4d5e6f -> 2b3c4d5e6f70, add orders\n"+lockText)
		f.put(fmt.Sprintf("upgrade.exit.%d", i), "1")
	}
	var slept []time.Duration
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, Retries: 5, Sleep: noSleep(&slept)})
	if res.OK || res.Error.Kind != dbadapter.ErrLockTimeout || f.called("upgrade heads") != 1 {
		t.Fatalf("upgrades %d: %+v", f.called("upgrade heads"), res)
	}
}

func TestLockTextInTheMigrationsOwnLogIsNotALockTimeout(t *testing.T) {
	f := newFake(t, "linear")
	f.put("upgrade.err", txLog+runLine+"my migration: waiting, a lock timeout is possible here\nTraceback (most recent call last):\nValueError: bad data\n")
	f.put("upgrade.exit", "1")
	var slept []time.Duration
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, Retries: 5, Sleep: noSleep(&slept)})
	if res.OK || res.Error.Kind != dbadapter.ErrFailed || f.called("upgrade heads") != 1 {
		t.Fatalf("%+v", res)
	}
}

func TestFinalErrorLineIgnoresSQLAlchemyTrailers(t *testing.T) {
	if got := finalErrorLine("x\nValueError: boom\n[SQL: select 1]\n[parameters: ()]\n(Background on this error at: https://x)\n\n"); got != "ValueError: boom" {
		t.Errorf("%q", got)
	}
	if finalErrorLine("") != "" {
		t.Error("empty")
	}
}

func TestTargetIsValidatedBeforeAnythingRuns(t *testing.T) {
	for _, target := range []string{"--sql", "-x", "+1", "heads@head", "a b", "3c4d5e6f7081; rm", "head:heads", ".", "x/y"} {
		f := newFake(t, "linear")
		res := f.r.Apply(context.Background(), ApplyOptions{Target: target, Transactional: true})
		if res.OK || res.Error == nil || res.ExitCode() != dbadapter.ExitRefused {
			t.Errorf("target %q: %+v", target, res)
		}
		if got := f.calls(); len(got) != 1 || got[0] != "" { // calls is [""] when the file is missing: nothing ran at all
			t.Errorf("target %q: alembic was run: %q", target, got)
		}
	}
	// well-formed but not a full id of these files (a prefix, "base", a made-up id): refused after the history is read, before any upgrade
	for _, target := range []string{"abcdef012345", "2b3c", "base"} {
		f := newFake(t, "linear")
		res := f.r.Apply(context.Background(), ApplyOptions{Target: target, Transactional: true})
		if res.OK || res.Error.Kind != dbadapter.ErrUnknownRevision || f.called("upgrade") != 0 {
			t.Errorf("%q: %+v %q", target, res, f.calls())
		}
	}
}

func TestAnExplicitTargetAppliesAndReportsOnlyChangesUpToIt(t *testing.T) {
	f := newFake(t, "linear")
	f.recorded("current.out.2", "linear-current-mid.stdout") // after the upgrade the database is at b
	res := f.r.Apply(context.Background(), ApplyOptions{Target: b, Transactional: true})
	if !res.OK || res.Target != b {
		t.Fatalf("%+v", res)
	}
	if len(res.Changes) != 2 || res.Changes[0].ID != a || res.Changes[1].ID != b {
		t.Errorf("changes beyond the target were claimed: %+v", res.Changes)
	}
	if got := f.calls(); !strings.Contains(strings.Join(got, "|"), "upgrade "+b) {
		t.Errorf("calls %q", got)
	}
}

func TestRevisionAfterIsUnknownWhenItCannotBeRead(t *testing.T) {
	f := newFake(t, "linear")
	f.put("upgrade.err", "boom\n")
	f.put("upgrade.exit", "1")
	f.put("current.sh.2", "echo 'cannot connect' >&2; exit 1\n")
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true})
	if res.OK || !res.RevisionAfterUnknown || len(res.RevisionAfter) != 0 {
		t.Fatalf("%+v", res)
	}
	if !strings.Contains(strings.Join(res.EngineMessages, "\n"), "unknown") {
		t.Errorf("messages: %v", res.EngineMessages)
	}
	if out := mustMarshal(t, res); !strings.Contains(out, `"revision_after_unknown": true`) {
		t.Errorf("not in the result:\n%s", out)
	}
}

func TestTheReReadAfterACancelHasItsOwnShortLimit(t *testing.T) {
	f := newFake(t, "linear")
	f.put("upgrade.sh", `
trap 'exit 143' TERM
echo started > "$FAKE_DIR/started"
sleep 30 &
wait
`)
	f.put("current.sh.2", "sleep 30\n") // the re-read hangs
	f.r.RereadTimeout = 400 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan dbadapter.Result, 1)
	go func() { done <- f.r.Apply(ctx, ApplyOptions{Transactional: true}) }()
	for i := 0; i < 500; i++ {
		if _, err := os.Stat(filepath.Join(f.dir, "started")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case res := <-done:
		if res.OK || !res.RevisionAfterUnknown {
			t.Errorf("%+v", res)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the re-read after a cancel was not bounded")
	}
}

func TestRetryTimeBudget(t *testing.T) {
	f := newFake(t, "linear")
	lockFailures(f, 10)
	clock := time.Now()
	var slept []time.Duration
	res := f.r.Apply(context.Background(), ApplyOptions{
		Transactional: true, Retries: 50, RetryBudget: 10 * time.Minute,
		Now: func() time.Time { return clock },
		Sleep: func(_ context.Context, d time.Duration) error {
			slept = append(slept, d)
			clock = clock.Add(4 * time.Minute)
			return nil
		},
	})
	if res.OK || res.Error.Kind != dbadapter.ErrLockTimeout {
		t.Fatalf("%+v", res)
	}
	if n := f.called("upgrade heads"); n != 4 { // fails at 0, 4, 8 minutes, and a fourth at 12 gives up
		t.Errorf("upgrades %d, waits %v", n, slept)
	}
}

func TestStderrMemoryIsBounded(t *testing.T) {
	f := newFake(t, "linear")
	f.put("upgrade.sh", `
z=$(head -c 3000 /dev/zero | tr "\\0" z)
yes "INFO  [alembic.runtime.migration] Running upgrade a -> b, $z" | head -n 12000 >&2
yes "just a long log line that is not an upgrade" | head -n 20000 >&2
echo 'noise that is not an upgrade line' >&2
`)
	f.r.StderrCap = 4096
	out, err := f.r.Run(context.Background(), "upgrade", "heads")
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Stderr) > 4096 {
		t.Errorf("stderr %d", len(out.Stderr))
	}
	if len(out.LineTimes) > maxStampedLines {
		t.Errorf("%d timed lines", len(out.LineTimes))
	}
	for _, lt := range out.LineTimes {
		if len(lt.Line) > maxLineKept+3 || !strings.Contains(lt.Line, "Running upgrade") {
			t.Fatalf("a kept line: %d bytes %q", len(lt.Line), lt.Line[:40])
		}
	}
}

func TestBeforeUpgradeRunsBeforeEveryTryAndCanStopTheApply(t *testing.T) {
	f := newFake(t, "linear")
	lockFailures(f, 2)
	f.recorded("current.out.4", "linear-current-head.stdout")
	var slept []time.Duration
	calls := 0
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, Retries: 5, Sleep: noSleep(&slept),
		BeforeUpgrade: func(context.Context) error { calls++; return nil }})
	if !res.OK || calls != 3 {
		t.Fatalf("calls %d: %+v", calls, res)
	}
	g := newFake(t, "linear")
	res = g.r.Apply(context.Background(), ApplyOptions{Transactional: true,
		BeforeUpgrade: func(context.Context) error { return errors.New("the lock is gone") }})
	if res.OK || res.Error.Kind != dbadapter.ErrFailed || !strings.Contains(res.Error.Message, "lock is gone") || g.called("upgrade") != 0 {
		t.Fatalf("%+v %q", res, g.calls())
	}
}

func TestPlanOnlyReads(t *testing.T) {
	f := newFake(t, "linear")
	p, perr := f.r.Plan(context.Background(), "")
	if perr != nil || p.Done || len(p.Changes) != 3 || p.Want[0] != c {
		t.Fatalf("%+v %v", p, perr)
	}
	for _, call := range f.calls() {
		if strings.HasPrefix(call, "upgrade") {
			t.Errorf("Plan ran %q", call)
		}
	}
}

// Guards the environment allowlist: the child inherits nothing but the
// allowlist and what the caller names, and never LAUNCHWAY_* or the variable the
// address was read from, even when the caller names them.
func TestChildEnvironmentIsAnAllowlist(t *testing.T) {
	f := newFake(t, "linear")
	t.Setenv("SENTINEL_STORE_SECRET", "sentinel-value")
	t.Setenv("LAUNCHWAY_TOKEN", "lw-token")
	t.Setenv("LAUNCHWAY_BRANCH", "main")
	t.Setenv("LAUNCHWAY_X", "lwx-sentinel")
	t.Setenv("ANOTHER_STORE_KEY", "other")
	t.Setenv("PYTHONPATH", "/opt/app")
	t.Setenv("LC_ALL", "C.UTF-8")
	t.Setenv("PGSSLMODE", "require")
	t.Setenv("PGPASSWORD", "pgpw-sentinel")
	t.Setenv("LISTED_BY_CALLER", "yes")
	f.r.Env = os.Environ()
	f.r.Env = append(f.r.Env, "FAKE_DIR="+f.dir)
	f.r.PassEnv = []string{"FAKE_DIR", "LISTED_BY_CALLER", "LAUNCHWAY_BRANCH", "LAUNCHWAY_X", "DB_URL"}
	if _, err := f.r.Run(context.Background(), "heads"); err != nil {
		t.Fatal(err)
	}
	env := f.env("heads", 1)
	for _, bad := range []string{"SENTINEL_STORE_SECRET", "LAUNCHWAY_TOKEN", "ANOTHER_STORE_KEY", "PGPASSWORD", "pgpw-sentinel", "DB_URL=", "LAUNCHWAY_BRANCH", "LAUNCHWAY_X", "lwx-sentinel"} {
		if strings.Contains(env, bad) {
			t.Errorf("%q reached the child:\n%s", bad, env)
		}
	}
	for _, want := range []string{"PATH=", "PYTHONPATH=/opt/app", "LC_ALL=C.UTF-8", "PGSSLMODE=require", "LISTED_BY_CALLER=yes", "DATABASE_URL=" + secretURL} {
		if !strings.Contains(env, want) {
			t.Errorf("%q missing:\n%s", want, env)
		}
	}
}

func TestNoRetryWhenAlembicSaidNothingAboutTransactionalDDL(t *testing.T) {
	f := newFake(t, "linear")
	for i := 1; i <= 3; i++ { // neither "Will assume transactional DDL." nor its opposite
		f.put(fmt.Sprintf("upgrade.err.%d", i), runLine+lockText)
		f.put(fmt.Sprintf("upgrade.exit.%d", i), "1")
	}
	var slept []time.Duration
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, Retries: 5, Sleep: noSleep(&slept)})
	if res.OK || res.Error.Kind != dbadapter.ErrLockTimeout || f.called("upgrade heads") != 1 || len(slept) != 0 {
		t.Fatalf("upgrades %d: %+v", f.called("upgrade heads"), res)
	}
}

func TestNoRetryWhenTheFilesCouldCommitByThemselves(t *testing.T) {
	cases := map[string]func(f *fake){
		"autocommit_block": func(f *fake) {
			appendTo(f, "migrations/versions/2b3c4d5e6f70_x.py", "\nwith op.get_context().autocommit_block():\n    pass\n")
		},
		"COMMIT": func(f *fake) { appendTo(f, "migrations/versions/3c4d5e6f7081_x.py", "\nop.execute('COMMIT')\n") },
		"concurrently": func(f *fake) {
			appendTo(f, "migrations/versions/1a2b3c4d5e6f_x.py", "\nop.execute('create index concurrently i on t(a)')\n")
		},
		"per migration": func(f *fake) {
			appendTo(f, "migrations/env.py", "\ncontext.configure(transaction_per_migration=True)\n")
		},
		"no begin_transaction": func(f *fake) {
			b, _ := os.ReadFile(filepath.Join(f.proj, "migrations/env.py"))
			_ = os.WriteFile(filepath.Join(f.proj, "migrations/env.py"), []byte(strings.ReplaceAll(string(b), "begin_transaction", "begin_work")), 0o644)
		},
		"no env.py": func(f *fake) { _ = os.Remove(filepath.Join(f.proj, "migrations/env.py")) },
	}
	for name, mutate := range cases {
		f := newFake(t, "linear")
		mutate(f)
		lockFailures(f, 3)
		var slept []time.Duration
		res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, Retries: 5, Sleep: noSleep(&slept)})
		if res.OK || res.Error.Kind != dbadapter.ErrLockTimeout || f.called("upgrade heads") != 1 || len(slept) != 0 {
			t.Errorf("%s: upgrades %d: %+v", name, f.called("upgrade heads"), res)
		}
		if !strings.Contains(res.Error.Message, "not retried") {
			t.Errorf("%s: the message does not say why: %q", name, res.Error.Message)
		}
	}
}

func appendTo(f *fake, rel, text string) {
	p := filepath.Join(f.proj, rel)
	b, err := os.ReadFile(p)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, append(b, text...), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// Names that must stay exact are not touched by the host and user scrub, and a host is hidden as a whole word only.
func TestHostAndUserScrubTouchesMessagesAndWholeWordsOnly(t *testing.T) {
	f := newFake(t, "linear")
	f.r.URL = "postgresql://app:Pw-long-secret-1@postgres/shop"
	f.recorded("current.out.2", "linear-current-head.stdout")
	f.put("preview.out", "BEGIN;\nCOMMIT;\n")
	f.put("upgrade.err", "connected to postgres as app\n")
	sql := filepath.Join(t.TempDir(), "postgres-app.sql")
	res := f.r.Apply(context.Background(), ApplyOptions{Transactional: true, SQLPath: sql})
	if !res.OK {
		t.Fatalf("%+v", res)
	}
	if res.SQLFile != "postgres-app.sql" {
		t.Errorf("a file name was changed: %q", res.SQLFile)
	}
	for _, ch := range res.Changes {
		if !strings.HasPrefix(ch.File, "migrations/versions/") {
			t.Errorf("a change file was changed: %q", ch.File)
		}
	}
	got := f.r.FinishResult(dbadapter.Result{Format: dbadapter.Format, Verb: dbadapter.VerbApply, Target: "postgres",
		EngineMessages: []string{"postgresql is up; connected to postgres as app; app-init.py ran; application ok"}})
	if got.Target != "postgres" {
		t.Errorf("target changed: %q", got.Target)
	}
	m := got.EngineMessages[0]
	if m != "postgresql is up; connected to [redacted] as [redacted]; app-init.py ran; application ok" {
		t.Errorf("message: %q", m)
	}
}
