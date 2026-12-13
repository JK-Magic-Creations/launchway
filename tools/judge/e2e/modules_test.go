package e2e_test

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/database"
)

// proxyWithDep is a module proxy, as files, that holds example.invalid/dep v1.0.0.
func proxyWithDep(t *testing.T) string {
	t.Helper()
	proxy := t.TempDir()
	gomod := "module example.invalid/dep\n\ngo " + goLine(t) + "\n"
	archive := new(bytes.Buffer)
	zw := zip.NewWriter(archive)
	for name, body := range map[string]string{"go.mod": gomod, "dep.go": "package dep\n"} {
		w, err := zw.Create("example.invalid/dep@v1.0.0/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(proxy, "example.invalid", "dep", "@v"), map[string]string{
		"v1.0.0.zip": archive.String(), "v1.0.0.mod": gomod, "list": "v1.0.0\n",
		"v1.0.0.info": `{"Version":"v1.0.0","Time":"2024-01-01T00:00:00Z"}`,
	})
	return proxy
}

// sumsFor is go.sum for a module that requires the proxy's dep, computed with the go command of the machine.
func sumsFor(t *testing.T, proxy, gomod string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, map[string]string{"go.mod": gomod, "app.go": "package app\n\nimport _ \"example.invalid/dep\"\n"})
	env := append(testlib.Env(testlib.Root(t)), "GOPROXY=file://"+proxy, "GOSUMDB=off", "GOMODCACHE="+t.TempDir(), "GOFLAGS=-modcacherw")
	res, err := proc.Run(t.Context(), proc.Command{Program: "go", Args: []string{"mod", "download", "all"}, Dir: dir, Env: env, Timeout: proc.MaxTimeout})
	if err != nil {
		t.Fatalf("go mod download: %v\n%s", err, res.Stderr)
	}
	res, err = proc.Run(t.Context(), proc.Command{Program: "go", Args: []string{"mod", "tidy"}, Dir: dir, Env: env, Timeout: proc.MaxTimeout})
	if err != nil {
		t.Fatalf("go mod tidy: %v\n%s", err, res.Stderr)
	}
	return readIn(t, dir, "go.sum")
}

// manifest lists every file under dir with its content, to compare a directory before and after.
func manifest(t *testing.T, dir string) string {
	t.Helper()
	var lines []string
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, readErr := root.ReadFile(p)
		lines = append(lines, p+" "+string(data))
		return readErr
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

// The module cache of a run is the run's own, filled from go.mod and go.sum of the change, and verified after every
// gate against go.mod and go.sum read from Git, not from the run's tree. What a gate edits in it stops the run, and
// nothing of it reaches the proxy the judge filled it from.
func TestJudgeModuleCache(t *testing.T) {
	j := build(t)
	proxy := proxyWithDep(t)
	gomod := "module example.invalid/f\n\ngo " + goLine(t) + "\n\nrequire example.invalid/dep v1.0.0\n"
	sums := sumsFor(t, proxy, gomod)
	edit := "chmod -R u+w \"$GOMODCACHE\" 2>/dev/null\necho 'package dep // edited' > \"$GOMODCACHE/example.invalid/dep@v1.0.0/dep.go\"\n"
	cases := []struct {
		name, check string
		code        int
		want        string
	}{
		{"untouched", "go list -m all\n", 0, "| example.invalid/dep v1.0.0"},
		{"an edited module", edit, 1, "the module cache no longer verifies against go.sum after gate first ran"},
		{"an edited module and a go.sum to match", edit + "printf 'example.invalid/dep v1.0.0 h1:forged=\\n' > go.sum 2>/dev/null\n" +
			"printf 'example.invalid/dep v1.0.0 h1:forged=\\n' > \"$TMPDIR/go.sum\"\nexport GOFLAGS=-modfile=\"$TMPDIR/go.mod\"\n",
			1, "the module cache no longer verifies against go.sum after gate first ran"},
	}
	before := manifest(t, proxy)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			repo := lite(t, map[string]*string{"go.mod": text(gomod), "go.sum": text(sums), "app.go": text("package app\n\nimport _ \"example.invalid/dep\"\n")})
			change(t, repo, map[string]string{"app-check.sh": c.check})
			r := j.run(t, repo, nil, "-proxy", proxy)
			check(t, scenario{code: c.code, wants: []string{c.want}}, r)
		})
	}
	t.Cleanup(func() {
		if manifest(t, proxy) != before {
			t.Error("a judged run changed the proxy the judge filled its cache from")
		}
	})
}

// Every run of gates that needs a database server gets its own, started by the judge with a password it made; the
// verdict run and the change's own run never share one. Where the machine cannot start one, or its files or programs
// are not the pinned image's, the judge fails closed.
func TestJudgeDatabase(t *testing.T) {
	j := build(t)
	root := postgresRoot(t)
	pinText := pins(t)
	repo := lite(t, map[string]*string{"scripts/ci/test-postgres.sh": text("echo a laptop's server\n"), database.PinFile: &pinText})
	change(t, repo, map[string]string{"docs/note.md": "x\n", "app-check.sh": "echo \"DB=$LAUNCHWAY_TEST_POSTGRES\"\n"})
	for name, c := range map[string]struct {
		flags []string
		want  string
	}{
		"no server":       {nil, "give their directory with -postgres"},
		"another release": {[]string{"-postgres", root}, "not those of the pinned image"},
	} {
		other := lite(t, map[string]*string{"scripts/ci/test-postgres.sh": text("x\n"), database.PinFile: text(strings.Replace(pinText, pinned(t).Release+" ", "16.0 ", 1))})
		if name == "no server" {
			other = repo
		}
		change(t, other, map[string]string{"docs/other.md": "x\n"})
		check(t, scenario{code: 1, wants: []string{c.want}}, j.run(t, other, nil, c.flags...))
	}
	r := j.run(t, repo, nil, "-postgres", root)
	check(t, scenario{code: 3, wants: []string{"| docs/note.md"}}, r)
	urls := regexp.MustCompile(`\| DB=postgres://judge:([0-9a-f]{64})@/postgres\?host=%2Fjudge%2Fdb&sslmode=disable`).FindAllStringSubmatch(r.output, -1)
	// the check of the change runs in the first gate of each of the two runs
	if len(urls) != 2 {
		t.Fatalf("%d database addresses, want 2:\n%s", len(urls), r.output)
	}
	if urls[0][1] == urls[1][1] {
		t.Errorf("the verdict run and the change's own run share a password: %v", urls)
	}
}
