package executor

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// warmContainer is what a Podman or Docker executor keeps for fast start.
type warmContainer struct {
	plan warmPlan
	set  *warmSet
	// run is how the engine is asked; tests replace it.
	run func(ctx context.Context, args ...string) (string, error)
	// busy is set while a round is pulling, so that rounds never overlap.
	busy sync.Mutex
}

// ConfigureWarm turns fast start on for this executor as o says; with nothing on it does nothing.
func (c *Container) ConfigureWarm(o WarmOptions) error {
	p, err := o.plan()
	if err != nil {
		return err
	}
	if !o.Images { // warm pods are for Kubernetes only
		return nil
	}
	c.warm = &warmContainer{plan: p, set: newWarmSet(p.MaxImages, p.MaxBytes)}
	c.warm.run = c.engine
	return nil
}

// engine runs the container engine and returns what it printed.
func (c *Container) engine(ctx context.Context, args ...string) (string, error) {
	out, err := execCommand(ctx, c.Bin, args...)
	return strings.TrimSpace(out), err
}

// WarmEvery implements Warmer.
func (c *Container) WarmEvery() time.Duration {
	if c.warm == nil {
		return 0
	}
	return c.warm.plan.Every
}

// WantsImageList implements Warmer.
func (c *Container) WantsImageList() (bool, int) {
	if c.warm == nil {
		return false, 0
	}
	return true, c.warm.plan.MaxImages
}

// touchWarm says that a step uses the image, so that it is the last warmed image to be let go.
func (c *Container) touchWarm(images ...string) {
	if c.warm == nil {
		return
	}
	for _, ref := range images {
		c.warm.set.touch(ref)
	}
}

// Warm pulls the listed images that are not on the machine, one at a time, in the order listed, and lets go of
// the least recently used images it pulled when it holds more than its bounds. A round that is still pulling
// when the next begins makes the next do nothing. An image that cannot be pulled is skipped; the step that needs
// it says why when it runs.
func (c *Container) Warm(ctx context.Context, images []string) {
	w := c.warm
	if w == nil || !w.busy.TryLock() {
		return
	}
	defer w.busy.Unlock()
	keep, missing := w.set.wanted(images)
	for _, ref := range missing {
		if ctx.Err() != nil {
			return
		}
		pulled := false
		if _, err := w.run(ctx, "image", "inspect", "--format", "{{.Size}}", ref); err != nil {
			if _, err := w.run(ctx, "pull", "--quiet", ref); err != nil {
				continue
			}
			pulled = true
		}
		var size int64
		if out, err := w.run(ctx, "image", "inspect", "--format", "{{.Size}}", ref); err == nil {
			size, _ = strconv.ParseInt(out, 10, 64)
		}
		for _, gone := range w.set.add(ref, size, pulled, keep) {
			if gone.pulled {
				_, _ = w.run(ctx, "image", "rm", gone.ref) // no --force: an image in use stays
			}
		}
	}
}

// execCommand runs a command and returns what it printed.
func execCommand(ctx context.Context, bin string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, bin, args...).Output() //nolint:gosec // the runner's own container binary, and image references the server listed and the runner's accept section allowed
	return string(out), err
}
