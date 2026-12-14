package data

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// Signals between the servers of a cell. A signal is a small text sent on a named channel of the database (pg_notify) to every
// server listening on it (LISTEN), outside any transaction: it says that something may have changed, never what changed, and a
// listener that hears it reads the database as it would anyway. A signal can be lost (a listener that is reconnecting misses what
// was sent meanwhile), so it only shortens a wait that a sweep of the listener's own ends at the latest.
//
// The statements are written here, as the other statements of the data layer that a query cannot be: LISTEN is no query, and
// the queries of the parts may call no function that reaches outside the transaction.

// ErrSignal means a channel or a signal that is not allowed: a channel is a lower-case name of letters, digits and _ of at
// most 63 characters, and a signal's text is at most MaxSignalBytes and not empty.
var ErrSignal = errors.New("data: a signal or channel that is not allowed")

// MaxSignalBytes is the longest text of one signal: the database takes up to 8,000 bytes, and a signal says only that
// something may have changed.
const MaxSignalBytes = 1024

var channelPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// Signal sends text on the channel, to every server listening on it at that moment, on a connection of the pool and outside any
// transaction. It waits at most the pool's acquire time for a connection.
func (p *Pool) Signal(ctx context.Context, channel, text string) error {
	if !channelPattern.MatchString(channel) || text == "" || len(text) > MaxSignalBytes {
		return ErrSignal
	}
	ctx, cancel := context.WithTimeout(ctx, p.acquire)
	defer cancel()
	if _, err := p.pool.Exec(ctx, "SELECT pg_notify($1, $2)", channel, text); err != nil {
		return classify(ctx, fmt.Errorf("data: send a signal: %w", err))
	}
	return nil
}

// Listening is how a listener is told what it hears.
type Listening struct {
	// Heard is given the text of each signal, in the order sent, on the listener's own goroutine: it must not block.
	Heard func(text string)
	// Listening is called each time the listener has (again) begun to listen: signals sent while it was not listening are
	// lost, and it should look for what it may have missed.
	Listening func()
	// Lost, when set, is told why a connection was lost or could not be made, before the wait to make it again.
	Lost func(err error)
	// Retry is the first wait before a lost connection is made again, doubled up to RetryLimit after each failure (defaults
	// DefaultListenRetry, DefaultListenRetryLimit).
	Retry, RetryLimit time.Duration
}

// The defaults of Listening's waits before a listener connects again.
const (
	DefaultListenRetry      = 100 * time.Millisecond
	DefaultListenRetryLimit = 5 * time.Second
)

// Listen listens on the channel until ctx ends, on a connection of its own made with the pool's settings: one connection for
// as long as it listens, outside the pool, so the pool's work never waits for it. A connection that is lost is made again after
// a wait that doubles with each failure in a row, and Listening is called again once it listens. It returns ctx's error.
func (p *Pool) Listen(ctx context.Context, channel string, l Listening) error {
	if !channelPattern.MatchString(channel) || l.Heard == nil || l.Listening == nil {
		return ErrSignal
	}
	retry, limit := l.Retry, l.RetryLimit
	if retry <= 0 {
		retry = DefaultListenRetry
	}
	if limit < retry {
		limit = max(DefaultListenRetryLimit, retry)
	}
	for failed := 0; ; failed++ {
		listened, err := p.listenOnce(ctx, channel, l)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if listened {
			failed = 0
		}
		if l.Lost != nil {
			l.Lost(classify(ctx, err))
		}
		if werr := wait.For(ctx, "a listener's connection", wait.Backoff(failed+1, retry, limit)); werr != nil {
			return ctx.Err()
		}
	}
}

// listenOnce connects, listens and hands on what it hears until the connection fails or ctx ends. It says whether it listened.
func (p *Pool) listenOnce(ctx context.Context, channel string, l Listening) (listened bool, err error) {
	conn, err := pgx.ConnectConfig(ctx, p.pool.Config().ConnConfig.Copy())
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, conn.Close(ctx)) }() // a done ctx still closes the socket; it only skips the goodbye
	if _, err = conn.Exec(ctx, "LISTEN "+pgx.Identifier{channel}.Sanitize()); err != nil {
		return false, err
	}
	l.Listening()
	for {
		n, werr := conn.WaitForNotification(ctx)
		if werr != nil {
			return true, werr
		}
		l.Heard(n.Payload)
	}
}
