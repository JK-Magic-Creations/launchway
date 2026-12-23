package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	station "github.com/jk-magic-creations/launchway-kernel/station/git"
)

// The image definitions under deploy/images and the files under deploy: what is built, from what, and that the paths they name exist.
// The chart's own checks are in chart_test.go.

// pinned is an image named by its digest.
func pinned() *regexp.Regexp {
	return regexp.MustCompile(`^[a-z0-9.-]+(:[0-9]+)?/[a-z0-9._/-]+(:[A-Za-z0-9._-]+)?@sha256:[0-9a-f]{64}$`)
}

func isTrue(b *bool) bool  { return b != nil && *b }
func isFalse(b *bool) bool { return b != nil && !*b }

func TestEveryImageIsBuiltFromBasesNamedByDigest(t *testing.T) {
	files, err := fs.Glob(os.DirFS(testlib.Root(t)), "deploy/images/*/Containerfile")
	if err != nil || len(files) == 0 {
		t.Fatalf("no image definitions: %v", err)
	}
	arg := regexp.MustCompile(`^ARG ([A-Z_]+)=(\S+)$`)
	from := regexp.MustCompile(`^FROM (\S+)(?: AS (\S+))?$`)
	for _, f := range files {
		text := repoFile(t, f)
		args, stages := map[string]string{}, map[string]bool{"scratch": true}
		lines := bufio.NewScanner(bytes.NewReader(text))
		for lines.Scan() {
			line := strings.TrimSpace(lines.Text())
			if m := arg.FindStringSubmatch(line); m != nil {
				args[m[1]] = m[2]
			}
			m := from.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			image := m[1]
			if strings.HasPrefix(image, "${") {
				image = args[strings.Trim(image, "${}")]
			}
			if !stages[image] && !pinned().MatchString(image) {
				t.Errorf("%s: %s is not named by digest", f, line)
			}
			stages[m[2]] = true
		}
	}
}

func TestTheServerImageRunsAsAUserThatIsNotRoot(t *testing.T) {
	text := string(repoFile(t, "deploy/images/server/Containerfile"))
	last := text[strings.LastIndex(text, "\nFROM "):]
	if !regexp.MustCompile(`\nUSER [1-9][0-9]*:[1-9][0-9]*\n`).MatchString(last) {
		t.Error("the last stage does not run as a numbered user that is not root")
	}
}

func TestTheStationImageRunsAsTheUserTheChartNamesOnAnEmptyBase(t *testing.T) {
	text := string(repoFile(t, "deploy/images/station/Containerfile"))
	last := text[strings.LastIndex(text, "\nFROM "):]
	if !strings.HasPrefix(last, "\nFROM scratch\n") {
		t.Error("the last stage is not an empty base")
	}
	if !strings.Contains(last, "\nUSER 10001:10001\n") {
		t.Error("the last stage does not run as 10001:10001, the user podSecurity of the Station chart names")
	}
	if !strings.Contains(last, "\nENTRYPOINT [\"/usr/local/bin/station\"]\n") {
		t.Error("the last stage does not hold the station program as its entry point")
	}
}

// The git of the Station image: every package of its closure is named at an exact version, and git is no older than the Station
// accepts (station/git.MinVersion). The build itself fails on a package apk would add that is not on the list.
// Git's submodule command is a shell script, which the Station runs for every checkout. The image holds a shell for it and nothing
// more: the links of busybox are exactly these, made by the definition. (That the scripts run is proved by a container run only: see
// the proof in the report of the change that added it; no test here starts a container.)
func TestTheStationImageLinksOnlyTheProgramsGitsScriptsNeed(t *testing.T) {
	text := string(repoFile(t, "deploy/images/station/Containerfile"))
	m := regexp.MustCompile(`(?m)^ARG APPLETS="([^"]+)"$`).FindStringSubmatch(text)
	if m == nil {
		t.Fatal("no ARG APPLETS in the Station image's definition")
	}
	got := strings.Fields(m[1])
	slices.Sort(got)
	if want := []string{"basename", "false", "sed", "sh", "uname"}; !slices.Equal(got, want) {
		t.Errorf("the links of busybox are %v: git's submodule scripts need sh, basename, sed and uname, and the Station sets GIT_ASKPASS=/bin/false; nothing else is linked", got)
	}
	if !strings.Contains(text, `ln -sf busybox "/rootfs/bin/$a"`) || !strings.Contains(text, "rm -f /rootfs/usr/bin/ssl_client") {
		t.Error("the definition does not make the links, or leaves ssl_client in the image")
	}
}

// git-lfs is among them: without it a checkout with `large_files: true` fails on the Station of this image.
func TestTheStationImagePinsGitAndEveryPackageItNeeds(t *testing.T) {
	text := string(repoFile(t, "deploy/images/station/Containerfile"))
	m := regexp.MustCompile(`(?m)^ARG PACKAGES="([^"]+)"$`).FindStringSubmatch(text)
	if m == nil {
		t.Fatal("no ARG PACKAGES in the Station image's definition")
	}
	pin := regexp.MustCompile(`^[a-z0-9][a-z0-9._+-]*=[0-9][A-Za-z0-9._+~-]*-r[0-9]+$`)
	have := map[string]string{}
	for _, p := range strings.Fields(m[1]) {
		if !pin.MatchString(p) {
			t.Errorf("%s is not a package at an exact version (name=version-rN)", p)
		}
		name, version, _ := strings.Cut(p, "=")
		have[name] = version
	}
	for _, name := range []string{"git", "git-lfs", "busybox", "musl", "ca-certificates-bundle", "libcurl", "libssl3", "libcrypto3", "zlib"} {
		if have[name] == "" {
			t.Errorf("%s is not in the closure the image pins", name)
		}
	}
	oldest := station.MinVersion()
	var got [3]int
	if _, err := fmt.Sscanf(have["git"], "%d.%d.%d-r", &got[0], &got[1], &got[2]); err != nil {
		t.Fatalf("the version of git %q: %v", have["git"], err)
	}
	if got[0] < oldest[0] || (got[0] == oldest[0] && (got[1] < oldest[1] || (got[1] == oldest[1] && got[2] < oldest[2]))) {
		t.Errorf("git %v is older than the %v the Station refuses to run below", got, oldest)
	}
}

func TestThePathsTheDeploymentFilesNameExist(t *testing.T) {
	root := testlib.Root(t)
	path := regexp.MustCompile(`\b(?:docs|deploy|web|cmd|kernel|scripts|api)/[A-Za-z0-9_./-]*[A-Za-z0-9_-]\.(?:md|yaml|json|go|sh|ts|sql)\b`)
	found := 0
	err := fs.WalkDir(os.DirFS(root), "deploy", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		for _, p := range path.FindAllString(string(repoFile(t, name)), -1) {
			found++
			if _, err := fs.Stat(os.DirFS(root), p); err != nil {
				t.Errorf("%s names %s, which does not exist", name, p)
			}
		}
		return nil
	})
	if err != nil || found == 0 {
		t.Fatalf("no paths read: %v", err)
	}
}

func TestTheServerImageIsBuiltFromTheCommittedTreeAlone(t *testing.T) {
	target := regexp.MustCompile(`(?m)^server-image:\n((?:\t.*\n)+)`).FindStringSubmatch(string(repoFile(t, "Makefile")))
	if target == nil {
		t.Fatal("the Makefile has no server-image target")
	}
	recipe := target[1]
	if !strings.Contains(recipe, "git archive --format=tar HEAD") || !strings.Contains(recipe, "deploy/images/server/Containerfile") ||
		strings.Contains(recipe, "Containerfile -t $(SERVER_IMAGE) .") || !strings.HasSuffix(strings.TrimSpace(recipe), "bin/server-image") {
		t.Errorf("the server image is not built from the export of HEAD:\n%s", recipe)
	}
	root := os.DirFS(testlib.Root(t))
	for _, src := range copiedPaths(string(repoFile(t, "deploy/images/server/Containerfile"))) {
		if strings.HasPrefix(src, "bin/") || strings.Contains(src, "node_modules") || src == "." {
			t.Errorf("the server image copies %s", src)
		}
		if _, err := fs.Stat(root, src); err != nil {
			t.Errorf("the server image copies %s, which does not exist", src)
		}
	}
}

// Every image this repository defines has a make target that builds it: one that only its file knows of is built by nobody.
func TestEveryImageHasAMakeTargetThatBuildsIt(t *testing.T) {
	files, err := fs.Glob(os.DirFS(testlib.Root(t)), "deploy/images/*/Containerfile")
	if err != nil || len(files) == 0 {
		t.Fatalf("no image definitions: %v", err)
	}
	makefile := string(repoFile(t, "Makefile"))
	for _, f := range files {
		// The backup image is built by the test that runs in it (scripts/backup/test.sh, make backup-test).
		if !strings.Contains(makefile, f) && !strings.Contains(string(repoFile(t, "scripts/backup/test.sh")), f) {
			t.Errorf("nothing builds %s", f)
		}
	}
}

// copiedPaths are the sources of an image definition's COPY lines that read the build context.
func copiedPaths(containerfile string) []string {
	var out []string
	for _, l := range strings.Split(containerfile, "\n") {
		fields := strings.Fields(l)
		if len(fields) >= 3 && fields[0] == "COPY" && !strings.HasPrefix(fields[1], "--from=") {
			out = append(out, fields[1:len(fields)-1]...)
		}
	}
	return out
}
