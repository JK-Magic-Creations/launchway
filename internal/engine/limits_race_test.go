package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

type testSealer struct{}

func (testSealer) Seal(_ context.Context, _ string, plain []byte) (string, error) {
	return "sealed:" + string(plain), nil
}

// Two requests at once cannot both take the last place of a project's event sources.
func TestEventSourceLimitHoldsUnderRace(t *testing.T) {
	clk, addr := newClock(), testdb.New(t)
	e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	ctx := context.Background()
	for i := 0; i < MaxEventSourcesPerProject-1; i++ {
		if _, err := e.CreateEventSource(ctx, EventSource{Project: "app", Name: fmt.Sprintf("s%d", i), Ref: "main"}, "x", testSealer{}); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := e.CreateEventSource(ctx, EventSource{Project: "app", Name: fmt.Sprintf("late%d", i), Ref: "main"}, "x", testSealer{})
			if err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			} else if !errors.Is(err, ErrConflict) {
				t.Errorf("%v", err)
			}
		}(i)
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("%d sources made in the last place", ok)
	}
}
