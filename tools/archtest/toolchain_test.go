package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

var goLine = regexp.MustCompile(`(?m)^go (\S+)$`)

// toolchainFindings compares the toolchain that runs (what runtime.Version reports) with the release go.mod names.
// Every gate must run with exactly that release, whatever Go the host has.
func toolchainFindings(goMod, running string) []string {
	m := goLine.FindStringSubmatch(goMod)
	if m == nil {
		return []string{"go.mod has no go line"}
	}
	if strings.Count(m[1], ".") != 2 {
		return []string{"go.mod names go " + m[1] + ", not an exact release (go X.Y.Z)"}
	}
	if running != "go"+m[1] {
		return []string{"the tests run with " + running + " but go.mod names go" + m[1] + ": the gates must run with the toolchain go.mod names (GOTOOLCHAIN)"}
	}
	return nil
}

var imageGo = regexp.MustCompile(`(?m)^ARG GO_IMAGE=\S*/golang:(\S+?)@sha256:[0-9a-f]{64}$`)

// baseImageFindings checks the step image's base: the Go image at exactly go.mod's release, pinned by digest.
func baseImageFindings(goMod, containerfile string) []string {
	m := goLine.FindStringSubmatch(goMod)
	if m == nil {
		return []string{"go.mod has no go line"}
	}
	b := imageGo.FindStringSubmatch(containerfile)
	if b == nil {
		return []string{"the step image's ARG GO_IMAGE is not a golang image pinned by digest"}
	}
	if b[1] != m[1] {
		return []string{"the step image is built on golang " + b[1] + " but go.mod names go " + m[1]}
	}
	return nil
}

func TestStepImageIsBuiltOnTheToolchainGoModNames(t *testing.T) {
	root := testlib.Root(t)
	mod, err := os.ReadFile(filepath.Clean(filepath.Join(root, "go.mod")))
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(filepath.Clean(filepath.Join(root, "deploy", "images", "kernel-ci", "Containerfile")))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range baseImageFindings(string(mod), string(file)) {
		t.Error(f)
	}
}

func TestStepImageFindingsRefuseADriftedBase(t *testing.T) {
	const digest = "@sha256:5f1b98fa02fe396ebce2a0227a0e08309e11792915b9dd2e1f71053d7e7e6666"
	for name, c := range map[string]struct{ file, want string }{
		"another release":  {"ARG GO_IMAGE=docker.io/library/golang:1.27.5" + digest + "\n", "go.mod names go 1.27.4"},
		"no digest":        {"ARG GO_IMAGE=docker.io/library/golang:1.27.4\n", "not a golang image pinned by digest"},
		"not golang":       {"ARG GO_IMAGE=docker.io/library/alpine:1.27.4" + digest + "\n", "not a golang image pinned by digest"},
		"the same release": {"ARG GO_IMAGE=docker.io/library/golang:1.27.4" + digest + "\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := strings.Join(baseImageFindings("module x\n\ngo 1.27.4\n", c.file), "\n")
			if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
				t.Fatalf("want %q, got %q", c.want, got)
			}
		})
	}
}

func TestToolchainIsTheOneGoModNames(t *testing.T) {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(testlib.Root(t), "go.mod")))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range toolchainFindings(string(data), runtime.Version()) {
		t.Error(f)
	}
}

func TestToolchainFindingsRefuseAMismatch(t *testing.T) {
	for name, c := range map[string]struct{ mod, running, want string }{
		"a newer host":        {"module x\n\ngo 1.27.4\n", "go1.27.5", "must run with the toolchain go.mod names"},
		"an older host":       {"module x\n\ngo 1.27.4\n", "go1.26.0", "must run with the toolchain go.mod names"},
		"no go line":          {"module x\n", "go1.27.4", "no go line"},
		"a release family":    {"module x\n\ngo 1.27\n", "go1.27.4", "not an exact release"},
		"the exact toolchain": {"module x\n\ngo 1.27.4\n", "go1.27.4", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := strings.Join(toolchainFindings(c.mod, c.running), "\n")
			if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
				t.Fatalf("want %q, got %q", c.want, got)
			}
		})
	}
}
