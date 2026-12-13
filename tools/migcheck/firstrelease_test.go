package migcheck

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// errReleaseLine is a line of RELEASES that is not "<version> kernel-baseline=<n>".
var errReleaseLine = errors.New("migcheck: a line of RELEASES is not \"<version> kernel-baseline=<n>\"")

// firstRelease reads the releases file: the kernel's baseline the first release recorded, and whether there is one.
func firstRelease(text string) (baseline int32, released bool, err error) {
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return 0, false, errReleaseLine
		}
		n, ok := strings.CutPrefix(fields[1], "kernel-baseline=")
		if !ok {
			return 0, false, errReleaseLine
		}
		v, perr := strconv.ParseInt(n, 10, 32)
		if perr != nil || v < 1 {
			return 0, false, errReleaseLine
		}
		return int32(v), true, nil
	}
	return 0, false, sc.Err()
}

// frozen says why a baseline breaks the releases file: once a release is recorded, the baseline is the one it recorded.
func frozen(baseline int32, releases string) error {
	recorded, released, err := firstRelease(releases)
	if err != nil || !released || recorded == baseline {
		return err
	}
	return errBaselineMoved
}

// errBaselineMoved is a baseline that is not the one the first release recorded.
var errBaselineMoved = errors.New("migcheck: the kernel's baseline moved after the first release")

// The baseline names a file the kernel has: a baseline above the kernel's last file would excuse a file not yet written.
func TestTheBaselineIsAtOrBelowTheKernelsLastFile(t *testing.T) {
	files, err := data.Load(data.KernelSource())
	if err != nil {
		t.Fatal(err)
	}
	if last := files[len(files)-1].Version; kernelBaseline > last {
		t.Errorf("the kernel's baseline is %d, above its last file %d", kernelBaseline, last)
	}
}

// Once RELEASES records a release, the baseline is the one the first release recorded, and never moves again.
func TestTheBaselineStopsAtTheFirstRelease(t *testing.T) {
	text, err := os.ReadFile(filepath.Join(testlib.Root(t), "RELEASES"))
	if err != nil {
		t.Fatal(err)
	}
	if err = frozen(kernelBaseline, string(text)); err != nil {
		t.Error(err)
	}
	// The rule bites: a release that recorded another baseline refuses this one, and a line of another form is refused.
	head := "# releases\n"
	for _, c := range []struct {
		name, text string
		want       error
	}{
		{"no release yet", head, nil},
		{"the first release recorded this baseline", head + "v1.0.0 kernel-baseline=" + strconv.Itoa(int(kernelBaseline)) + "\nv1.1.0 kernel-baseline=99\n", nil},
		{"the first release recorded another", head + "v1.0.0 kernel-baseline=" + strconv.Itoa(int(kernelBaseline)-1) + "\n", errBaselineMoved},
		{"a line of another form", head + "v1.0.0\n", errReleaseLine},
		{"a baseline that is no number", head + "v1.0.0 kernel-baseline=x\n", errReleaseLine},
	} {
		if got := frozen(kernelBaseline, c.text); !errors.Is(got, c.want) || (got == nil) != (c.want == nil) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
