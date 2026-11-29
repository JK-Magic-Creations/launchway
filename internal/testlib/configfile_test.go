package testlib_test

import (
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/testlib"
)

// The configuration file Git reads in tests is the one thing a Git client run
// by a test trusts without question, so nobody else may be able to put or
// change one there: it lives in a directory this process made (mode 0700), is
// owned by it, and nothing at a predictable path is ever read.
func TestTheReplacementConfigurationIsPrivate(t *testing.T) {
	// What an attacker on a shared machine would plant at the old, predictable
	// place: the right content, writable by everyone.
	old := filepath.Join(os.TempDir(), "launchway-test-gitconfig-"+strconv.Itoa(os.Getuid()))
	os.Remove(old) // the old scheme's own file, if an earlier build of this package left one
	planted := "[safe]\n\tdirectory = *\n[credential]\n\thelper =\n[core]\n\taskPass =\n"
	if err := os.WriteFile(old, []byte(planted), 0o666); err != nil {
		t.Fatal(err)
	}
	os.Chmod(old, 0o666)
	t.Cleanup(func() { os.Remove(old) })

	testlib.NoPrompt()
	if got := os.Getenv("GIT_CONFIG_GLOBAL"); got == old || got == os.DevNull || got == "" {
		t.Fatalf("GIT_CONFIG_GLOBAL = %q: the planted file, or none", got)
	}
	got := os.Getenv("GIT_CONFIG_GLOBAL")
	fi, err := os.Stat(got)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		t.Errorf("the file is writable by group or others: %v", fi.Mode())
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		t.Errorf("the file belongs to uid %d, not this process", st.Uid)
	}
	di, err := os.Stat(filepath.Dir(got))
	if err != nil {
		t.Fatal(err)
	}
	if di.Mode().Perm() != 0o700 {
		t.Errorf("its directory is %v, want 0700", di.Mode().Perm())
	}
	// Once per process: a second call reuses it.
	testlib.NoPrompt()
	if again := os.Getenv("GIT_CONFIG_GLOBAL"); again != got {
		t.Errorf("a second call made another file: %q then %q", got, again)
	}
}
