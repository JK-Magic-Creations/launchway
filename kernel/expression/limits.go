package expression

import (
	"fmt"
	"time"
)

// Limits bound what one expression may cost, at save time and at run time. A zero field in a
// surface's limits takes the default below, and a field above its maximum (see MaxLimits) is refused by
// NewSurface: no surface can lift a limit past what the platform allows. Every limit is tested to refuse.
type Limits struct {
	// SourceBytes is the longest expression text.
	SourceBytes int
	// ParseDepth is how deeply expressions may nest (brackets, calls, operators).
	ParseDepth int
	// CheckCost is the ceiling of the static cost estimate; a more costly expression is refused at save time.
	CheckCost uint64
	// RunCost is the most steps one evaluation may take. Every function of the library charges about one step
	// for each byte it reads or makes, so this also bounds the bytes all the calls of one evaluation make together.
	RunCost uint64
	// PatternBytes is the longest regular expression, glob or version range.
	PatternBytes int
	// MemoryBytes is the most data one evaluation (or one template with all its parts) may make in all, counted in the
	// bytes of the text, bytes, lists and maps its calls make. The run stops, with ErrMemory, when it passes this.
	MemoryBytes int
	// StringBytes is the longest single text or bytes a value handed in by the caller may be.
	StringBytes int
	// TextBytes is the longest text, bytes or list any single function of the library may build.
	TextBytes int
	// ResultBytes is the most an answer may hold, counted in the bytes of its text and the entries of its lists and maps.
	ResultBytes int
	// ValueBytes is the most one value handed in by the caller may hold, deep: the bytes of all its text and
	// bytes, counting each entry of a list or map as a few bytes more.
	ValueBytes int
	// Timeout is the longest one evaluation may run when the caller's context has no earlier deadline.
	Timeout time.Duration
	// VarSize is the size assumed for a list, map, text or bytes variable that declares none: the most entries
	// of a list or map, or bytes of text or bytes, that the value may hold, at every depth.
	VarSize uint64
}

// Default limits.
const (
	DefaultSourceBytes  = 4096
	DefaultParseDepth   = 40
	DefaultCheckCost    = 5_000_000
	DefaultRunCost      = 5_000_000
	DefaultPatternBytes = 256
	DefaultMemoryBytes  = 16 << 20
	DefaultStringBytes  = 64 << 10
	DefaultTextBytes    = 256 << 10
	DefaultResultBytes  = 256 << 10
	DefaultValueBytes   = 1 << 20
	DefaultTimeout      = time.Second
	DefaultVarSize      = 1000
)

// DefaultLimits returns the limits every surface starts from.
func DefaultLimits() Limits {
	return Limits{
		SourceBytes: DefaultSourceBytes, ParseDepth: DefaultParseDepth, CheckCost: DefaultCheckCost,
		RunCost: DefaultRunCost, PatternBytes: DefaultPatternBytes, MemoryBytes: DefaultMemoryBytes,
		StringBytes: DefaultStringBytes, TextBytes: DefaultTextBytes,
		ResultBytes: DefaultResultBytes, ValueBytes: DefaultValueBytes,
		Timeout: DefaultTimeout, VarSize: DefaultVarSize,
	}
}

// MaxLimits returns the highest value each limit may take on any surface.
func MaxLimits() Limits {
	return Limits{
		SourceBytes: 64 << 10, ParseDepth: 100, CheckCost: 20_000_000,
		RunCost: 20_000_000, PatternBytes: 1024, MemoryBytes: 64 << 20, StringBytes: 1 << 20, TextBytes: 1 << 20,
		ResultBytes: 4 << 20, ValueBytes: 8 << 20,
		Timeout: 5 * time.Second, VarSize: 5000,
	}
}

// filled returns l with every zero field replaced by its default.
func (l Limits) filled() Limits {
	d := DefaultLimits()
	l.SourceBytes = orDefault(l.SourceBytes, d.SourceBytes)
	l.ParseDepth = orDefault(l.ParseDepth, d.ParseDepth)
	l.CheckCost = orDefault(l.CheckCost, d.CheckCost)
	l.RunCost = orDefault(l.RunCost, d.RunCost)
	l.PatternBytes = orDefault(l.PatternBytes, d.PatternBytes)
	l.MemoryBytes = orDefault(l.MemoryBytes, d.MemoryBytes)
	l.StringBytes = orDefault(l.StringBytes, d.StringBytes)
	l.TextBytes = orDefault(l.TextBytes, d.TextBytes)
	l.ResultBytes = orDefault(l.ResultBytes, d.ResultBytes)
	l.ValueBytes = orDefault(l.ValueBytes, d.ValueBytes)
	l.Timeout = orDefault(l.Timeout, d.Timeout)
	l.VarSize = orDefault(l.VarSize, d.VarSize)
	return l
}

// unsigned is n as a uint64, which is 0 for a negative n.
func unsigned(n int) uint64 {
	if n < 0 {
		return 0
	}
	return uint64(n)
}

func orDefault[T int | uint64 | time.Duration](v, fallback T) T {
	if v <= 0 {
		return fallback
	}
	return v
}

// overMaximum names the first limit that is above its maximum, or returns "".
func (l Limits) overMaximum() string {
	m := MaxLimits()
	for _, c := range []struct {
		name      string
		have, max int64
	}{
		{"SourceBytes", int64(l.SourceBytes), int64(m.SourceBytes)},
		{"ParseDepth", int64(l.ParseDepth), int64(m.ParseDepth)},
		{"PatternBytes", int64(l.PatternBytes), int64(m.PatternBytes)},
		{"MemoryBytes", int64(l.MemoryBytes), int64(m.MemoryBytes)},
		{"StringBytes", int64(l.StringBytes), int64(m.StringBytes)},
		{"TextBytes", int64(l.TextBytes), int64(m.TextBytes)},
		{"ResultBytes", int64(l.ResultBytes), int64(m.ResultBytes)},
		{"ValueBytes", int64(l.ValueBytes), int64(m.ValueBytes)},
		{"Timeout", int64(l.Timeout), int64(m.Timeout)},
	} {
		if c.have > c.max {
			return fmt.Sprintf("the limit %s is %d, and the most any surface may have is %d", c.name, c.have, c.max)
		}
	}
	for _, c := range []struct {
		name      string
		have, max uint64
	}{
		{"CheckCost", l.CheckCost, m.CheckCost}, {"RunCost", l.RunCost, m.RunCost}, {"VarSize", l.VarSize, m.VarSize},
	} {
		if c.have > c.max {
			return fmt.Sprintf("the limit %s is %d, and the most any surface may have is %d", c.name, c.have, c.max)
		}
	}
	return ""
}
