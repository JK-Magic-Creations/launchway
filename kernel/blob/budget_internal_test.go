package blob

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

func TestTheBudgetRefusesACountThatNoBufferCanHaveAndIsNotMovedByIt(t *testing.T) {
	b := newBudget(100, 100)
	org := uuid.New()
	for _, n := range []int64{0, -1, math.MinInt64, 101, math.MaxInt64} {
		if err := b.take(t.Context(), org, n); !errors.Is(err, ErrInvalid) {
			t.Errorf("a take of %d: %v, want ErrInvalid", n, err)
		}
	}
	if b.free != 100 || len(b.held) != 0 {
		t.Errorf("after the refusals the budget has %d free and %d holders", b.free, len(b.held))
	}
}

func TestOneOrganizationHoldsNoMoreThanItsShareAndTheRestOfTheBudgetIsForOthers(t *testing.T) {
	b := newBudget(100, 25)
	first, second := uuid.New(), uuid.New()
	if err := b.take(t.Context(), first, 25); err != nil {
		t.Fatal(err)
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if err := b.take(ended, first, 1); !errors.Is(err, context.Canceled) {
		t.Errorf("a byte past the share: %v, want it to wait", err)
	}
	if err := b.take(t.Context(), second, 25); err != nil {
		t.Errorf("another Organization: %v", err)
	}
	b.give(first, 25)
	b.give(second, 25)
	if b.free != 100 || len(b.held) != 0 {
		t.Errorf("after the gives the budget has %d free and %d holders", b.free, len(b.held))
	}
}

func TestABufferThatCannotBeAllocatedGivesItsBytesBack(t *testing.T) {
	s := &Service{cfg: Config{UploadBufferWait: 1 << 30}, uploadBuffers: newBudget(math.MaxInt64, math.MaxInt64)}
	panicked := testlib.Panics(func() {
		_, _, err := s.uploadBuffer(t.Context(), uuid.New(), math.MaxInt64)
		t.Log(err)
	})
	if !panicked {
		t.Fatal("an allocation of every byte there is did not panic")
	}
	if s.uploadBuffers.free != math.MaxInt64 || len(s.uploadBuffers.held) != 0 {
		t.Errorf("after the panic the budget has %d free and %d holders", s.uploadBuffers.free, len(s.uploadBuffers.held))
	}
}

func TestTheRoomForOneByteMoreThanTheLimitNeverOverflows(t *testing.T) {
	for _, try := range []struct{ limit, at, want int64 }{
		{10, 0, 11}, {10, 10, 1}, {math.MaxInt64, 0, math.MaxInt64}, {math.MaxInt64, 1, math.MaxInt64}, {math.MaxInt64 - 1, 0, math.MaxInt64},
	} {
		if got := roomAndOne(try.limit, try.at); got != try.want {
			t.Errorf("roomAndOne(%d, %d) = %d, want %d", try.limit, try.at, got, try.want)
		}
	}
}
