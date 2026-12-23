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
	// MaxRepositoryBytes is the size a repository may reach on disk, held when a push comes in. Default 0: no limit.
	MaxRepositoryBytes int64
	// MaxFetchBytes is the largest fetch request, as sent and after decompression. A fetch request holds only the objects asked
	// for, so it is small. Default 32 MiB.
	MaxFetchBytes int64
	// MaxCommandBytes is the most a push may spend on naming the refs it moves, read into memory before Git runs. Default 8 MiB.
	MaxCommandBytes int64
	// MaxConcurrent is how many Git processes serve requests at once. Default 32.
	MaxConcurrent int
	// MaxPerCaller is one caller's share of them. Default half of MaxConcurrent, at least 1.
	MaxPerCaller int
	// MaxAnonymous is how many of them serve callers with no sign-in (public repositories), and MaxPerAnonymous one address's
	// share of those. Defaults half of MaxConcurrent, at least 1, and 4.
	MaxAnonymous, MaxPerAnonymous int
	// AnonymousMaxDuration is the longest a transfer of a caller with no sign-in may take. Default 30 minutes.
	AnonymousMaxDuration time.Duration
	// QueueWait is how long a request waits for a free slot before it is refused with a retry hint. Default 30 seconds.
	QueueWait time.Duration
	// MaxPending is how many requests may be past their first look and not yet running Git: being authorized, opened or waiting
	// for a slot. A request past it is refused before anyone is asked whether it may go on, so a flood of requests cannot make
	// the server's authorizer do the work. Default four times MaxConcurrent.
	MaxPending int
	// RatePerCaller is how many requests a second one caller may make, on average, and RateBurst how many it may make at once.
	// The caller is the signed-in caller or, before anyone is asked, the address of the socket's peer (one address of an IPv4
	// network, one /64 of an IPv6 one). Defaults 50 and 200.
	RatePerCaller int
	RateBurst     int
	// HeaderTimeout is how long a client may take to send the headers of a request, when the Server is set up with ConfigureHTTP.
	// Default 20 seconds.
	HeaderTimeout time.Duration
	// MaxChangedPaths is the most files of one pushed ref the server lists as changed; a move past it is told as unknown. Default 1000.
	MaxChangedPaths int
	// MaxChangedBytes is the most bytes of those names for one ref; past it the list is unknown. Default 32 KiB.
	MaxChangedBytes int64
	// ChangedPathsTimeout is how long reading the changed paths of all the refs of one push may take; the refs not read in time are
	// told as unknown. Default 10 seconds.
	ChangedPathsTimeout time.Duration
	// Browse bounds the read operations.
	Browse BrowseLimits
}

// Default values of Limits.
const (
	defaultAdvertiseTimeout = 60 * time.Second
	defaultIdleTimeout      = 5 * time.Minute
	defaultMaxDuration      = 6 * time.Hour
	defaultAnonymousTime    = 30 * time.Minute
	defaultPerAnonymous     = 4
	defaultMaxPushBytes     = 2 << 30
	defaultMaxFetchBytes    = 32 << 20
	defaultMaxCommandBytes  = 8 << 20
	defaultMaxConcurrent    = 32
	defaultQueueWait        = 30 * time.Second
	defaultRatePerCaller    = 50
	defaultRateBurst        = 200
	defaultHeaderTimeout    = 20 * time.Second
	defaultMaxChangedPaths  = 1000
	defaultMaxChangedBytes  = 32 << 10
	defaultChangedTimeout   = 10 * time.Second
	// maxHeaderBytes is the most the headers of a request may come to, when the Server is set up with ConfigureHTTP. The headers of
	// a Git request are a handful of short ones and a credential.
	maxHeaderBytes = 64 << 10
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
		{"MaxConcurrent", int64(l.MaxConcurrent)}, {"MaxPerCaller", int64(l.MaxPerCaller)}, {"MaxAnonymous", int64(l.MaxAnonymous)}, {"MaxPerAnonymous", int64(l.MaxPerAnonymous)}, {"AnonymousMaxDuration", int64(l.AnonymousMaxDuration)}, {"QueueWait", int64(l.QueueWait)},
		{"MaxPending", int64(l.MaxPending)}, {"RatePerCaller", int64(l.RatePerCaller)}, {"RateBurst", int64(l.RateBurst)},
		{"HeaderTimeout", int64(l.HeaderTimeout)}, {"MaxChangedPaths", int64(l.MaxChangedPaths)}, {"MaxChangedBytes", l.MaxChangedBytes},
		{"ChangedPathsTimeout", int64(l.ChangedPathsTimeout)}, {"Browse.Timeout", int64(l.Browse.Timeout)}, {"Browse.MaxOutput", l.Browse.MaxOutput},
		{"Browse.MaxConcurrent", int64(l.Browse.MaxConcurrent)}, {"Browse.MaxPerCaller", int64(l.Browse.MaxPerCaller)}, {"Browse.MaxBlob", l.Browse.MaxBlob},
		{"Browse.MaxPatch", l.Browse.MaxPatch}, {"Browse.MaxRaw", l.Browse.MaxRaw}, {"Browse.MaxArchive", l.Browse.MaxArchive}, {"Browse.ArchiveTotal", int64(l.Browse.ArchiveTotal)}, {"Browse.MaxFiles", int64(l.Browse.MaxFiles)}, {"Browse.MaxCount", int64(l.Browse.MaxCount)},
		{"Browse.MaxSkip", int64(l.Browse.MaxSkip)}, {"Browse.Total", int64(l.Browse.Total)}, {"Browse.MaxAnswer", l.Browse.MaxAnswer},
		{"Browse.MaxPerOrg", int64(l.Browse.MaxPerOrg)}, {"Browse.MaxPending", int64(l.Browse.MaxPending)}, {"Browse.MaxBlameLines", int64(l.Browse.MaxBlameLines)},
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
	l.withAnonymousDefaults()
	if l.MaxPending == 0 {
		l.MaxPending = 4 * l.MaxConcurrent
	}
	if l.RatePerCaller == 0 {
		l.RatePerCaller = defaultRatePerCaller
	}
	if l.RateBurst == 0 {
		l.RateBurst = defaultRateBurst
	}
	l.HeaderTimeout = orDuration(l.HeaderTimeout, defaultHeaderTimeout)
	l.ChangedPathsTimeout = orDuration(l.ChangedPathsTimeout, defaultChangedTimeout)
	l.MaxChangedBytes = orBytes(l.MaxChangedBytes, defaultMaxChangedBytes)
	if l.MaxChangedPaths == 0 {
		l.MaxChangedPaths = defaultMaxChangedPaths
	}
	l.Browse = l.Browse.withDefaults(l.MaxConcurrent)
	return l, nil
}

func (l *Limits) withAnonymousDefaults() {
	if l.MaxAnonymous == 0 {
		l.MaxAnonymous = max(1, l.MaxConcurrent/2)
	}
	if l.MaxPerAnonymous == 0 {
		l.MaxPerAnonymous = defaultPerAnonymous
	}
	l.AnonymousMaxDuration = orDuration(l.AnonymousMaxDuration, defaultAnonymousTime)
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
