package testdb

// The walled template: the migrated template with the wall between Organizations built on it, by the owner role, so that an
// engine opened for several Organizations as the application role finds the wall whole and changes nothing (opening only
// checks it; docs/development/the-wall.md). NewWalled hands a test a clone of it.
//
// The template has the composite keys of the contracted tables. Its row-level security is off unless the test's package is
// in quality/rls-packages.json: a package whose statements are not yet all bound to an Organization would find nothing
// under the policies. The list only grows (once a package is on it, it stays), and a test that opens such a database says so
// in the engine's options (engine.Options.WallWithoutPolicies, which WallPolicies answers).

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
)

// WallPoliciesVar overrides the list of quality/rls-packages.json for the process: "on" puts the policies on every walled
// clone, "off" on none. It is for measuring what turning them on does to a package (the statements that forgot their
// Organization); a package is added to the list in a change of its own.
const WallPoliciesVar = "LAUNCHWAY_TEST_WALL_POLICIES"

// RLSPackagesFile is the list, relative to the module root.
const RLSPackagesFile = "quality/rls-packages.json"

var (
	wallMu   sync.Mutex
	wallKeys func(addr string) error // builds the wall's keys on a migrated database
	wallFull func(addr string) error // builds the keys and the row-level security
)

type walledTemplate struct {
	name string
	err  error
}

// UseWall registers the functions that build the wall on a migrated database: keys only, and keys with row-level security
// (the engine's BuildWallKeys and BuildWall; this package may not import the engine). Call it from TestMain beside
// UseTemplate, and call the function it returns when the tests are done. Only template mode uses them.
func UseWall(keys, full func(addr string) error) (done func()) {
	wallMu.Lock()
	defer wallMu.Unlock()
	wallKeys, wallFull = keys, full
	return func() {
		wallMu.Lock()
		defer wallMu.Unlock()
		wallKeys, wallFull = nil, nil
	}
}

// NewWalled returns the address of a database for one test that has the wall between Organizations built, reached as the
// application role, for a test that opens the engine for several Organizations.
//
// In template mode it is a clone of the walled template. On SQLite (no server named) it is New: the engine makes the keys
// composite at open there, as it always has, and SQLite has no row-level security. On a PostgreSQL server outside template
// mode it fails the test: the tests there connect as a superuser, which no policy binds, so an isolation test would pass
// without proving anything.
func NewWalled(t testing.TB) string {
	t.Helper()
	kind := "wall-keys"
	if WallPolicies() {
		kind = "wall-full"
	}
	return walledClone(t, kind)
}

// NewWalledFull is NewWalled with the row-level security on, whichever package the test is in: for the tests whose subject is
// the policies. It is a database of template mode only (on SQLite, which has no row-level security, it is New).
func NewWalledFull(t testing.TB) string {
	t.Helper()
	return walledClone(t, "wall-full")
}

func walledClone(t testing.TB, kind string) string {
	t.Helper()
	switch {
	case Template():
	case !Postgres():
		return New(t)
	default:
		t.Fatalf("testdb.NewWalled needs template mode (%s=template): the plain PostgreSQL tests connect as a superuser, which row-level security does not bind, so a test of the wall would pass without proving anything", ModeVar)
	}
	return cloneDB(t, true, kind)
}

// ExecAsSuperuser runs statements as the server's superuser in the database of addr (an address New or NewWalled gave), for
// the tests whose subject is who owns what (they take SerialiseRoles when they change a role). Template mode only.
func ExecAsSuperuser(t testing.TB, addr string, stmts ...string) {
	t.Helper()
	if !Template() {
		t.Skip("needs template mode: set " + ModeVar + "=template")
	}
	u, err := url.Parse(addr)
	if err != nil {
		t.Fatal(err)
	}
	if err := pgServer(t).ExecIn(strings.TrimPrefix(u.Path, "/"), stmts); err != nil {
		t.Fatal(err)
	}
}

// WallPolicies says whether the walled databases of this test process carry row-level security: WallPoliciesVar says, and
// otherwise the package being tested is on the list in quality/rls-packages.json. A test that opens a walled database passes
// !WallPolicies() as engine.Options.WallWithoutPolicies. On SQLite there are none.
func WallPolicies() bool {
	if !Template() {
		return false
	}
	switch os.Getenv(WallPoliciesVar) {
	case "on":
		return true
	case "off":
		return false
	}
	root, rel, err := moduleRoot()
	if err != nil {
		return false
	}
	pkgs, err := ReadRLSPackages(filepath.Join(root, RLSPackagesFile))
	if err != nil {
		return false
	}
	for _, p := range pkgs {
		if p == rel {
			return true
		}
	}
	return false
}

// moduleRoot finds the module's root from the working directory (the package's own, where go test runs) and the package's
// path under it.
func moduleRoot() (root, rel string, err error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			r, _ := filepath.Rel(d, dir)
			return d, filepath.ToSlash(r), nil
		}
		if filepath.Dir(d) == d {
			return "", "", fmt.Errorf("no go.mod above %s", dir)
		}
	}
}

// ReadRLSPackages reads the list of packages whose walled databases carry the row-level security, sorted.
func ReadRLSPackages(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f struct {
		Packages []string `json:"packages"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	sort.Strings(f.Packages)
	return f.Packages, nil
}

// walledName is the name of the walled template of one kind: the name of the migrated template (a hash of the sources that
// make the schema, which include the engine's BuildWall and the store's wall code) with the kind in it, so a change to
// the code that builds the wall makes a new template.
func (s *server) ensureWalled(baseKind, wall string, base func(addr string) error) (string, error) {
	wallMu.Lock()
	keys, full := wallKeys, wallFull
	wallMu.Unlock()
	if keys == nil || full == nil {
		return "", fmt.Errorf("this process registered no way to build the wall (testdb.UseWall)")
	}
	build := keys
	if wall == "wall-full" {
		build = full
	}
	key := baseKind + "|" + wall
	serverMu.Lock()
	if w, ok := s.walled[key]; ok {
		serverMu.Unlock()
		return w.name, w.err
	}
	serverMu.Unlock()
	name, err := s.makeTemplate(strings.TrimPrefix(baseKind+"|"+wall, "|"), func(addr string) error {
		if err := base(addr); err != nil {
			return err
		}
		return build(addr)
	})
	serverMu.Lock()
	if s.walled == nil {
		s.walled = map[string]walledTemplate{}
	}
	s.walled[key] = walledTemplate{name, err}
	serverMu.Unlock()
	return name, err
}

// SuperuserCount runs a query that returns one integer, as the server's superuser in the database of addr, which no policy
// binds: for a test that counts rows whatever the Organization (the application role sees only its own). It uses $1 for
// parameters. Template mode only.
func SuperuserCount(t testing.TB, addr, query string, args ...any) int {
	t.Helper()
	if !Template() {
		t.Skip("needs template mode: set " + ModeVar + "=template")
	}
	u, err := url.Parse(addr)
	if err != nil {
		t.Fatal(err)
	}
	n, err := pgServer(t).CountIn(strings.TrimPrefix(u.Path, "/"), query, args...)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
