package expression

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
)

// A meter is the account of one evaluation. Every helper charges it for the
// size of what it is given and what it makes, and looks at the clock, so that
// an expression cannot make a server work for long by calling a helper on a
// large body over and over (the cost limit of CEL and the memory budget of expr
// do not see inside a helper). When the work or the time is spent, the next
// helper call fails and the evaluation ends with ErrLimit.
type meter struct {
	ctx  context.Context
	left int
}

// MaxWork is the work one evaluation may do inside helpers, in units of about one byte looked at.
const MaxWork = 8 << 20

type meterKey struct{}

func newMeter(ctx context.Context) *meter { return &meter{ctx: ctx, left: MaxWork} }

func meterOf(ctx context.Context) *meter {
	if m, ok := ctx.Value(meterKey{}).(*meter); ok {
		return m
	}
	return newMeter(ctx)
}

// slots bounds the evaluations that run at the same moment in this process, so that a flood of calls cannot take
// every processor; owners bounds those of one project (or whoever the caller names with WithOwner) to a few, so that
// one project's hostile expression cannot take every place from the others.
var (
	slots  = make(chan struct{}, 2*runtime.NumCPU()+2)
	owners sync.Map // name -> chan struct{} of capacity PerOwner
)

// PerOwner is how many evaluations one owner may have running at once.
const PerOwner = 2

type ownerKey struct{}

// WithOwner names who an evaluation is for (a project), for the limit on evaluations at once.
func WithOwner(ctx context.Context, owner string) context.Context {
	return context.WithValue(ctx, ownerKey{}, owner)
}

// acquire waits for a place to evaluate in, until the context ends.
func acquire(ctx context.Context) (release func(), err error) {
	busy := fmt.Errorf("%w: the server is busy evaluating other expressions", ErrLimit)
	var own chan struct{}
	if name, ok := ctx.Value(ownerKey{}).(string); ok && name != "" {
		c, _ := owners.LoadOrStore(name, make(chan struct{}, PerOwner))
		own = c.(chan struct{})
		select {
		case own <- struct{}{}:
		case <-ctx.Done():
			return nil, busy
		}
	}
	select {
	case slots <- struct{}{}:
		return func() {
			<-slots
			if own != nil {
				<-own
			}
		}, nil
	case <-ctx.Done():
		if own != nil {
			<-own
		}
		return nil, busy
	}
}

// ErrLimit marks an evaluation that did more work than it may or took too long.
var ErrLimit = errors.New("the expression did more work than it may")

// charge takes the size of the values from the account, and fails once the work or the time is spent. It never looks
// at more of a value than the account has left, so charging is itself bounded.
func (m *meter) charge(vs ...any) error {
	if err := m.ctx.Err(); err != nil {
		return fmt.Errorf("%w: it took longer than %v", ErrLimit, EvalTimeout)
	}
	m.left--
	for _, v := range vs {
		n, ok := sizeUpTo(v, m.left)
		if !ok {
			m.left = 0
			return fmt.Errorf("%w: it worked on more than %d bytes of values", ErrLimit, MaxWork)
		}
		m.left -= n
	}
	if m.left < 0 {
		return fmt.Errorf("%w: it worked on more than %d bytes of values", ErrLimit, MaxWork)
	}
	return nil
}

// sizeUpTo counts the bytes of a value, and stops counting (false) once they pass max.
func sizeUpTo(v any, max int) (int, bool) {
	n := 0
	var walk func(v any) bool
	walk = func(v any) bool {
		switch x := v.(type) {
		case string:
			n += len(x)
		case []any:
			n++
			for _, it := range x {
				if !walk(it) {
					return false
				}
			}
		case map[string]any:
			n++
			for k, it := range x {
				n += len(k)
				if !walk(it) {
					return false
				}
			}
		default:
			n++
		}
		return n <= max
	}
	ok := walk(v)
	return n, ok
}

// call runs a helper under the meter.
func (m *meter) call(h helper, args []any) (any, error) {
	counted := args
	if h.weigh != nil {
		counted = h.weigh(args)
	}
	if err := m.charge(counted...); err != nil {
		return nil, err
	}
	out, err := h.fn(args)
	if err != nil {
		return nil, err
	}
	if s, ok := out.(string); ok {
		if h.makesText && len(s) > MaxText {
			return nil, fmt.Errorf("%s makes text of more than %d bytes", h.name, MaxText)
		}
		if err := m.charge(); err == nil {
			m.left -= len(s)
		}
	}
	return out, nil
}
