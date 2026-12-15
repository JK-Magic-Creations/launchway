package role

import (
	"errors"
	"fmt"
	"time"
)

// Limits are the bounds on one Git request and on the server as a whole. Each is a setting; a zero value means the default
// below, and a negative one is refused.
type Limits struct {
	// AdvertiseTimeout is how long the advertisement of refs may take. Default 60 seconds.
	AdvertiseTimeout time.Duration
	// IdleTimeout is how long a transfer may make no progress, in either direction, before it is ended: a large clone is
	// legitimate, a stalled one is not. Default 5 minutes.
	IdleTimeout time.Duration
	// MaxDuration is the longest any one transfer may take. Default 6 hours.
	MaxDuration time.Duration
	// MaxPushBytes is the largest push request, as sent and after decompression. Default 2 GiB.
	MaxPushBytes int64
	// MaxFetchBytes is the largest fetch request, as sent and after decompression. A fetch request holds only the objects asked
	// for, so it is small. Default 32 MiB.
	MaxFetchBytes int64
	// MaxCommandBytes is the most a push may spend on naming the refs it moves, read into memory before Git runs. Default 8 MiB.
	MaxCommandBytes int64
	// MaxConcurrent is how many Git processes serve requests at once. Default 32.
	MaxConcurrent int
	// MaxPerCaller is one caller's share of them. Default half of MaxConcurrent, at least 1.
	MaxPerCaller int
	// QueueWait is how long a request waits for a free slot before it is refused with a retry hint. Default 30 seconds.
	QueueWait time.Duration
}

// Default values of Limits.
const (
	defaultAdvertiseTimeout = 60 * time.Second
	defaultIdleTimeout      = 5 * time.Minute
	defaultMaxDuration      = 6 * time.Hour
	defaultMaxPushBytes     = 2 << 30
	defaultMaxFetchBytes    = 32 << 20
	defaultMaxCommandBytes  = 8 << 20
	defaultMaxConcurrent    = 32
	defaultQueueWait        = 30 * time.Second
)

// ErrLimits is wrapped by the refusal of a negative limit.
var ErrLimits = errors.New("role: a limit cannot be negative")

func (l Limits) withDefaults() (Limits, error) {
	for _, f := range []struct {
		name  string
		value int64
	}{
		{"AdvertiseTimeout", int64(l.AdvertiseTimeout)}, {"IdleTimeout", int64(l.IdleTimeout)}, {"MaxDuration", int64(l.MaxDuration)},
		{"MaxPushBytes", l.MaxPushBytes}, {"MaxFetchBytes", l.MaxFetchBytes}, {"MaxCommandBytes", l.MaxCommandBytes},
		{"MaxConcurrent", int64(l.MaxConcurrent)}, {"MaxPerCaller", int64(l.MaxPerCaller)}, {"QueueWait", int64(l.QueueWait)},
	} {
		if f.value < 0 {
			return l, fmt.Errorf("%w: %s is %d", ErrLimits, f.name, f.value)
		}
	}
	l.AdvertiseTimeout = orDuration(l.AdvertiseTimeout, defaultAdvertiseTimeout)
	l.IdleTimeout = orDuration(l.IdleTimeout, defaultIdleTimeout)
	l.MaxDuration = orDuration(l.MaxDuration, defaultMaxDuration)
	l.QueueWait = orDuration(l.QueueWait, defaultQueueWait)
	l.MaxPushBytes = orBytes(l.MaxPushBytes, defaultMaxPushBytes)
	l.MaxFetchBytes = orBytes(l.MaxFetchBytes, defaultMaxFetchBytes)
	l.MaxCommandBytes = orBytes(l.MaxCommandBytes, defaultMaxCommandBytes)
	if l.MaxConcurrent == 0 {
		l.MaxConcurrent = defaultMaxConcurrent
	}
	if l.MaxPerCaller == 0 {
		l.MaxPerCaller = max(1, l.MaxConcurrent/2)
	}
	return l, nil
}

func orDuration(v, def time.Duration) time.Duration {
	if v == 0 {
		return def
	}
	return v
}

func orBytes(v, def int64) int64 {
	if v == 0 {
		return def
	}
	return v
}

// sizeText writes a byte count the way a person reads a limit.
func sizeText(n int64) string {
	switch {
	case n >= 1<<30 && n%(1<<30) == 0:
		return fmt.Sprintf("%d GiB", n>>30)
	case n >= 1<<20 && n%(1<<20) == 0:
		return fmt.Sprintf("%d MiB", n>>20)
	case n >= 1<<10 && n%(1<<10) == 0:
		return fmt.Sprintf("%d KiB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
