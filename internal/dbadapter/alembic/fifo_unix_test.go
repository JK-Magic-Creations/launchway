//go:build unix

package alembic

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestResolveFileDoesNotHangOnAFIFO(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "v"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "v", "pipe.py"), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, _, err := ResolveFile(dir, "v/pipe.py"); done <- err }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ResolveFile blocked on a FIFO")
	}
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestAGrandchildIsKilledWhenTheCommandEnds(t *testing.T) {
	f := newFake(t, "linear")
	f.put("heads.sh", "sleep 60 >/dev/null 2>&1 &\necho $! > \"$FAKE_DIR/grandchild\"\n")
	if _, err := f.r.Run(t.Context(), "heads"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(f.dir, "grandchild"))
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if pid <= 1 {
		t.Fatalf("pid %q", b)
	}
	deadline := time.Now().Add(5 * time.Second)
	for alive(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if alive(pid) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Fatal("the grandchild outlived the command")
	}
}

func TestAGrandchildThatHoldsThePipesDoesNotHangRun(t *testing.T) {
	f := newFake(t, "linear")
	f.put("heads.sh", "sleep 60 &\n") // inherits stdout and stderr
	done := make(chan error, 1)
	go func() { _, err := f.r.Run(t.Context(), "heads"); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run hung on a grandchild that holds the pipes")
	}
}
