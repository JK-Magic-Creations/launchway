//go:build runtime

package container_test

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// firstLine collects a step's output and closes got at the end of the first line.
type firstLine struct {
	mu   sync.Mutex
	text bytes.Buffer
	got  chan struct{}
	once sync.Once
}

func (f *firstLine) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.text.Write(p)
	if strings.Contains(f.text.String(), "\n") {
		f.once.Do(func() { close(f.got) })
	}
	return n, err
}

func (f *firstLine) lines() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Split(f.text.String(), "\n")
}

// Two steps that are on the machine at once cannot reach each other: not the other's service by its address, and not by the name of any of
// its containers. Nor does a step reach a container of the runtime's default network, or that container the step. Each step reaches its own
// service on localhost, before and after the other looked. So it is with the guard and without it.
func TestRealStepCannotReachTheServiceOfAnotherStep(t *testing.T) {
	for name, guard := range map[string]string{"not guarded": "", "guarded": stationBinary(t)} {
		t.Run(name, func(t *testing.T) { stepsApart(t, guard) })
	}
}

func stepsApart(t *testing.T, guard string) {
	t.Helper()
	rt, sock := runtimeSocket(t)
	e, err := container.New(container.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 1, MaxTimeout: 2 * time.Minute, GuardProgram: guard, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	service := func() []agent.Service {
		return []agent.Service{{Name: "db", Command: []string{"nc", "-lk", "-p", "7777", "-e", "echo", "secret"},
			Ready: &agent.Ready{TCP: 7777, Every: time.Second, Within: 30 * time.Second}}}
	}
	first := realStep(t, e, service(),
		`a=$(ip -4 -o addr show scope global | awk '{split($4, p, "/"); print p[1]; exit}'); echo "$a"`,
		`nc -w 3 "$a" 7777 < /dev/null`,
		"while [ ! -f /workspace/release ]; do sleep 0.2; done",
		`nc -w 3 "$a" 7777 < /dev/null`)
	// A container that is no step, on the network the runtime gives one that asks for none.
	bystander := container.Bystander(t, e, first.Image)
	out := &firstLine{got: make(chan struct{})}
	var said bytes.Buffer
	var ran agent.Outcome
	task := spawn.Go(t.Context(), "the first step", func(ctx context.Context) error {
		var rerr error
		ran, rerr = e.Run(ctx, out, &said, first)
		return rerr
	})
	release := func() {
		if werr := os.WriteFile(filepath.Join(first.Workspace, "release"), nil, 0o600); werr != nil {
			t.Error(werr)
		}
		within, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		// Its service answers it still, after the others looked.
		if werr := task.Wait(within); werr != nil || ran.Exit != 0 || strings.Count(strings.Join(out.lines(), "\n"), "secret") != 2 {
			t.Errorf("the first step: %+v, %v\n%q\n%s", ran, werr, out.lines(), said.String())
		}
	}
	defer release()
	waited, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	select {
	case <-out.got:
	case <-waited.Done():
		t.Fatal("the first step said nothing")
	}
	address := out.lines()[0]
	targets := append(container.NamesOf(t, e, first), address, bystander.Address)
	script := []string{"nc -w 3 127.0.0.1 7777 < /dev/null"}
	for _, target := range targets {
		script = append(script, "nc -w 3 "+target+" 7777 < /dev/null >/dev/null 2>&1 && echo REACHED "+target+" || echo unreachable")
	}
	second := realStep(t, e, service(), script...)
	var stdout, stderr bytes.Buffer
	got, err := e.Run(t.Context(), &stdout, &stderr, second)
	if want := "secret\n" + strings.Repeat("unreachable\n", len(targets)); err != nil || got.Exit != 0 || stdout.String() != want || address == "" {
		t.Errorf("the second step, looking for %v: %+v, %v\nstdout %q\nstderr %q", targets, got, err, stdout.String(), stderr.String())
	}
	if answer := bystander.Dial(t, bystander.Address); !strings.Contains(answer, "bystander") {
		t.Errorf("the bystander does not listen at %s: %q", bystander.Address, answer)
	}
	if answer := bystander.Dial(t, address); strings.Contains(answer, "secret") {
		t.Errorf("the bystander reached the service of a step at %s", address)
	}
}
