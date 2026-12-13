package sandbox

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// A file system that counts no entries (as btrfs, or a tmpfs mounted with nr_inodes=0) reads as having all it could.
func TestFreeInodesReadsTheFileSystem(t *testing.T) {
	if n, err := freeInodes(t.TempDir()); err != nil || n == 0 {
		t.Fatalf("free entries of a temporary directory: %d %v", n, err)
	}
	if _, err := freeInodes(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Fatal("a directory that is not there was read")
	}
}

// The watch reads every period of its pacer, ends the sandbox through over, returns over's error, and ends with its
// context without an error of its own.
func TestTheInodeWatchRunsEveryPeriod(t *testing.T) {
	for name, overErr := range map[string]error{"over succeeds": nil, "over fails": errors.New("no kill")} {
		t.Run(name, func(t *testing.T) {
			free := uint64(100)
			w, err := newInodeWatch([]string{"/a"}, 10, func(string) (uint64, error) { return free, nil })
			if err != nil {
				t.Fatal(err)
			}
			free = 50
			called := make(chan struct{})
			p := wait.NewFakePacer()
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan error, 1)
			go func() {
				done <- w.run(ctx, p, func() error { close(called); return overErr })
			}()
			for p.Beats() == 0 {
				runtime.Gosched()
			}
			p.Advance(InodePeriod)
			<-called
			cancel()
			if err := <-done; !errors.Is(err, overErr) || overErr == nil && err != nil {
				t.Fatalf("got %v, want %v", err, overErr)
			}
			if !w.broke() {
				t.Fatal("the watch did not record the breach")
			}
		})
	}
}

func TestWatchInodesStartsOnlyWithALimitAndAPlaceToWrite(t *testing.T) {
	dir := t.TempDir()
	writes := []Mount{{Source: dir, Target: "/out", Access: Writable}}
	none := func() error { return nil }
	for name, spec := range map[string]Spec{
		"no limit":         {Mounts: writes},
		"nowhere to write": {Limits: Limits{Inodes: 10}},
	} {
		w, stop, err := watchInodes(t.Context(), spec, none)
		if err != nil || w != nil || stop() != nil {
			t.Errorf("%s: a watch %v, %v", name, w, err)
		}
	}
	w, stop, err := watchInodes(t.Context(), Spec{Mounts: writes, Limits: Limits{Inodes: 10}}, none)
	if err != nil || w == nil {
		t.Fatalf("no watch: %v", err)
	}
	if err = stop(); err != nil {
		t.Fatal(err)
	}
	gone := []Mount{{Source: filepath.Join(dir, "none"), Target: "/out", Access: Writable}}
	if _, _, err = watchInodes(t.Context(), Spec{Mounts: gone, Limits: Limits{Inodes: 10}}, none); !errors.Is(err, ErrNoInodes) {
		t.Fatalf("a file system that cannot be read: %v", err)
	}
}
