package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/awsauth"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
)

// probeSource is a source of migrations from the data layer's test files, which this build does not have: a database migrated
// with it holds migrations ahead of the build.
func probeSource(t *testing.T, dir string) data.Source {
	t.Helper()
	return data.Source{Name: "probe", FS: os.DirFS(filepath.Join(testlib.Root(t), "kernel", "data", "testdata", dir))}
}

// appURL is the address of the database of an owner's address as the application login.
func appURL(t *testing.T, ownerURL string) string {
	t.Helper()
	u, err := url.Parse(ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	l := testlib.Logins()
	u.User = url.UserPassword(l.App, l.App)
	return u.String()
}

// startWith runs serve with the command line of s changed by change, and returns what it refused with and what -check printed.
func startWith(t *testing.T, s setup, extra ...string) (string, error) {
	t.Helper()
	a, err := configure(append(append([]string{}, s.args...), extra...))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = serve(t.Context(), t.Context(), slog.New(slog.DiscardHandler), a, wiring{}, &out)
	return out.String(), err
}

func TestTheServerRefusesASchemaBehindTheBuild(t *testing.T) {
	s := setupOn(t, appURL(t, testlib.EmptyDatabaseURL(t)))
	if _, err := startWith(t, s, "-check"); !errors.Is(err, data.ErrBehind) {
		t.Errorf("a database with no migration: %v", err)
	}
}

func TestTheServerRefusesARemovingMigrationItDoesNotKnow(t *testing.T) {
	s := setupOn(t, testlib.DatabaseURL(t, probeSource(t, "removing_last")))
	if _, err := startWith(t, s, "-check"); !errors.Is(err, data.ErrAhead) {
		t.Errorf("a schema a newer build contracted: %v", err)
	}
}

func TestTheCheckNamesTheMigrationsAheadOfTheBuildAndPasses(t *testing.T) {
	s := setupOn(t, testlib.DatabaseURL(t, append(moduleSources(t), probeSource(t, "ok"))...))
	out, err := startWith(t, s, "-check")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"devices", "git", "ping"} {
		if want := newestOf(t, name); !strings.Contains(out, want) {
			t.Errorf("the check does not say %q:\n%s", want, out)
		}
	}
	for _, want := range []string{"probe/0001_", "probe/0002_add_note", "sources recorded in the ledger of migrations that this build does not have, their schemas presumably left behind (kept, not removed): probe", "ok database", "ok erase-database", "ok schema", "ok key-service", "ok blob-stores", "ledger: months ahead end ", "ok listen", "operators: none yet: run server setup-code", "ledger notices: 0 waiting, oldest 0s, 0 parked, warn false"} {
		if !strings.Contains(out, want) {
			t.Errorf("the check does not say %q:\n%s", want, out)
		}
	}
}

// The start logs a schema left behind by a source the build lacks, as a warning, and serves.
func TestTheStartNamesASchemaLeftBehindAndServes(t *testing.T) {
	s := setupOn(t, testlib.DatabaseURL(t, append(moduleSources(t), probeSource(t, "ok"))...))
	logs := &logLines{told: make(chan struct{}, 1)}
	ctx, stop := context.WithCancel(t.Context())
	r := launchLogging(ctx, t, s, wiring{}, stop, logs)
	r.stop()
	if code := <-r.done; code != 0 {
		t.Errorf("the server stopped with %d", code)
	}
	if n := logs.warned("schema", "their schemas presumably left behind (kept, not removed): probe"); n != 1 {
		t.Errorf("%d warnings name the schema left behind, want 1: %v", n, logs.lines)
	}
}

func TestTheServerRefusesAKeyServiceWithoutItsKey(t *testing.T) {
	s := newSetup(t)
	if err := os.WriteFile(s.keyring, []byte(`{"keys": {"other": "`+strings.Repeat("72", 32)+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startWith(t, s, "-check"); !errors.Is(err, errKeyService) {
		t.Errorf("a keyring without the key reference: %v", err)
	}
}

func TestTheServerRefusesABlobStoreThatFailsItsSelfCheck(t *testing.T) {
	s := newSetup(t)
	creds := filepath.Join(t.TempDir(), "credentials")
	text, err := json.Marshal(map[string]string{"access_key_id": "test-id", "secret_access_key": strings.Repeat("x", 8)})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(creds, text, 0o600); err != nil {
		t.Fatal(err)
	}
	// Nothing listens on the store's address: the store is made, and fails each step of the self-check.
	args := append(s.without("-blob-dir"), "-blob-s3-endpoint", "http://127.0.0.1:1", "-blob-s3-bucket", "launchway-test", "-blob-s3-region", "test-1",
		"-blob-s3-credentials-file", creds, "-blob-s3-allow-networks", "127.0.0.0/8", "-check")
	a, err := configure(args)
	if err != nil {
		t.Fatal(err)
	}
	if err = serve(t.Context(), t.Context(), slog.New(slog.DiscardHandler), a, wiring{}, io.Discard); !errors.Is(err, errStore) {
		t.Errorf("a store that does not answer: %v", err)
	}
}

// With -blob-s3-role the server signs with the role its environment describes, here a pod's credentials endpoint, and reads no key file.
func TestTheServerSignsForTheStoreWithItsRole(t *testing.T) {
	s := newSetup(t)
	var asked atomic.Int32
	role := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		ends := time.Now().Add(time.Hour).Format(time.RFC3339)
		if _, err := fmt.Fprintf(w, `{"AccessKeyId":"test-id","SecretAccessKey":"xxxxxxxx","Token":"t","Expiration":%q}`, ends); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(role.Close)
	args := append(s.without("-blob-dir"), "-blob-s3-endpoint", "http://127.0.0.1:1", "-blob-s3-bucket", "launchway-test", "-blob-s3-region", "test-1",
		"-blob-s3-role", "-blob-s3-allow-networks", "127.0.0.0/8", "-check")
	a, err := configure(args)
	if err != nil {
		t.Fatal(err)
	}
	a.more.store.identity = awsauth.Config{ContainerURI: role.URL}
	if err = serve(t.Context(), t.Context(), slog.New(slog.DiscardHandler), a, wiring{}, io.Discard); !errors.Is(err, errStore) || asked.Load() == 0 {
		t.Errorf("a store that does not answer: %v, the role asked %d times", err, asked.Load())
	}
}

func TestTheStoresCredentialsMustBeTheirJSON(t *testing.T) {
	unknown, err := json.Marshal(map[string]string{"access_key_id": "a", "secret_access_key": strings.Repeat("b", 8), "x": "1"})
	if err != nil {
		t.Fatal(err)
	}
	half, err := json.Marshal(map[string]string{"access_key_id": "a"})
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"empty": "", "no secret": string(half), "unknown": string(unknown)} {
		file := filepath.Join(t.TempDir(), "credentials")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readCredentials(file); err == nil || text != "" && !errors.Is(err, errCredentials) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheServerRefusesAWebDirectoryWithoutThePage(t *testing.T) {
	s := newSetup(t)
	if _, err := startWith(t, s, "-web-dir", t.TempDir(), "-check"); !errors.Is(err, errWebDir) {
		t.Errorf("an empty web directory: %v", err)
	}
}

func TestMigrateAppliesTheBuildHoldsNothingNewAndIsIdempotent(t *testing.T) {
	owner := testlib.EmptyDatabaseURL(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "owner")
	if err := os.WriteFile(file, []byte(owner+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := testlib.Logins()
	args := []string{"migrate", "-owner-database-url-file", file, "-owner-login", l.Owner, "-app-login", l.App, "-read-login", l.Read, "-erase-login", l.Erase}
	var first, again bytes.Buffer
	if code := run(t.Context(), t.Context(), args, &first, io.Discard, wiring{}); code != 0 {
		t.Fatalf("migrate: %d", code)
	}
	if !strings.Contains(first.String(), "applied kernel/0001_") || !strings.Contains(first.String(), "applied ping/0001_") ||
		!strings.Contains(first.String(), "applied git/0001_") || strings.Contains(first.String(), "held ") {
		t.Errorf("the first run of a new database:\n%s", first.String())
	}
	if code := run(t.Context(), t.Context(), args, &again, io.Discard, wiring{}); code != 0 || strings.Contains(again.String(), "applied ") {
		t.Errorf("the second run: %d\n%s", code, again.String())
	}
	pool, err := data.Open(t.Context(), data.Config{URL: appURL(t, owner)})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if state, err := pool.CheckSchema(t.Context(), moduleSources(t)...); err != nil || len(state.Ahead) != 0 || len(state.Waiting) != 0 {
		t.Errorf("the schema after migrate: %+v %v", state, err)
	}
}

// newestOf is what the check says of a module whose migrations the database all has, with the number read from the module's own files.
func newestOf(t *testing.T, name string) string {
	t.Helper()
	newest := ""
	for _, src := range moduleSources(t) {
		if src.Name != name {
			continue
		}
		files, err := fs.Glob(src.FS, path.Join(cmp.Or(src.Dir, "migrations"), "[0-9]*.sql"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			number, _, _ := strings.Cut(path.Base(f), "_")
			newest = max(newest, number)
		}
	}
	if newest == "" {
		t.Fatalf("no migration of the module %s", name)
	}
	return fmt.Sprintf("%s: build %s, database %s", name, newest, newest)
}

// moduleSources are the migration sources of the modules the server serves.
func moduleSources(t *testing.T) []data.Source {
	t.Helper()
	sources, err := servedSources()
	if err != nil {
		t.Fatal(err)
	}
	return sources
}

// A module's tables are part of the schema the build needs: a database that lacks a module's migration is behind the build, and
// the server does not start on it.
func TestTheServerRefusesADatabaseWithoutAModulesMigration(t *testing.T) {
	s := setupOn(t, testlib.DatabaseURL(t))
	_, err := startWith(t, s, "-check")
	if !errors.Is(err, data.ErrBehind) {
		t.Errorf("a database without the ping module's tables: %v", err)
	}
}

// A module's migration that was applied is the module's file to the byte: a database that recorded another file under the
// module's name and number (an edited migration) is refused at start.
func TestTheServerRefusesAModuleWhoseRecordedMigrationsDifferFromItsFiles(t *testing.T) {
	var ping data.Source
	for _, src := range moduleSources(t) {
		if src.Name == "ping" {
			ping = src
		}
	}
	files, err := data.Load(ping)
	if err != nil || len(files) == 0 {
		t.Fatalf("the ping module's migrations: %v", err)
	}
	edited := fstest.MapFS{}
	for _, m := range files {
		edited["migrations/"+m.File()] = &fstest.MapFile{Data: []byte(m.SQL + "\nCOMMENT ON TABLE ping.echoes IS 'class=operational; about=edited after it was applied';\n")}
	}
	s := setupOn(t, testlib.DatabaseURL(t, data.Source{Name: "ping", FS: edited}))
	if _, err = startWith(t, s, "-check"); !errors.Is(err, data.ErrChanged) {
		t.Errorf("a database that applied an edited migration of the ping module: %v", err)
	}
}

// The files a module embeds, which the server applies, are the files the migration check reads (modules/<name>/migrations): a
// module that embedded its migrations from anywhere else would be applied unchecked.
func TestEveryModulesMigrationsAreTheFilesTheCheckReads(t *testing.T) {
	root := testlib.Root(t)
	for _, src := range moduleSources(t) {
		applied, err := data.Load(src)
		if err != nil {
			t.Fatal(err)
		}
		checked, err := data.Load(data.Source{Name: src.Name, FS: os.DirFS(filepath.Join(root, "modules", src.Name))})
		if err != nil {
			t.Fatalf("module %s: its migrations are not under modules/%s/migrations: %v", src.Name, src.Name, err)
		}
		if data.Fingerprint(applied) != data.Fingerprint(checked) {
			t.Errorf("module %s: the migrations it embeds are not the files under modules/%s/migrations", src.Name, src.Name)
		}
	}
}

func TestMigrateRefusesAnyLoginButTheOwner(t *testing.T) {
	owner := testlib.EmptyDatabaseURL(t)
	file := filepath.Join(t.TempDir(), "app")
	if err := os.WriteFile(file, []byte(appURL(t, owner)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := testlib.Logins()
	args := []string{"migrate", "-owner-database-url-file", file, "-owner-login", l.Owner, "-app-login", l.App, "-read-login", l.Read, "-erase-login", l.Erase}
	if code := run(t.Context(), t.Context(), args, io.Discard, io.Discard, wiring{}); code == 0 {
		t.Error("migrate ran as the application login")
	}
}

func TestMigrateAndTheScriptRefuseACommandLineWithoutTheLogins(t *testing.T) {
	for _, args := range [][]string{
		{"migrate"},
		{"migrate", "-owner-login", "o", "-app-login", "a", "-read-login", "r", "-erase-login", "e"},
		{"database-script", "-owner-login", "o"},
		{"database-script", "-owner-login", "o", "-app-login", "a", "-read-login", "r", "-erase-login", "e", "extra"},
	} {
		if code := run(t.Context(), t.Context(), args, io.Discard, io.Discard, wiring{}); code == 0 {
			t.Errorf("%v ran", args)
		}
	}
}

func TestTheDatabaseScriptNamesEachLogin(t *testing.T) {
	var out bytes.Buffer
	args := []string{"database-script", "-owner-login", "lw_owner", "-app-login", "lw_app", "-read-login", "lw_read", "-erase-login", "lw_erase"}
	if code := run(t.Context(), t.Context(), args, &out, io.Discard, wiring{}); code != 0 {
		t.Fatalf("database-script: %d", code)
	}
	for _, login := range []string{"lw_owner", "lw_app", "lw_read", "lw_erase"} {
		if !strings.Contains(out.String(), login) {
			t.Errorf("the script does not name %s", login)
		}
	}
}

// The backup login is an option of the script: without it the script is the two it always was, with it the third names the login.
func TestTheDatabaseScriptPrintsTheBackupLoginsRightsOnlyWhenAsked(t *testing.T) {
	base := []string{"database-script", "-owner-login", "lw_owner", "-app-login", "lw_app", "-read-login", "lw_read", "-erase-login", "lw_erase"}
	var without, with bytes.Buffer
	if code := run(t.Context(), t.Context(), base, &without, io.Discard, wiring{}); code != 0 {
		t.Fatalf("database-script: %d", code)
	}
	if code := run(t.Context(), t.Context(), append(slices.Clone(base), "-backup-login", "lw_backup"), &with, io.Discard, wiring{}); code != 0 {
		t.Fatalf("database-script with the backup login: %d", code)
	}
	if strings.Contains(without.String(), "backup.sql") || strings.Contains(without.String(), "lw_backup") {
		t.Error("the script holds the backup login's rights though none was asked for")
	}
	for _, want := range []string{"-- backup.sql", "lw_backup"} {
		if !strings.Contains(with.String(), want) {
			t.Errorf("the script does not hold %q", want)
		}
	}
	if code := run(t.Context(), t.Context(), append(slices.Clone(base), "-backup-login", "lw_app"), io.Discard, io.Discard, wiring{}); code == 0 {
		t.Error("a backup login that is the application login was accepted")
	}
}

func TestEverySecretFileMustBeReadableByItsOwnerOnly(t *testing.T) {
	for _, flag := range []string{"-database-url-file", "-erase-database-url-file", "-cursor-key-file"} {
		s := newSetup(t)
		file := flagValue(t, s, flag)
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		// The file as written, and readable by its group too.
		if err = os.Chmod(file, info.Mode().Perm()|0o040); err != nil {
			t.Fatal(err)
		}
		if _, err := startWith(t, s, "-check"); !errors.Is(err, errSecretFile) {
			t.Errorf("%s readable by its group: %v", flag, err)
		}
	}
	s := newSetup(t)
	link := filepath.Join(t.TempDir(), "db")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	if _, err := startWith(t, s, "-database-url-file", link, "-check"); !errors.Is(err, errSecretFile) {
		t.Errorf("a directory as a secret: %v", err)
	}
}

func TestTheCheckFailsOnWhatServingWouldRefuse(t *testing.T) {
	s := newSetup(t)
	short := filepath.Join(t.TempDir(), "cursor")
	if err := os.WriteFile(short, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startWith(t, s, "-cursor-key-file", short, "-check"); err == nil {
		t.Error("the check passed a cursor key the server refuses")
	}
	var lc net.ListenConfig
	taken, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := taken.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	out, err := startWith(t, s, "-listen", taken.Addr().String(), "-check")
	if err == nil || !strings.Contains(out, "FAILED listen") {
		t.Errorf("the check passed an address it cannot listen on: %v\n%s", err, out)
	}
}

// flagValue is the value of a flag of the setup's command line.
func flagValue(t *testing.T, s setup, flag string) string {
	t.Helper()
	for i := 0; i+1 < len(s.args); i += 2 {
		if s.args[i] == flag {
			return s.args[i+1]
		}
	}
	t.Fatalf("the setup has no %s", flag)
	return ""
}

func TestTheRunAfterARolloutNeedsTheOperatorsWordThatTheOlderBuildIsGone(t *testing.T) {
	base := []string{"-owner-database-url-file", "f", "-owner-login", "o", "-app-login", "a", "-read-login", "r", "-erase-login", "e"}
	for _, extra := range [][]string{{"-removing"}, {"-older-builds-stopped"}} {
		if _, err := parseCommand("migrate", append(slices.Clone(base), extra...)); !errors.Is(err, errMigrateUsage) {
			t.Errorf("%v: %v", extra, err)
		}
	}
	c, err := parseCommand("migrate", append(slices.Clone(base), "-removing", "-older-builds-stopped"))
	if err != nil || !c.removing {
		t.Errorf("both: %+v %v", c, err)
	}
}

// The host's code commands check the schema as the server does: behind the build, or holding a removing migration it does not know,
// no code is issued.
func TestTheHostsCodeCommandsRefuseASchemaTheBuildDoesNotFit(t *testing.T) {
	for name, s := range map[string]setup{
		"behind": setupOn(t, appURL(t, testlib.EmptyDatabaseURL(t))),
		"ahead":  setupOn(t, testlib.DatabaseURL(t, probeSource(t, "removing_last"))),
	} {
		a, err := configure(s.args)
		if err != nil {
			t.Fatal(err)
		}
		for which, operator := range map[string]uuid.UUID{"setup-code": uuid.Nil, "recovery-code": uuid.New()} {
			_, err = issueCode(t.Context(), a, wiring{}, target{operator: operator}, "lost every passkey", "", io.Discard)
			if !errors.Is(err, data.ErrBehind) && !errors.Is(err, data.ErrAhead) {
				t.Errorf("%s on a schema %s: %v", which, name, err)
			}
		}
	}
}

// The cell's values of the modules' settings are the command line's: one that names a module or a setting the server does not
// have, gives a value the declaration does not take, or is not module.name=value, refuses the start before anything is opened;
// one the declaration takes starts the server.
func TestTheServerRefusesASettingOfAModuleItCannotTake(t *testing.T) {
	s := setupOn(t, testlib.DatabaseURL(t, moduleSources(t)...))
	for _, bad := range []string{"billing.max=1", "ping.nothing=1", "ping.max_message=0", "ping.max_message=201", "ping.max_message=ten"} {
		if _, err := startWith(t, s, "-check", "-setting", bad); !errors.Is(err, module.ErrSetting) {
			t.Errorf("-setting %s: %v", bad, err)
		}
	}
	for _, bad := range [][]string{{"-setting", "max_message"}, {"-setting", "ping.max_message=1", "-setting", "ping.max_message=2"}} {
		if _, err := configure(append(append([]string{}, s.args...), bad...)); !errors.Is(err, errUsage) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if _, err := startWith(t, s, "-check", "-setting", "ping.max_message=50"); err != nil {
		t.Errorf("a value the declaration takes: %v", err)
	}
}
