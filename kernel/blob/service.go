package blob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Service is the blob part. It holds no state of an Organization: everything it knows is in the database and the stores.
type Service struct {
	health health
	cfg    Config
	kinds  kinds
	// buffered is how many bytes the buffers of parts being sealed hold now.
	buffered atomic.Int64
	// uploadBuffers is the budget of memory for the parts of uploads that clients send in parts (Config.MaxUploadBufferBytes).
	uploadBuffers *budget
	// uses is the book of reads whose last-use times are not yet written.
	uses useBook
	// grow keeps what this server knows of growing objects (growcache.go).
	grow *growCache
	// txs counts the transactions the part opened through tx: what the measure of an append's round trips reads.
	txs atomic.Int64
}

// New makes the part. It refuses a configuration that cannot work (see Config).
func New(cfg *Config) (*Service, error) {
	if cfg == nil {
		return nil, errNilConfig
	}
	c := *cfg
	c.defaults()
	if err := c.validate(); err != nil {
		return nil, err
	}
	k, err := newKinds(c.Kinds)
	if err != nil {
		return nil, err
	}
	return &Service{cfg: c, kinds: k, uploadBuffers: newBudget(c.MaxUploadBufferBytes, c.MaxUploadBufferBytesPerOrg), grow: newGrowCache(c.Grow.CacheTTL, c.Grow.CacheEntries, c.Grow.CacheEntriesPerOrg)}, nil
}

// ErasureFence is how long after the erasure of an Organization begins a store write that began before it can still land under its
// prefix: the longer of a part sent by a signed URL issued just before (MaxGrantTTL and Config.PartTimeout) and the completion of an
// object of Config.MaxObjectSize (Config.StoreTimeout and Config.CompletePerGiB for each gibibyte), and a margin for the clocks:
// MaxStoreSkew, the store skew the self-check accepts, and a minute for a server against the database. Erase is done only after a
// pass over every store made this long after the erasure began finds nothing, judged by the database's clock. With the defaults it
// is 8 hours and 40 minutes; Config.ErasureDeadline must exceed it.
func (s *Service) ErasureFence() time.Duration { return s.cfg.erasureFence() }

// Transactions is how many transactions the part has opened for requests and jobs since it was made: the measure of what an
// operation costs the database (an append on a server that has its object warm is one).
func (s *Service) Transactions() int64 { return s.txs.Load() }

// now is the part's time.
func (s *Service) now() time.Time { return s.cfg.Clock.Now() }

// tx runs fn in a transaction bound to the Organization of the scope. ro says it only reads.
func (s *Service) tx(ctx context.Context, scope tenancy.Scope, ro bool, fn func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error) error {
	s.txs.Add(1)
	return tenancy.InOrg(ctx, scope, tenancy.Options{ReadOnly: ro}, func(ctx context.Context, tx tenancy.Tx) error {
		return fn(ctx, blobdb.New(tx), tx)
	})
}

// notFound turns the database's "no row" into ErrNotFound.
func notFound(err error) error {
	if tenancy.IsNoRows(err) {
		return ErrNotFound
	}
	return err
}

// enqueue adds a job to the transaction.
func (s *Service) enqueue(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string, payload any, opts ...jobOption) error {
	_, err := s.cfg.Queue.Enqueue(ctx, tx, scope, kind, payload, append(opts, unlimitedAttempts())...)
	return err
}

// storeKey is where the bytes of an object are: made of the Organization, the declared kind and the id of the object, and of
// nothing a caller says.
func storeKey(org uuid.UUID, kind string, id uuid.UUID) string {
	h := fmt.Sprintf("%x", id[:])
	return fmt.Sprintf("%s/%s/%s/%s", org, kind, h[len(h)-2:], h)
}

// attemptKey is the key of one making of a growing object into an ordinary one: the object's key and an id of this making. A key
// is written by one session only, so whatever cleans up after a session that was given up, however late it runs, can delete no
// byte of the object a later session made.
func attemptKey(org uuid.UUID, kind string, id uuid.UUID) (string, error) {
	attempt, err := newID()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%x", storeKey(org, kind, id), attempt[:]), nil
}

// plainKey is a key without the id of the making after it (attemptKey): the key of the object's id.
func plainKey(key string) string {
	at := strings.LastIndex(key, "/") + 1
	name, _, _ := strings.Cut(key[at:], "-")
	return key[:at] + name
}

// newID makes an id for a row.
func newID() (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("making an id: %w", err)
	}
	return id, nil
}

// storeCall runs one call to a store with a deadline.
func storeCall[T any](ctx context.Context, d time.Duration, fn func(ctx context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	return fn(ctx)
}

// storeDo is storeCall for a call that returns only an error.
func storeDo(ctx context.Context, d time.Duration, fn func(ctx context.Context) error) error {
	_, err := storeCall(ctx, d, func(ctx context.Context) (struct{}, error) { return struct{}{}, fn(ctx) })
	return err
}

// Holder is the record that refers to an object or holds it: a kind of record (a name from the code of the part that keeps it) and
// its id.
type Holder struct {
	Name string
	ID   uuid.UUID
}

func (h Holder) valid() error {
	if h.ID == uuid.Nil || !holderName.MatchString(h.Name) {
		return fmt.Errorf("%w: a holder needs a name from code (1-64 lower-case letters, digits and '_', '.', '-', starting with a letter) and an id", ErrInvalid)
	}
	return nil
}

// holderName is the grammar of the name of a kind of record: a name from the code of a part, never text a customer wrote.
var holderName = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)

var errBadState = errors.New("blob: the row is in a state this code does not know")

// errorsIs is errors.Is.
func errorsIs(err, target error) bool { return errors.Is(err, target) }

// idPayload is the payload of the jobs that work on one object or session.
type idPayload struct {
	ID uuid.UUID `json:"id"`
}

// The kinds of job.
const (
	jobFold      = "blob.fold"
	jobExpire    = "blob.expire"
	jobCollect   = "blob.collect"
	jobRemove    = "blob.remove"
	jobSweep     = "blob.sweep"
	jobRecheck   = "blob.recheck"
	jobReconcile = "blob.reconcile"
	jobVerify    = "blob.verify"
	// jobRelease reads a quarantined object again and puts it back if it is right.
	jobRelease = "blob.release"
	// jobCompose makes the ordinary object of a committed growing object; jobRemoveGrowing removes the parts of one that was composed
	// or abandoned.
	jobCompose       = "blob.compose"
	jobRemoveGrowing = "blob.growing.remove"
)

// The states of an object (the column).
const (
	objLive       = "live"
	objTombstoned = "tombstoned"
	objRemoving   = "removing"
)

// RunJob runs one of the part's jobs directly, for the Organization of the scope: what an operator does to push a stuck job, and
// what the tests do to run the work at a moment of their choosing. The job server runs the same code from the queue.
func (s *Service) RunJob(ctx context.Context, scope tenancy.Scope, kind string, payload []byte) error {
	switch kind {
	case jobFold:
		return s.fold(ctx, scope)
	case jobCollect:
		return s.collect(ctx, scope)
	case jobSweep:
		return s.sweep(ctx, scope)
	case jobRecheck:
		return s.recheck(ctx, scope, payload)
	case jobReconcile:
		return s.reconcile(ctx, scope, payload)
	case jobVerify:
		return s.verifyJob(ctx, scope)
	case jobExpire, jobRemove, jobCompose, jobRemoveGrowing, jobRelease:
		var p idPayload
		if err := json.Unmarshal(payload, &p); err != nil {
			return fmt.Errorf("%w: reading the payload: %w", ErrInvalid, err)
		}
		switch kind {
		case jobExpire:
			return s.expire(ctx, scope, p.ID)
		case jobCompose:
			return s.composeOrQuarantine(ctx, scope, p.ID)
		case jobRemoveGrowing:
			return s.removeGrowing(ctx, scope, p.ID)
		case jobRelease:
			return s.releaseQuarantine(ctx, scope, p.ID)
		}
		return s.remove(ctx, scope, p.ID)
	}
	return fmt.Errorf("%w: %q is not a job of this part", ErrInvalid, kind)
}

// The names of the jobs, for RunJob.
const (
	JobFold      = jobFold
	JobExpire    = jobExpire
	JobCollect   = jobCollect
	JobRemove    = jobRemove
	JobSweep     = jobSweep
	JobRecheck   = jobRecheck
	JobReconcile = jobReconcile
	JobVerify    = jobVerify
	JobRelease   = jobRelease
	JobCompose   = jobCompose
	// JobRemoveGrowing is the removal of the parts of a growing object.
	JobRemoveGrowing = jobRemoveGrowing
)

// StoreKey is the key of an object's bytes in its store: a function of the Organization, the kind and the id of the object, so a
// store behind the customer's agent, which holds the bytes under the key it is given, and a test that plays a store, can say where
// an object is without asking.
func StoreKey(org uuid.UUID, kind string, id uuid.UUID) string { return storeKey(org, kind, id) }
