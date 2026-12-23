package operate

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// MaxPayloadBytes is the largest payload of a job. The database holds the same limit.
const MaxPayloadBytes = 64 << 10

// The time a run may take. A handler that works inside a transaction holds a connection of the pool, and the pool ends a
// transaction left idle (data.DefaultIdleInTxTimeout), so its run is held below that. Slow work is done by the long form,
// outside any transaction.
const (
	DefaultTxTimeout   = 15 * time.Second
	MaxTxTimeout       = 20 * time.Second
	DefaultLongTimeout = 5 * time.Minute
	MaxLongTimeout     = time.Hour
	// RecordTimeout is how long the short transaction of the long form may take.
	RecordTimeout = 10 * time.Second
)

// MinPeriod is the shortest period of a schedule.
const MinPeriod = time.Second

const maxName = 100

// JobID names a job.
type JobID = uuid.UUID

// Handler runs one job. It is given the unit of work of the job's kind's module (kernel/work), made inside a transaction bound to
// the Organization of the job after the lease was checked in the database. Whatever it writes through the unit commits together
// with the deletion of the job, or not at all: return an error (or panic) and every write is rolled back and the job is tried
// again later. A unit that wrote a row behind the wall and recorded nothing does not commit either (work.ErrUnrecorded). The
// payload is the JSON the job was enqueued with, as its version was recorded. ctx ends when the job's timeout passes, the lease
// is lost or the server stops, and the unit with it.
type Handler func(ctx context.Context, u *work.Unit, payload []byte) error

// Record is the short unit of work that ends a job of the long form: it writes the result, in the transaction that deletes the
// job, after the lease was checked again. Its transaction is held for RecordTimeout at most, so it does database work and nothing
// slow.
type Record func(ctx context.Context, u *work.Unit) error

// LongHandler is the handler of a job of the long form: slow work with no transaction held (a request to another service, a
// file, a computation), which returns the Record that writes what it found. It is given the job's name (work.Ref) and no
// transaction, so the pool's limit on a transaction left idle cannot end it; the lease is kept by the server while it runs. A nil
// Record means there is nothing to write, and the job is deleted. An error, or a panic, is a failed attempt: nothing was written.
type LongHandler func(ctx context.Context, ref work.Ref, payload []byte) (Record, error)

// txHandler and longTx are the forms the jobs server's own tests register to see the transaction and the lease of a run. The
// transaction is still checked at its end as a unit's is.
type (
	txHandler func(ctx context.Context, tx tenancy.Tx, lease Lease, payload []byte) error
	txRecord  func(ctx context.Context, tx tenancy.Tx) error
	longTx    func(ctx context.Context, lease Lease, payload []byte) (txRecord, error)
)

// CellFunc is the work of a schedule of the cell or of a singleton. It is not bound to an Organization and holds no
// transaction: it opens its own through the Scope of each Organization it works for, and calls Fenced inside them to make sure
// the lease is still this server's. ctx ends when the lease is lost or the server stops.
type CellFunc func(ctx context.Context, lease Lease) error

// KindOptions says which versions of a payload a handler understands. The zero value is version 1 only.
type KindOptions struct {
	// Version is the newest version of the payload the handler understands.
	Version int
	// MinVersion is the oldest it still understands; zero means 1.
	MinVersion int
	// Timeout is how long one run of a job of the kind may take, unless the job asks for less: zero means DefaultTxTimeout for
	// a handler that works inside a transaction and DefaultLongTimeout for the long form. More than MaxTxTimeout (or
	// MaxLongTimeout) is refused.
	Timeout time.Duration
	// Needs is the name of the one thing a job of the kind needs of the server that runs it and that not every server has ("git": the disk of
	// the repositories), empty when any server can run it. A server says what it has (Config.Has), and claims only what it can run: the job
	// waits, and uses no attempt, until a server that has it takes it.
	Needs string
}

type kindEntry struct {
	// module owns the kind: the units of work of its jobs are the module's.
	module  string
	unit    Handler
	unitLng LongHandler
	handler txHandler
	// long is the handler of the long form; exactly one of handler and long is set.
	long longTx
	opts KindOptions
	// period is the period of the schedule of each subscribed Organization, zero when the kind has none.
	period time.Duration
	// daily is the schedule "every day at a time in a zone", when the kind has that in place of a period.
	daily *dailyAt
}

type cellEntry struct {
	name   string
	period time.Duration
	run    CellFunc
	// prefers is the number of what the schedule prefers of its server (Prefer), zero for nothing.
	prefers int32
}

// Registry is what a server knows how to do: the kinds of job and their handlers, the schedules of the cell and its
// singletons. It is built at start-up and handed to NewQueue; there is no global registry and nothing registers itself.
type Registry struct {
	kinds      map[string]kindEntry
	schedules  []cellEntry
	singletons []cellEntry
	names      map[string]bool
	// needs is the names of what the kinds need, by their numbers (needCode).
	needs  map[int32]string
	sealed bool
}

// NewRegistry makes an empty registry.
func NewRegistry() *Registry {
	return &Registry{kinds: map[string]kindEntry{}, names: map[string]bool{}, needs: map[int32]string{}}
}

// checkName holds a name to lower-case letters, digits and the marks . _ - , starting with a letter, at most maxName bytes: names
// are written into tables and logs and are read by people, so they stay plain.
func checkName(what, name string) error {
	if name == "" || len(name) > maxName {
		return fmt.Errorf("%w: a %s is 1 to %d bytes, not %d", ErrInvalid, what, maxName, len(name))
	}
	for i := range len(name) {
		c := name[i]
		letter := c >= 'a' && c <= 'z'
		digit := c >= '0' && c <= '9'
		mark := c == '.' || c == '_' || c == '-'
		if !letter && (i == 0 || (!digit && !mark)) {
			return fmt.Errorf("%w: a %s is lower-case letters, digits and . _ - starting with a letter", ErrInvalid, what)
		}
	}
	return nil
}

func (r *Registry) open(what, name string) error {
	if r.sealed {
		return ErrSealed
	}
	if err := checkName(what, name); err != nil {
		return err
	}
	return nil
}

// Register adds a kind of job whose handler works inside a transaction: short database work, held for at most MaxTxTimeout. A
// handler that must wait for something slow does that outside any transaction and is registered with RegisterLong.
func (r *Registry) Register(module, kind string, h Handler, opts KindOptions) error {
	if h == nil {
		return fmt.Errorf("%w: a kind needs a handler", ErrInvalid)
	}
	if err := ownKind(module, kind); err != nil {
		return err
	}
	opts, err := r.kindOptions(kind, opts, DefaultTxTimeout, MaxTxTimeout)
	if err != nil {
		return err
	}
	r.kinds[kind] = kindEntry{module: module, unit: h, opts: opts}
	return nil
}

// RegisterLong registers the handler of a kind of the long form, owned by module (see Register). opts.Timeout bounds the slow work
// (DefaultLongTimeout when zero, at most MaxLongTimeout); its Record has RecordTimeout.
func (r *Registry) RegisterLong(module, kind string, h LongHandler, opts KindOptions) error {
	if h == nil {
		return fmt.Errorf("%w: a kind needs a handler", ErrInvalid)
	}
	if err := ownKind(module, kind); err != nil {
		return err
	}
	opts, err := r.kindOptions(kind, opts, DefaultLongTimeout, MaxLongTimeout)
	if err != nil {
		return err
	}
	r.kinds[kind] = kindEntry{module: module, unitLng: h, opts: opts}
	return nil
}

// isLong says whether the kind is of the long form.
func (e kindEntry) isLong() bool { return e.long != nil || e.unitLng != nil }

// ownKind refuses a kind that does not start with the name of the module that registers it and a dot.
func ownKind(module, kind string) error {
	if module == "" || !strings.HasPrefix(kind, module+".") {
		return fmt.Errorf("%w: kind %q is not of module %q: a module's kinds start with its name and a dot", ErrInvalid, kind, module)
	}
	return nil
}

func (r *Registry) kindOptions(kind string, opts KindOptions, def, most time.Duration) (KindOptions, error) {
	if err := r.open("kind", kind); err != nil {
		return opts, err
	}
	if _, ok := r.kinds[kind]; ok {
		return opts, fmt.Errorf("%w: kind %q", ErrDuplicateName, kind)
	}
	if opts.Needs != "" {
		if err := r.addNeed(opts.Needs); err != nil {
			return opts, err
		}
	}
	if opts.Version == 0 {
		opts.Version = 1
	}
	if opts.MinVersion == 0 {
		opts.MinVersion = 1
	}
	if opts.MinVersion < 1 || opts.Version < opts.MinVersion {
		return opts, fmt.Errorf("%w: versions %d to %d", ErrInvalid, opts.MinVersion, opts.Version)
	}
	if opts.Timeout == 0 {
		opts.Timeout = def
	}
	if opts.Timeout < 0 || opts.Timeout > most {
		return opts, fmt.Errorf("%w: the timeout of kind %q is more than %s: work that takes longer does it outside a transaction (RegisterLong) and writes the result in a short one", ErrInvalid, kind, most)
	}
	return opts, nil
}

// EveryOrganizationAt is EveryOrganization for a time of day in a named time zone: "09:00" in "America/Chicago" runs the kind at
// nine o'clock on the clock of that zone, every day, for each Organization that subscribed. The time zone is from the zone
// database and is checked here. On the day a clock goes forward over the time the run is at the first instant after the gap; on
// the day it goes back over it, the run is once, at the first of the two.
func (r *Registry) EveryOrganizationAt(kind, at, zone string) error {
	if r.sealed {
		return ErrSealed
	}
	e, ok := r.kinds[kind]
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownKind, kind)
	}
	d, err := parseDaily(at, zone)
	if err != nil {
		return err
	}
	e.daily = d
	r.kinds[kind] = e
	return nil
}

// Every registers a schedule of the cell: run is called once for every period however many servers run, decided by the
// database's clock. A server that was down misses the period and the part records it (late start, with the reason), then
// carries on at the next whole period; a run is never made up. A run is handed to one server only.
func (r *Registry) Every(name string, period time.Duration, run CellFunc) error {
	if err := r.open("schedule name", name); err != nil {
		return err
	}
	if run == nil || period < MinPeriod {
		return fmt.Errorf("%w: a schedule needs a function and a period of at least %s", ErrInvalid, MinPeriod)
	}
	if r.names["every:"+name] {
		return fmt.Errorf("%w: schedule %q", ErrDuplicateName, name)
	}
	r.names["every:"+name] = true
	r.schedules = append(r.schedules, cellEntry{name: name, period: period, run: run})
	return nil
}

// Prefer leaves a schedule of the cell to the servers that have what it names (Config.Has) while one of them is alive: its run does more there.
// While none is, any server runs it, so it never stops for want of one.
func (r *Registry) Prefer(schedule, need string) error {
	if r.sealed {
		return ErrSealed
	}
	i := slices.IndexFunc(r.schedules, func(s cellEntry) bool { return s.name == schedule })
	if i < 0 {
		return fmt.Errorf("%w: there is no schedule %q", ErrInvalid, schedule)
	}
	if err := r.addNeed(need); err != nil {
		return err
	}
	r.schedules[i].prefers = needCode(need)
	return nil
}

// EveryOrganization gives a registered kind a schedule of its own for each Organization that asks for it with Queue.Subscribe:
// one job of the kind per period, enqueued by the run before it, so an Organization that never subscribed costs nothing, and
// one that did costs the one job it asked for and no more. The job is made again in the transaction that finishes the last
// one, at the next whole period (so a job that runs past a period does not pile up another).
func (r *Registry) EveryOrganization(kind string, period time.Duration) error {
	if r.sealed {
		return ErrSealed
	}
	e, ok := r.kinds[kind]
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownKind, kind)
	}
	if period < MinPeriod {
		return fmt.Errorf("%w: a period of at least %s", ErrInvalid, MinPeriod)
	}
	e.period = period
	r.kinds[kind] = e
	return nil
}

// Singleton registers work that exactly one server of the cell runs. The holder renews a lease in the database; when the
// holder stops or is cut off, another takes over once the lease has ended, with a larger fence, and the old holder's context
// is cancelled and its Fenced calls fail. run should return only when ctx ends or when it has no more to do; a run that returns
// is started again at the next tick while the lease is held.
func (r *Registry) Singleton(name string, run CellFunc) error {
	if err := r.open("singleton name", name); err != nil {
		return err
	}
	if run == nil {
		return fmt.Errorf("%w: a singleton needs a function", ErrInvalid)
	}
	if r.names["single:"+name] {
		return fmt.Errorf("%w: singleton %q", ErrDuplicateName, name)
	}
	r.names["single:"+name] = true
	r.singletons = append(r.singletons, cellEntry{name: name, run: run})
	return nil
}
