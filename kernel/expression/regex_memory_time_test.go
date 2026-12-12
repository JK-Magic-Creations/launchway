package expression

import (
	"context"
	"errors"
	"testing"
)

// TestARegexLoopThatMakesMatchesIsStoppedByTheMemoryLimit: extractAll makes a list of lists for every match, which is
// slow under the race detector (it would reach the time limit first), so it is run with the plain build only.
func TestARegexLoopThatMakesMatchesIsStoppedByTheMemoryLimit(t *testing.T) {
	if underRace() {
		return // under the race detector the bounds of time and memory do not hold; the plain run of the package holds them
	}
	s, values := memorySurface(t)
	c := mustCheck(t, s, "lists.range(40).map(i, regex.extractAll(s, '.'))")
	_, _, err := c.EvalMeasured(context.Background(), values)
	if !errors.Is(err, ErrMemory) || !errors.Is(err, ErrLimit) {
		t.Errorf("err = %v, want ErrMemory", err)
	}
}
