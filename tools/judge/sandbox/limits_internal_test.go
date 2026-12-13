package sandbox

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// A directory stands in for a cgroup: the kernel's files are plain files here.
func fakeCgroup(t *testing.T, files map[string]string) string {
	t.Helper()
	return testlib.WriteTree(t, files)
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	text, err := readIn(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// A delegated directory must offer the memory and pids controllers; they are enabled for its children unless they
// are already, and a directory that still holds processes cannot enable them.
func TestADelegatedCgroupOffersTheControllers(t *testing.T) {
	if _, err := Delegated(""); !errors.Is(err, ErrNoCgroup) {
		t.Fatalf("no directory: %v", err)
	}
	if _, err := Delegated(filepath.Join(t.TempDir(), "none")); !errors.Is(err, ErrNoCgroup) {
		t.Fatalf("a directory that is not there: %v", err)
	}
	lacking := fakeCgroup(t, map[string]string{"cgroup.controllers": "cpu io memory\n", "cgroup.subtree_control": ""})
	if _, err := Delegated(lacking); !errors.Is(err, ErrNoCgroup) {
		t.Fatalf("no pids controller: %v", err)
	}
	off := fakeCgroup(t, map[string]string{"cgroup.controllers": "cpu memory pids\n", "cgroup.subtree_control": "cpu\n"})
	c, err := Delegated(off)
	if err != nil || c.Parent != off || read(t, off, "cgroup.subtree_control") != "+memory +pids" {
		t.Fatalf("enable: %+v %v %q", c, err, read(t, off, "cgroup.subtree_control"))
	}
	on := fakeCgroup(t, map[string]string{"cgroup.controllers": "memory pids\n", "cgroup.subtree_control": "memory pids\n"})
	if c, err = Delegated(on); err != nil || c.Parent != on {
		t.Fatalf("already enabled: %+v %v", c, err)
	}
	if err := moveSelf(filepath.Join(t.TempDir(), "none")); !errors.Is(err, ErrNoCgroup) {
		t.Fatalf("moving into a cgroup that is not there: %v", err)
	}
}

// A sandbox's cgroup gets the limits, a memory breach that kills the whole group, and no swap where there is swap.
func TestHoldSetsTheLimits(t *testing.T) {
	parent := t.TempDir()
	h, err := Cgroups{Parent: parent}.Hold(Limits{Memory: 1 << 30, Processes: 512, Disk: 1})
	if err != nil {
		t.Fatal(err)
	}
	dir := h.Cgroup()
	if filepath.Dir(dir) != parent || !strings.HasPrefix(filepath.Base(dir), "sandbox-") {
		t.Fatalf("the cgroup %s", dir)
	}
	for name, want := range map[string]string{"memory.max": "1073741824", "pids.max": "512", "memory.oom.group": "1"} {
		if got := read(t, dir, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if err = h.Kill(); err != nil || read(t, dir, "cgroup.kill") != "1" {
		t.Fatalf("kill: %v", err)
	}
	if _, err = (Cgroups{Parent: filepath.Join(parent, "none")}).Hold(Limits{}); !errors.Is(err, ErrNoCgroup) {
		t.Fatalf("a parent that is not there: %v", err)
	}
}

// The kernel's counters say which limit was broken: a memory kill, or a refused fork.
func TestTheBreachIsReadFromTheCounters(t *testing.T) {
	cases := map[string]struct{ memory, pids, want string }{
		"none":              {"low 0\nhigh 0\nmax 3\noom 0\noom_kill 0\n", "max 0\n", ""},
		"memory":            {"max 9\noom 1\noom_kill 1\n", "max 0\n", BreachMemory},
		"memory, the group": {"oom_group_kill 1\n", "max 0\n", BreachMemory},
		"processes":         {"oom_kill 0\n", "max 4\n", BreachProcesses},
	}
	for name, c := range cases {
		g := &cgroup{dir: fakeCgroup(t, map[string]string{"memory.events": c.memory, "pids.events": c.pids})}
		if got, err := g.Breach(); err != nil || got != c.want {
			t.Errorf("%s: %q %v, want %q", name, got, err, c.want)
		}
	}
	if _, err := (&cgroup{dir: t.TempDir()}).Breach(); err == nil {
		t.Error("a cgroup with no counters gave a breach")
	}
}

// The wait for an empty cgroup ends at once when it is empty, and when the kernel says it became so.
func TestTheWaitForAnEmptyCgroup(t *testing.T) {
	empty := fakeCgroup(t, map[string]string{"cgroup.events": "populated 0\nfrozen 0\n"})
	if err := untilEmpty(empty); err != nil {
		t.Fatal(err)
	}
	// The first reading finds processes, and the cgroup empties just after it (the kernel writes the file): the wait
	// ends on the kernel's event, in this order every time.
	busy := fakeCgroup(t, map[string]string{"cgroup.events": "populated 1\nfrozen 0\n"})
	reads := 0
	read := func() (string, error) {
		reads++
		state, err := readIn(busy, "cgroup.events")
		if reads == 1 && err == nil {
			err = writeIn(busy, "cgroup.events", "populated 0\nfrozen 0\n")
		}
		return state, err
	}
	if err := waitEmpty(busy, read); err != nil || reads != 2 {
		t.Fatalf("%v after %d readings, want the end of the wait on the second", err, reads)
	}
	if err := untilEmpty(t.TempDir()); err == nil {
		t.Fatal("a directory with no events file was taken for an empty cgroup")
	}
	if err := (&cgroup{dir: filepath.Join(t.TempDir(), "none")}).Release(t.Context()); err == nil {
		t.Fatal("a cgroup that is not there was released")
	}
}

// The watch measures what was written under the directories each period, and calls over once when it passes the
// limit.
func TestTheDiskWatch(t *testing.T) {
	dir := testlib.WriteTree(t, map[string]string{"a": strings.Repeat("x", 600), "sub/b": strings.Repeat("y", 300)})
	if n, err := writtenBytes([]string{dir}); err != nil || n != 900 {
		t.Fatalf("%d %v", n, err)
	}
	if _, err := writtenBytes([]string{filepath.Join(dir, "none")}); err == nil {
		t.Fatal("a directory that is not there was measured")
	}
	var w diskWatch
	calls := 0
	for _, limit := range []int64{1000, 900, 800, 800} {
		w.check([]string{dir}, limit, func() error { calls++; return nil })
		if over := limit < 900; w.broke() != over {
			t.Errorf("limit %d: broke %v", limit, w.broke())
		}
	}
	if calls != 1 {
		t.Errorf("over was called %d times, want once", calls)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := w.run(ctx, wait.NewFakePacer(), []string{dir}, 1, func() error { return nil }); err != nil {
		t.Errorf("a watch whose context ended: %v", err)
	}
}
