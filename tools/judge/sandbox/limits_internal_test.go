package sandbox

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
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
	h, err := Cgroups{Parent: parent}.Hold(Limits{Memory: 1 << 30, Processes: 512})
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

// The watch of inodes ends the sandbox once, when what is used on its file systems since it started is past the limit,
// and a reading that fails counts as past it.
func TestTheInodeWatch(t *testing.T) {
	free := map[string]uint64{"/a": 100, "/b": 50}
	var fail bool
	read := func(dir string) (uint64, error) {
		if fail {
			return 0, errors.New("no reading")
		}
		return free[dir], nil
	}
	w, err := newInodeWatch([]string{"/a", "/b"}, 40, read)
	if err != nil {
		t.Fatal(err)
	}
	kills := 0
	over := func() error { kills++; return nil }
	free["/a"] = 70 // 30 used
	w.check(over)
	if w.broke() || kills != 0 {
		t.Fatal("ended within its limit")
	}
	free["/b"] = 5 // 45 used on /b
	w.check(over)
	w.check(over)
	if !w.broke() || kills != 1 {
		t.Fatalf("past the limit: broke %v, kills %d", w.broke(), kills)
	}
	w2, err := newInodeWatch([]string{"/a"}, 40, read)
	if err != nil {
		t.Fatal(err)
	}
	fail = true
	w2.check(over)
	if !w2.broke() {
		t.Fatal("a failed reading did not count as past the limit")
	}
	if _, err := newInodeWatch([]string{"/a"}, 40, read); !errors.Is(err, ErrNoInodes) {
		t.Fatalf("a first reading that failed: %v", err)
	}
	fail = false
	if _, err := newInodeWatch([]string{"/b"}, 40, read); !errors.Is(err, ErrNoInodes) {
		t.Fatalf("fewer free inodes than the limit: %v", err)
	}
}
