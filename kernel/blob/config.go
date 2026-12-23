package blob

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// Enqueuer is the part of the job queue this part uses.
type Enqueuer interface {
	Enqueue(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string, payload any, opts ...jobs.Option) (jobs.JobID, error)
}

// Config is what the part is made with.
type Config struct {
	// Stores are the registered stores. Required.
	Stores *Stores
	// DefaultStore is the registered store a kind is placed on at its first write in an Organization that has no placement for it. Empty
	// means there is no default, and such a write is ErrNoPlacement.
	DefaultStore string
	// Cell is the cell the part runs in (admin.Cell), asked when the part is made: the part refuses to start unless the cell lists
	// its participant of deletion (DeletionParticipant), and the key service's when Keys is set, so a program cannot forget to
	// list them and delete Organizations whose bytes stay behind. Required.
	Cell tenancy.Participants
	// Keys is the key service: the key of each object the part seals is derived from the Organization's data key, the digest of
	// the plaintext is sealed and blind-indexed under the Organization's keys, and the keys are destroyed first when the Organization
	// is deleted (its participant). Nil is allowed, and then no kind that must be encrypted can be stored and no digest is kept.
	Keys *crypt.Service
	// PlatformDoor says whether a call came through the platform's door; with none, no platform hold can be placed or lifted.
	PlatformDoor PlatformDoor
	// ContentScopes says whether the actor of a request may read or add to a content scope (a repository). The part asks it itself,
	// in FindByContent and in CreateSession when the session names a content scope, so content is never found, nor added to be
	// found, in a scope the caller cannot see. With none, every content scope is refused.
	ContentScopes ContentScopes
	// Recorder writes the entry of every change in the transaction of the change (Kinds). Required.
	Recorder entry.Recorder
	// Logger receives the operational events that no transaction can carry: an erasure of a deleted Organization that is past its
	// deadline is a warning at each call of the erasure. Optional.
	Logger *slog.Logger
	// Queue runs the part's jobs. Required.
	Queue Enqueuer
	// Clock is the part's clock: the times written to the tables, the lifetime of a URL and of a session. Required.
	Clock clock.Clock
	// ErasureClock, when set, is the time the erasure of a deleted Organization is judged by: when it began, its fence and its
	// deadline. It is for tests, which move time by hand. Left nil, the database's own clock decides, in the statement that
	// compares, so servers whose clocks disagree still agree on when the fence has passed.
	ErasureClock clock.Clock
	// Kinds are the declarations; empty means DefaultKinds.
	Kinds []KindDecl
	// PartSize is the part size of an upload that does not choose; zero means DefaultPartSize.
	PartSize int64
	// MinPartSize is the smallest part (other than the last) of a multipart object; zero means what S3-compatible stores need,
	// store.MinPartSize.
	MinPartSize int64
	// MaxObjectsPerOrg is the cap on the number of objects of an Organization; zero means DefaultMaxObjects.
	MaxObjectsPerOrg int64
	// MaxBufferedBytes is how many bytes of sealed parts of hosted-sealed uploads may be in memory at once, across all
	// Organizations; zero means DefaultMaxBufferedBytes. A request that finds no room is told ErrBusy.
	MaxBufferedBytes int64
	// MaxUploadBufferBytes is how many bytes of the parts of uploads that clients send in parts (Upload.Stream) may be held in memory at
	// once, across all Organizations and requests; zero means DefaultMaxUploadBufferBytes. A request waits for room at most
	// UploadBufferWait and is then told ErrBusy, which it may try again after.
	MaxUploadBufferBytes int64
	// MaxUploadBufferBytesPerOrg is how much of that budget one Organization may hold at once, so that it cannot hold it all; zero
	// means a quarter of the budget, and never less than one part (GrowConfig.MaxSegmentSize).
	MaxUploadBufferBytesPerOrg int64
	// UploadBufferWait is how long a request for room in the upload buffers waits before it is told ErrBusy; zero means
	// DefaultUploadBufferWait.
	UploadBufferWait time.Duration
	// MaxPartSize is the largest part of any upload, and MaxHostedPartSize the largest part of an upload the control plane seals
	// (which is held in memory while it is sealed); MaxObjectSize is the largest object. Zero means the defaults. They are checked
	// when the session is made, and again by the stores, which refuse a part above what an object store takes.
	MaxPartSize, MaxHostedPartSize, MaxObjectSize int64
	// SessionTTL is how long an upload session lives unless the request asks for less; zero means DefaultSessionTTL.
	SessionTTL time.Duration
	// GrantTTL is how long a signed URL lives unless the request asks for less; zero means DefaultGrantTTL.
	GrantTTL time.Duration
	// ErasureDeadline is how long after an Organization's deletion begins its bytes may still be in the stores; zero means
	// DefaultErasureDeadline. The keys are destroyed at once; the deadline is recorded, and an erasure that is overdue is an
	// operational event (a warning to the Logger) at each call of the erasure. It must exceed the erasure fence
	// (Service.ErasureFence), the time the erasure waits for store writes that began before the deletion.
	ErasureDeadline time.Duration
	// StoreTimeout bounds a call to a store that moves no bulk bytes; zero means DefaultStoreTimeout.
	StoreTimeout time.Duration
	// CompletePerGiB is the time added to StoreTimeout for each gibibyte of an object when its upload is completed; zero means
	// DefaultCompletePerGiB.
	CompletePerGiB time.Duration
	// SweepInterval is how often the sweep of an Organization looks for what the event-driven jobs missed; zero means
	// DefaultSweepInterval.
	SweepInterval time.Duration
	// ReconcileInterval is how often the stores are compared with the rows, and ReconcileMinAge how old an object at a store must
	// be before it can be called an orphan (younger ones may be an upload whose rows are about to be written); zero means the defaults.
	ReconcileInterval, ReconcileMinAge time.Duration
	// PartTimeout bounds the move of one part; zero means DefaultPartTimeout.
	PartTimeout time.Duration
	// Grow holds the settings of growing objects (grow.go).
	Grow GrowConfig
}

// GrowConfig is what growing objects are made with. Every field is a setting with a default; none of them is fixed in code.
type GrowConfig struct {
	// LeaseTTL is how long a writer's lease lasts after its last append; another writer may take the lease after that. Zero means
	// DefaultLeaseTTL.
	LeaseTTL time.Duration
	// IdleAfter is how long a growing object may go without a part appended before the sweep removes it as abandoned, whether or not
	// its writer still renews the lease. Zero means DefaultIdleAfter.
	IdleAfter time.Duration
	// ReserveStep is how much room in the quota a growing object takes at a time: when it starts, and whenever an append would pass
	// what it holds. Zero means DefaultReserveStep.
	ReserveStep int64
	// MaxSegments is the most parts one growing object may have. Zero means DefaultMaxSegments.
	MaxSegments int32
	// MaxOpenUploads is how many uploads in parts (Upload) an Organization may have open at once; more is ErrTooManyUploads. Zero means
	// DefaultMaxOpenUploads.
	MaxOpenUploads int
	// MaxSegmentSize is the largest part of a growing object (a part is held in memory while it is sealed). Zero means
	// MaxHostedPartSize.
	MaxSegmentSize int64
	// ComposeGrace is how long the parts of a growing object stay after the ordinary object made from them is committed, so a read that
	// began on the parts can finish. Zero means DefaultComposeGrace.
	ComposeGrace time.Duration
	// CacheTTL is how long a server keeps what it learned about a growing object (its kind, store, seal and the key its parts are sealed
	// under) before it reads it again; an append on a server that has it in memory is one transaction. A placement changed meanwhile is
	// seen by the append's statement, which refuses to make the part durable. Zero means DefaultGrowCacheTTL; at most MaxGrantTTL, and
	// when Keys is set at most the key service's ShredBound, since what is kept includes a key derived from the Organization's keys.
	CacheTTL time.Duration
	// CacheEntries is how many growing objects a server keeps in memory. Zero means DefaultGrowCacheEntries.
	CacheEntries int
	// CacheEntriesPerOrg is how many of them one Organization may hold: an Organization at its share makes room among its own, so one
	// that starts many objects cannot push another's out. Zero means DefaultGrowCacheEntriesPerOrg; at most CacheEntries.
	CacheEntriesPerOrg int
	// ReadPage is how many parts one read of the index gives a reader of a growing object; a reader that needs more reads the next page
	// when it reaches the end of this one. Zero means DefaultGrowReadPage.
	ReadPage int32
	// ComposeTimeout is how long one run of the job that makes the ordinary object may take; a run cut short is resumed by the next.
	// Zero means DefaultComposeTimeout; at most the longest a job may run.
	ComposeTimeout time.Duration
	// RemoveTimeout is how long one run of the job that removes the parts of a growing object may take. Zero means
	// DefaultGrowRemoveTimeout; at most the longest a job may run.
	RemoveTimeout time.Duration
	// FollowRecheck is how often a follower waiting for more reads the row again when no signal came: the bound on how late a follower
	// on a server the signal does not reach learns of an append. Zero means DefaultFollowRecheck.
	FollowRecheck time.Duration
	// Waker carries the signal of an append to the followers waiting for it. Nil means a waker of this process only (NewLocalWaker).
	Waker Waker
	// Pacer paces the rechecks of followers. Nil means the machine's clock (wait.Real).
	Pacer wait.Pacer
}

// The defaults of growing objects.
const (
	DefaultLeaseTTL         = 2 * time.Minute
	DefaultIdleAfter        = 24 * time.Hour
	DefaultReserveStep      = 8 << 20
	DefaultMaxSegments      = 100_000
	DefaultComposeGrace     = 10 * time.Minute
	DefaultGrowCacheTTL     = time.Minute
	DefaultGrowCacheEntries = 10_000
	DefaultFollowRecheck    = 2 * time.Second
	// DefaultGrowCacheEntriesPerOrg is an Organization's share of the facts a server keeps of growing objects.
	DefaultGrowCacheEntriesPerOrg = 1_000
	DefaultGrowReadPage           = 200
	// DefaultMaxOpenUploads is how many uploads in parts an Organization may have open.
	DefaultMaxOpenUploads    = 1_000
	DefaultComposeTimeout    = time.Hour
	DefaultGrowRemoveTimeout = 10 * time.Minute
)

func (g *GrowConfig) defaults(c *Config) {
	set := func(d *time.Duration, v time.Duration) {
		if *d == 0 {
			*d = v
		}
	}
	set(&g.LeaseTTL, DefaultLeaseTTL)
	set(&g.IdleAfter, DefaultIdleAfter)
	set(&g.ComposeGrace, DefaultComposeGrace)
	set(&g.CacheTTL, DefaultGrowCacheTTL)
	set(&g.FollowRecheck, DefaultFollowRecheck)
	set(&g.ComposeTimeout, DefaultComposeTimeout)
	set(&g.RemoveTimeout, DefaultGrowRemoveTimeout)
	if g.CacheEntriesPerOrg == 0 {
		g.CacheEntriesPerOrg = DefaultGrowCacheEntriesPerOrg
	}
	if g.MaxOpenUploads == 0 {
		g.MaxOpenUploads = DefaultMaxOpenUploads
	}
	if g.ReadPage == 0 {
		g.ReadPage = DefaultGrowReadPage
	}
	if g.ReserveStep == 0 {
		g.ReserveStep = DefaultReserveStep
	}
	if g.MaxSegments == 0 {
		g.MaxSegments = DefaultMaxSegments
	}
	if g.MaxSegmentSize == 0 {
		g.MaxSegmentSize = c.MaxHostedPartSize
	}
	if g.CacheEntries == 0 {
		g.CacheEntries = DefaultGrowCacheEntries
	}
	if g.Waker == nil {
		g.Waker = NewLocalWaker()
	}
	if g.Pacer == nil {
		g.Pacer = wait.Real()
	}
}

// validate refuses settings of growing objects that cannot work.
func (g *GrowConfig) validate(c *Config) error {
	switch {
	case g.LeaseTTL < time.Second || g.IdleAfter < g.LeaseTTL || g.ComposeGrace < 0 || g.FollowRecheck < 10*time.Millisecond:
		return fmt.Errorf("%w: a growing object's lease is at least a second, its idle limit at least its lease, and a follower rechecks at most a hundred times a second", ErrInvalid)
	case g.ReserveStep < sealedSize(0) || g.MaxSegments < 1 || g.MaxSegmentSize < 1 || g.MaxSegmentSize > c.MaxHostedPartSize:
		return fmt.Errorf("%w: a growing object reserves at least %d bytes at a time and has parts of at most the hosted part limit", ErrInvalid, sealedSize(0))
	}
	return cmp.Or(g.validateWork(), g.validateKeys(c))
}

// validateWork checks what a server keeps of growing objects, the read page and the time of their jobs.
func (g *GrowConfig) validateWork() error {
	inJob := func(d time.Duration) bool { return d >= time.Minute && d <= jobs.MaxLongTimeout }
	switch {
	case g.CacheTTL < 0 || g.CacheTTL > MaxGrantTTL || g.CacheEntries < 1 || g.CacheEntriesPerOrg < 1 || g.CacheEntriesPerOrg > g.CacheEntries:
		return fmt.Errorf("%w: what a server keeps of growing objects lasts at most %v (the erasure fence counts on it), holds at least one, and an Organization's share is at most the whole", ErrInvalid, MaxGrantTTL)
	case g.ReadPage < 1 || !inJob(g.ComposeTimeout) || !inJob(g.RemoveTimeout):
		return fmt.Errorf("%w: a read of parts takes at least one, and the jobs of growing objects run at least a minute and at most %v", ErrInvalid, jobs.MaxLongTimeout)
	}
	return nil
}

// validateKeys holds what a server keeps of a growing object to the key service's shred bound: it includes the key its parts are
// sealed under, derived from the Organization's keys.
func (g *GrowConfig) validateKeys(c *Config) error {
	if c.Keys != nil && g.CacheTTL > c.Keys.ShredBound() {
		return fmt.Errorf("%w: what a server keeps of a growing object (%v) includes the key its parts are sealed under, so it lasts no longer than the key service keeps an Organization's keys (%v): a shredded Organization's keys would otherwise seal parts past that bound", ErrInvalid, g.CacheTTL, c.Keys.ShredBound())
	}
	return nil
}

// The defaults and bounds.
const (
	DefaultMaxObjects       = 10_000_000
	DefaultMaxBufferedBytes = 256 << 20
	// DefaultMaxUploadBufferBytes is the budget of memory for the parts of uploads that clients send in parts, across every request.
	DefaultMaxUploadBufferBytes = 512 << 20
	// uploadBufferOrgShare divides the budget into the most one Organization holds of it by default.
	uploadBufferOrgShare = 4
	// DefaultUploadBufferWait is how long a request waits for room in that budget.
	DefaultUploadBufferWait  = 2 * time.Second
	DefaultMaxPartSize       = 256 << 20
	DefaultMaxHostedPartSize = 16 << 20
	DefaultMaxObjectSize     = 1 << 40
	DefaultSessionTTL        = 24 * time.Hour
	MaxSessionTTL            = 7 * 24 * time.Hour
	DefaultGrantTTL          = 5 * time.Minute
	MaxGrantTTL              = time.Hour
	DefaultErasureDeadline   = 30 * 24 * time.Hour
	// MaxSweepInterval keeps the promise that the bytes of a deleted object are gone within its undo window and a day: the sweep
	// that finds what a lost job left runs at least this often.
	MaxSweepInterval         = 12 * time.Hour
	DefaultStoreTimeout      = 30 * time.Second
	DefaultSweepInterval     = time.Hour
	DefaultReconcileInterval = 24 * time.Hour
	DefaultReconcileMinAge   = 2 * time.Hour
	DefaultCompletePerGiB    = 30 * time.Second
	DefaultPartTimeout       = 10 * time.Minute
	// MaxPage is the most a listing returns.
	MaxPage = 500
	// SliceCount is how many slices an Organization's quota is split into.
	SliceCount = 8
)

func (c *Config) defaults() {
	if c.Logger == nil {
		c.Logger = slog.New(slog.DiscardHandler)
	}
	if len(c.Kinds) == 0 {
		c.Kinds = DefaultKinds()
	}
	set := func(d *time.Duration, v time.Duration) {
		if *d == 0 {
			*d = v
		}
	}
	set(&c.SessionTTL, DefaultSessionTTL)
	set(&c.GrantTTL, DefaultGrantTTL)
	set(&c.ErasureDeadline, DefaultErasureDeadline)
	set(&c.StoreTimeout, DefaultStoreTimeout)
	set(&c.PartTimeout, DefaultPartTimeout)
	set(&c.CompletePerGiB, DefaultCompletePerGiB)
	set(&c.SweepInterval, DefaultSweepInterval)
	set(&c.ReconcileInterval, DefaultReconcileInterval)
	set(&c.ReconcileMinAge, DefaultReconcileMinAge)
	if c.MinPartSize == 0 {
		c.MinPartSize = store.MinPartSize
	}
	if c.PartSize == 0 {
		c.PartSize = DefaultPartSize
	}
	if c.MaxObjectsPerOrg == 0 {
		c.MaxObjectsPerOrg = DefaultMaxObjects
	}
	for _, d := range []struct {
		v   *int64
		def int64
	}{{&c.MaxBufferedBytes, DefaultMaxBufferedBytes}, {&c.MaxUploadBufferBytes, DefaultMaxUploadBufferBytes}, {&c.MaxPartSize, DefaultMaxPartSize},
		{&c.MaxHostedPartSize, DefaultMaxHostedPartSize}, {&c.MaxObjectSize, DefaultMaxObjectSize}} {
		if *d.v == 0 {
			*d.v = d.def
		}
	}
	if c.UploadBufferWait == 0 {
		c.UploadBufferWait = DefaultUploadBufferWait
	}
	c.Grow.defaults(c)
	if c.MaxUploadBufferBytesPerOrg == 0 {
		c.MaxUploadBufferBytesPerOrg = max(c.MaxUploadBufferBytes/uploadBufferOrgShare, c.Grow.MaxSegmentSize)
	}
}

func (c *Config) validate() error {
	switch {
	case c.Stores == nil || c.Recorder == nil || c.Queue == nil || c.Clock == nil || c.Cell == nil:
		return fmt.Errorf("%w: Stores, Recorder, Queue, Clock and Cell are required", ErrInvalid)
	case c.PartSize%ChunkSize != 0 || c.PartSize < c.MinPartSize || c.MinPartSize < ChunkSize:
		return fmt.Errorf("%w: the part size %d must be a multiple of %d and at least the minimum part size %d", ErrInvalid, c.PartSize, ChunkSize, c.MinPartSize)
	case c.SessionTTL < time.Minute || c.SessionTTL > MaxSessionTTL:
		return fmt.Errorf("%w: the session lifetime %v is outside 1 minute .. %v", ErrInvalid, c.SessionTTL, MaxSessionTTL)
	case c.GrantTTL < time.Second || c.GrantTTL > MaxGrantTTL:
		return fmt.Errorf("%w: the URL lifetime %v is outside 1 second .. %v", ErrInvalid, c.GrantTTL, MaxGrantTTL)
	case c.SweepInterval < time.Minute || c.SweepInterval > MaxSweepInterval:
		return fmt.Errorf("%w: the sweep interval %v is outside 1 minute .. %v (bytes are gone within the undo window and a day only if the sweep is that frequent)", ErrInvalid, c.SweepInterval, MaxSweepInterval)
	}
	return cmp.Or(c.validateDefaultStore(), c.validateErasure(), c.validateLimits(), c.Grow.validate(c))
}

// validateDefaultStore refuses a default store nobody registered.
func (c *Config) validateDefaultStore() error {
	if _, ok := c.Stores.get(c.DefaultStore); c.DefaultStore != "" && !ok {
		return fmt.Errorf("%w: the default store %q is not registered", ErrInvalid, c.DefaultStore)
	}
	return nil
}

// validateErasure checks what the deletion of an Organization needs: the cell lists this part's participant, and the key
// service's when the part seals, and the deadline is past the fence.
func (c *Config) validateErasure() error {
	switch {
	case c.ErasureDeadline < time.Hour:
		return fmt.Errorf("%w: the erasure deadline %v is under an hour", ErrInvalid, c.ErasureDeadline)
	case !c.Cell.Participates(ParticipantName):
		return fmt.Errorf("%w: the cell does not list the participant of deletion %q (DeletionParticipant): an Organization it deleted would leave its bytes", ErrInvalid, ParticipantName)
	case c.Keys != nil && !c.Cell.Participates(crypt.ParticipantName):
		return fmt.Errorf("%w: the cell does not list the key service's participant of deletion %q: an Organization it deleted would keep its keys", ErrInvalid, crypt.ParticipantName)
	case c.erasureFence() >= c.ErasureDeadline:
		return fmt.Errorf("%w: the erasure deadline %v is not past the erasure fence %v", ErrInvalid, c.ErasureDeadline, c.erasureFence())
	}
	return nil
}

// validateLimits checks the sizes against each other: a part fits a hosted part, a hosted part fits the buffer budget and the
// store's limit, an object holds a part.
func (c *Config) validateLimits() error {
	if c.MaxObjectsPerOrg < 1 || c.MaxUploadBufferBytes < c.Grow.MaxSegmentSize || c.MaxUploadBufferBytesPerOrg < c.Grow.MaxSegmentSize || c.MaxUploadBufferBytesPerOrg > c.MaxUploadBufferBytes || c.UploadBufferWait < 0 || c.Grow.MaxOpenUploads < 1 || c.MaxBufferedBytes < c.MaxHostedPartSize+HeaderSize+TagSize || c.MaxHostedPartSize < c.PartSize ||
		c.MaxPartSize < c.MaxHostedPartSize || c.MaxPartSize > store.MaxPartBytes || c.MaxObjectSize < c.MaxPartSize {
		return fmt.Errorf("%w: the limits must be positive and satisfy part size <= hosted part limit <= part limit <= %d, part limit <= object limit, and one hosted part must fit the buffer budget, and a part of an upload an Organization's share of the upload budget", ErrInvalid, store.MaxPartBytes)
	}
	return nil
}

var errNilConfig = errors.New("blob: nil configuration")

// MaxStoreSkew is the most a store's clock may be from ours and still pass its self-check: a tenth of the longest URL lifetime. A
// signed URL is judged by the store's clock, so a URL can be honoured that much after our clock says it expired.
const MaxStoreSkew = MaxGrantTTL / 10

// serverSkew is what the fence allows for a server's clock, by which a URL's expiry is set, against the database's, by which the
// fence is judged.
const serverSkew = time.Minute

// fenceMargin is added to the longest store write the part can have started: the store skew the self-check accepts and the skew
// of a server against the database. With the defaults it is 7 minutes.
const fenceMargin = MaxStoreSkew + serverSkew

// erasureFence is how long after the erasure of an Organization begins a store write that started before it can still land under
// its prefix: the longer of a part sent by a signed URL issued just before (MaxGrantTTL, which every URL's lifetime is held under,
// and PartTimeout, the time a part is given to move) and the completion of the largest object (StoreTimeout and CompletePerGiB for
// each gibibyte of MaxObjectSize), an append to a growing object made from what a server kept in memory (Grow.CacheTTL, after which
// the server reads the row again through the door that refuses a deleted Organization, and PartTimeout), and fenceMargin. The
// erasure is done only after a pass over every store that begins at least this long after it began finds nothing. With the
// defaults it is 8 hours 40 minutes.
func (c *Config) erasureFence() time.Duration {
	return max(MaxGrantTTL+c.PartTimeout, c.Grow.CacheTTL+c.PartTimeout, c.completeTimeout(c.MaxObjectSize)) + fenceMargin
}

// completeTimeout is the time completing an upload of size bytes is allowed; see Service.completeTimeout.
func (c *Config) completeTimeout(size int64) time.Duration {
	return c.StoreTimeout + time.Duration(size>>30+1)*c.CompletePerGiB
}
