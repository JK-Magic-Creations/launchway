package agent

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// A Station that is up and asks for no work looks from outside like one with nothing to do. So the loop stamps the time whenever it asks and
// whenever it is answered, and a watch ends the program when the stamps stop: whatever supervises the Station starts it again. Now and then one
// line in the log says how often it asked and what runs, so that silence always means something.

// ErrStalled is what Run returns when the loop that claims work was stuck.
var ErrStalled = errors.New("agent: the loop that claims work is stuck")

const (
	// defaultStall is well above the longest a healthy loop is away: a claim that waits for work, a call that times out and a back-off.
	defaultStall = 5 * time.Minute
	watchBeat    = 30 * time.Second
	// sayEvery is how many beats of the watch lie between two lines that say how the Station does.
	sayEvery = 20
	// stackBytes is the most of the stacks of a stuck program that is logged.
	stackBytes = 1 << 20
)

// phase is what the loop did last.
type phase int

const (
	starts phase = iota // what an earlier run left is dealt with; the server may be away for as long as it likes
	asksForWork
	hasAnswer
	waitsForSlot
)

// pulse is when the loop last did something, and what.
type pulse struct {
	mu    sync.Mutex
	last  time.Time
	phase phase
	asked int
}

func (p *pulse) beat(now time.Time, ph phase) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.last, p.phase = now, ph
	if ph == asksForWork {
		p.asked++
	}
}

func (p *pulse) read() (time.Time, phase, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.last, p.phase, p.asked
}

func (r *run) now() time.Time { return r.a.cfg.Clock.Now() }

// alive is the loop's word that it is still busy with the answer to its last claim.
func (r *run) alive() { r.pulse.beat(r.now(), hasAnswer) }

// watched runs the loop and ends the wait for it with ErrStalled when it is stuck. A loop that is stuck cannot be ended: it is left behind, and the
// program ends. The end of the program does not end the wait: the loop hears of it and returns by itself.
func (r *run) watched(root context.Context, loop func() error) error {
	ctx, cancel := context.WithCancel(root)
	defer cancel()
	over, stuck := make(chan struct{}), make(chan string, 1)
	err := fmt.Errorf("%w: it panicked", ErrStalled) // unless it returns; written before over is closed and read after it
	task := spawn.Go(root, "claim work", func(context.Context) error {
		defer close(over)
		err = loop()
		return err
	})
	watch := spawn.Go(ctx, "watch the loop that claims work", r.watch(stuck))
	select {
	case <-over:
	case why := <-stuck:
		return fmt.Errorf("%w: %s", ErrStalled, why)
	}
	cancel()
	if werr := watch.Wait(root); werr != nil && !errors.Is(werr, context.Canceled) {
		r.a.cfg.Log.Warn("the watch of the loop ended with an error", "error", werr)
	}
	if errors.Is(err, ErrStalled) {
		r.a.cfg.Log.Error("the loop that claims work panicked", "error", task.Wait(root))
	}
	return err
}

// watch looks at the loop on every beat, and says once in stuck why it is judged stuck.
func (r *run) watch(stuck chan<- string) func(context.Context) error {
	beats, isSaid := 0, false
	return func(ctx context.Context) error {
		return wait.EveryOn(ctx, r.a.cfg.Pacer, watchBeat, func(context.Context) {
			if why := r.stuck(); why != "" && !isSaid {
				isSaid = true
				buf := make([]byte, stackBytes)
				r.a.cfg.Log.Error("this Station is stuck and ends, to be started again", "reason", why, "stacks", string(buf[:runtime.Stack(buf, true)]))
				stuck <- why
				return
			}
			if beats++; beats%sayEvery == 0 {
				r.say()
			}
		})
	}
}

// stuck says why the loop is judged stuck, or nothing. A loop that waits for a slot is stuck only when work that was lost long ago holds every one:
// beside a single one that still works, the end of the program would end that work too.
func (r *run) stuck() string {
	last, ph, _ := r.pulse.read()
	age := r.now().Sub(last)
	if ph == starts || age <= r.a.cfg.StallAfter {
		return ""
	}
	if ph != waitsForSlot {
		return fmt.Sprintf("it has not asked the server for work for %s", age.Round(time.Second))
	}
	over := r.overdue()
	if len(over) < cap(r.sem) {
		return ""
	}
	return fmt.Sprintf("every slot is taken, and the work of these lost items does not end: %s", strings.Join(over, ", "))
}

// overdue lists the items that were lost longer ago than the loop may be silent and whose handler has not returned.
func (r *run) overdue() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for id, l := range r.tasks {
		if at := l.lostAt.Load(); at != 0 && !l.hasEnded.Load() && r.now().Sub(time.Unix(0, at)) > r.a.cfg.StallAfter {
			out = append(out, id.String())
		}
	}
	return out
}

// say writes how the Station does.
func (r *run) say() {
	last, _, asked := r.pulse.read()
	r.mu.Lock()
	running := len(r.tasks)
	r.mu.Unlock()
	r.a.cfg.Log.Info("this Station is at work", "asked_for_work", asked, "last_heard_ago", r.now().Sub(last).Round(time.Second).String(), "running", running)
	if over := r.overdue(); len(over) > 0 {
		r.a.cfg.Log.Warn("the work of lost items does not end and keeps its slots; the Station starts again once every slot is taken so", "items", strings.Join(over, ", "))
	}
}
