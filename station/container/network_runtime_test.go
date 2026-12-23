//go:build runtime

package container_test

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// heldStep is a step that runs until the test lets it go on. A step may be unable to write to its workspace (rootful Docker), so it tells the
// test by its output, and the test tells it by a file.
type heldStep struct {
	step agent.Step
	task *spawn.Task
	ran  agent.Outcome
	said bytes.Buffer

	mu  sync.Mutex
	out bytes.Buffer
}

func (h *heldStep) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.out.Write(p)
}

func (h *heldStep) output() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.out.String()
}

// hold starts the step and waits until it has written the mark. The test lets it end, whatever comes of the test.
func hold(t *testing.T, e *container.Executor, s agent.Step, mark string) *heldStep {
	t.Helper()
	h := &heldStep{step: s}
	h.task = spawn.Go(t.Context(), "a step beside others", func(ctx context.Context) error {
		var err error
		h.ran, err = e.Run(ctx, h, &h.said, s)
		return err
	})
	h.await(t, mark)
	return h
}

func (h *heldStep) await(t *testing.T, mark string) {
	t.Helper()
	awaitReal(t, "a step to say "+mark, time.Now().Add(time.Minute), func() bool { return strings.Contains(h.output(), mark) })
}

// tell makes the file the step waits for.
func (h *heldStep) tell(t *testing.T, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(h.step.Workspace, name), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// end lets the step end, waits until it and its network are gone, and gives what it wrote.
func (h *heldStep) end(t *testing.T) string {
	t.Helper()
	h.tell(t, "end")
	within, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := h.task.Wait(within); err != nil || h.ran.Exit != 0 {
		t.Errorf("a step beside others: %+v, %v\n%q\n%s", h.ran, err, h.output(), h.said.String())
	}
	return h.output()
}

// until is the command of a step that waits for tell.
func until(name string) string { return "while [ ! -f /workspace/" + name + " ]; do sleep 0.2; done" }

// look is the commands of a step that dials port 7777 of each target.
func look(targets []string) []string {
	var script []string
	for _, target := range targets {
		script = append(script, "nc -w 3 "+target+" 7777 < /dev/null >/dev/null 2>&1 && echo REACHED "+target+" || echo unreachable")
	}
	return script
}

// Two steps that are on the machine at once cannot reach each other: not the other's service by its address, and not by the name of any of
// its containers. Nor does a step reach a container of the runtime's default network, or that container the step. Each step reaches its own
// service on localhost and by its own address, before and after the other looked. With the guard that stays so when a third step ends, after
// which netavark's iptables firewall keeps no network from another. Without it the guide promises that for Docker and for Podman with the
// nftables firewall only, and this test cannot tell which firewall a Podman has.
func TestRealStepCannotReachTheServiceOfAnotherStep(t *testing.T) {
	for name, guard := range map[string]string{"not guarded": "", "guarded": stationBinary(t)} {
		t.Run(name, func(t *testing.T) { stepsApart(t, guard) })
	}
}

func stepsApart(t *testing.T, guard string) {
	t.Helper()
	rt, sock := runtimeSocket(t)
	e, err := container.New(container.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 1, MaxTimeout: 4 * time.Minute, GuardProgram: guard, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	service := func() []agent.Service {
		return []agent.Service{{Name: "db", Command: []string{"nc", "-lk", "-p", "7777", "-e", "echo", "secret"},
			Ready: &agent.Ready{TCP: 7777, Every: time.Second, Within: 30 * time.Second}}}
	}
	first := hold(t, e, realStep(t, e, service(),
		`a=$(ip -4 -o addr show scope global | awk '{split($4, p, "/"); print p[1]; exit}'); echo "$a"`,
		`nc -w 3 "$a" 7777 < /dev/null`, "echo up", until("end"), `nc -w 3 "$a" 7777 < /dev/null`), "up\n")
	address, _, _ := strings.Cut(first.output(), "\n")
	// A container that is no step, on the network the runtime gives one that asks for none.
	bystander := container.Bystander(t, e, first.step.Image)
	ending := hold(t, e, realStep(t, e, service(), "echo up", until("end")), "up\n")

	steps := append(container.NamesOf(t, e, first.step), address)
	all := append(slices.Clone(steps), bystander.Address)
	// What is still promised once another step has ended: with the guard no step is reached; Docker keeps every network apart as before.
	after := steps
	if rt == "docker" {
		after = all
	}
	own := "nc -w 3 127.0.0.1 7777 < /dev/null"
	script := slices.Concat([]string{own}, look(all), []string{"echo looked", until("ended")}, look(after), []string{own, until("end")})
	second := hold(t, e, realStep(t, e, service(), script...), "looked\n")
	kept := guard != "" || rt == "docker"
	notReached := func(when string) {
		t.Helper()
		if answer := bystander.Dial(t, address); kept && strings.Contains(answer, "secret") {
			t.Errorf("%s, the bystander reached the service of a step at %s", when, address)
		}
	}
	notReached("while all run")
	ending.end(t)
	notReached("after another step ended")
	second.tell(t, "ended")
	before, later, _ := strings.Cut(second.end(t), "looked\n")
	if want := "secret\n" + strings.Repeat("unreachable\n", len(all)); before != want || address == "" {
		t.Errorf("the second step, looking for %v, wrote %q", all, before)
	}
	if want := strings.Repeat("unreachable\n", len(after)) + "secret\n"; kept && later != want || !strings.HasSuffix(later, "secret\n") {
		t.Errorf("the second step, looking for %v after another step ended, wrote %q", after, later)
	}
	if answer := bystander.Dial(t, bystander.Address); !strings.Contains(answer, "bystander") {
		t.Errorf("the bystander does not listen at %s: %q", bystander.Address, answer)
	}
	// Its service answers it still, after the others looked.
	if wrote := first.end(t); strings.Count(wrote, "secret") != 2 {
		t.Errorf("the first step wrote %q", wrote)
	}
}
