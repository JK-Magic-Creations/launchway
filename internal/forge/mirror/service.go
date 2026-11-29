package mirror

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jk-magic-creations/launchway/internal/forge"
	"github.com/jk-magic-creations/launchway/internal/forge/egress"
	"github.com/jk-magic-creations/launchway/internal/forge/storage"
	"github.com/jk-magic-creations/launchway/internal/forge/store"
	"github.com/jk-magic-creations/launchway/internal/gitexec"
	"github.com/jk-magic-creations/launchway/internal/metrics"
	istore "github.com/jk-magic-creations/launchway/internal/store"
)

// Managed are the ref namespaces a mirror keeps equal: branches, tags, notes,
// and the source's pull request refs, which are kept here under
// refs/imported/pull/ (read-only: refs/pull/ is this server's own, see
// refs.go). Other refs (Launchway's own) are never copied and never touched.
var Managed = []string{"refs/heads/", "refs/tags/", "refs/notes/", importedPullNS}

// Storage is what the service needs of the repository storage.
type Storage interface {
	Converge(ctx context.Context, repo string, o storage.ConvergeOptions) (storage.ConvergeResult, error)
	WithCache(ctx context.Context, repo string, fn func(gitDir string) error) error
	Generation(ctx context.Context, repo string) (int64, error)
	Refs(ctx context.Context, repo string) (map[string]string, error)
}

// Creator makes hosted repositories (the internal provider's Repositories).
type Creator interface {
	Create(ctx context.Context, r forge.NewRepository) (forge.Repository, error)
}

// SetCreator says how an import makes repositories.
func (s *Service) SetCreator(c Creator) { s.o.Creator = c }

// Options configure a Service.
type Options struct {
	// Server names this server (the holder of leases).
	Server string
	// Guard decides which addresses may be contacted; required.
	Guard *egress.Guard
	// MaxDuration is the longest one run may take (default 6h); IdleTimeout
	// is how long a transfer may make no progress (default 5m).
	MaxDuration, IdleTimeout time.Duration
	// Concurrent is how many mirrors run at once on this server (default 2).
	Concurrent int
	// BehindAfter is how long a push mirror may wait before it is "behind"
	// and an alert is raised (default 15m).
	BehindAfter time.Duration
	// Tick is how often due mirrors are looked for (default 10s).
	Tick time.Duration
	// Creator makes the repositories an import brings in.
	Creator Creator
	// EachBase runs fn once for each Organization with a context that carries it: the sync loop is the server's own
	// job, and walks the Organizations so that every mirror is listed, leased and run under its own. Nil (a test, or an
	// installation that has one Organization and says so): the loop runs under the context it was started with.
	EachBase func(ctx context.Context, fn func(ctx context.Context) error) error
	// Limits is the memory, CPU and file-size ceiling of every git process.
	Limits gitexec.Limits
	Now    func() time.Time
	Log    *slog.Logger
}

// Hosted is what a database must give the mirror service beside statements: the Git hosting rows of the wall, the way to
// name the Organization of a context, and the Organization whose server this is (the engine's Database does).
type Hosted interface {
	ForgeRows() *istore.Forge
	ScopeOf(ctx context.Context) istore.Scope
	LiveScope() istore.Scope
}

// Service runs mirrors.
type Service struct {
	db    store.DB
	rows  *istore.Forge
	scope func(ctx context.Context) istore.Scope
	live  func() istore.Scope
	cmu   sync.Mutex
	rot   atomic.Uint32
	conns map[istore.BaseID]forge.Connection // the connection of the hosting, by Organization
	st    *store.Store
	sto   Storage
	conn  forge.Connection
	o     Options
	wake  chan struct{}

	mu      sync.Mutex
	alerted map[string]bool
	// onChange is called after a sync changed a repository.
	onChange func(ctx context.Context, repoID string)
}

// New makes a service for the repositories of one connection.
func New(db store.DB, st *store.Store, sto Storage, conn forge.Connection, o Options) *Service {
	if o.Guard == nil {
		o.Guard, _ = egress.New(nil)
	}
	if o.MaxDuration <= 0 {
		o.MaxDuration = 6 * time.Hour
	}
	if o.IdleTimeout <= 0 {
		o.IdleTimeout = 5 * time.Minute
	}
	if o.Concurrent <= 0 {
		o.Concurrent = 2
	}
	if o.BehindAfter <= 0 {
		o.BehindAfter = 15 * time.Minute
	}
	if o.Tick <= 0 {
		o.Tick = 10 * time.Second
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Server == "" {
		o.Server = "server"
	}
	h, ok := db.(Hosted)
	if !ok {
		panic("the mirror service needs a database that hosts the Git hosting rows (the engine's Database does)")
	}
	svc := &Service{db: db, rows: h.ForgeRows(), scope: h.ScopeOf, live: h.LiveScope, conns: map[istore.BaseID]forge.Connection{}, st: st, sto: sto, conn: conn, o: o,
		wake: make(chan struct{}, 1), alerted: map[string]bool{}}
	svc.onChange = svc.Pushed
	return svc
}

func (s *Service) now() time.Time { return s.o.Now() }

// Guard is the egress guard the service applies.
func (s *Service) Guard() *egress.Guard { return s.o.Guard }

// connOf is the hosting's connection in the Organization the context belongs to: every Organization has its own, and the
// one the service was made with is the server's own Organization's.
func (s *Service) connOf(ctx context.Context) (forge.Connection, error) {
	sc := s.scope(ctx)
	if !sc.Valid() {
		return forge.Connection{}, fmt.Errorf("%w: connection %s", forge.ErrNotFound, s.conn.Name)
	}
	s.cmu.Lock()
	c, ok := s.conns[sc.ID()]
	s.cmu.Unlock()
	if ok {
		return c, nil
	}
	c, err := s.st.ConnectionByName(ctx, s.conn.Name)
	if err != nil {
		return forge.Connection{}, err
	}
	s.cmu.Lock()
	s.conns[sc.ID()] = c
	s.cmu.Unlock()
	return c, nil
}

// credentialAllowed says whether a credential reference may be used for a mirror of the Organization the context
// belongs to. A reference names a variable, a file or a sealed token of the server itself, which no Organization but the
// one the server runs on may name: another Organization's mirror would otherwise send the installation's own secrets
// (or another Organization's token) to an address of its choosing. Until credentials are kept per Organization, a mirror
// of any other Organization has none.
func (s *Service) credentialAllowed(ctx context.Context, ref forge.SecretRef) error {
	if ref.IsZero() || s.scope(ctx) == s.live() {
		return nil
	}
	return fmt.Errorf("%w: mirror: a credential names a variable, a file or a token of the server itself, which only the server's own Organization may use", forge.ErrInvalid)
}

func (s *Service) repoByPath(ctx context.Context, path string) (forge.Repository, error) {
	conn, err := s.connOf(ctx)
	if err != nil {
		return forge.Repository{}, fmt.Errorf("%w: repository %s", forge.ErrNotFound, path)
	}
	r, err := s.st.RepositoryByPath(ctx, conn.ID, path)
	if err != nil {
		return r, err
	}
	if store.InTrash(r) {
		return r, fmt.Errorf("%w: repository %s", forge.ErrNotFound, path)
	}
	return r, nil
}

func (s *Service) pathOf(ctx context.Context, repoID string) string {
	if r, err := s.st.Repository(ctx, repoID); err == nil {
		return r.Path
	}
	return repoID
}

// View describes one mirror.
func (s *Service) View(ctx context.Context, m Mirror) View { return s.view(m, s.pathOf(ctx, m.RepoID)) }

// Views lists the mirrors of a repository.
func (s *Service) Views(ctx context.Context, repoPath string) ([]View, error) {
	r, err := s.repoByPath(ctx, repoPath)
	if err != nil {
		return nil, err
	}
	ms, err := s.Of(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(ms))
	for _, m := range ms {
		out = append(out, s.view(m, r.Path))
	}
	return out, nil
}

// AllViews lists every mirror of every live repository.
func (s *Service) AllViews(ctx context.Context) ([]View, error) {
	ms, err := s.All(ctx)
	if err != nil {
		return nil, err
	}
	paths := map[string]string{}
	var out []View
	for _, m := range ms {
		p, ok := paths[m.RepoID]
		if !ok {
			r, err := s.st.Repository(ctx, m.RepoID)
			if err != nil || store.InTrash(r) {
				paths[m.RepoID] = ""
				continue
			}
			p = r.Path
			paths[m.RepoID] = p
		}
		if p != "" {
			out = append(out, s.view(m, p))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Repository < out[j].Repository })
	return out, nil
}

// SetPull makes a repository a pull mirror of an address, or changes the
// mirror it already is. A repository that has content of its own is never
// made a mirror: its content would be overwritten by whoever controls the
// address.
func (s *Service) SetPull(ctx context.Context, repoPath string, in Spec, by string) (Mirror, error) {
	r, err := s.repoByPath(ctx, repoPath)
	if err != nil {
		return Mirror{}, err
	}
	m, err := in.mirror(Pull, s.o.Guard.AllowFiles)
	if err != nil {
		return m, err
	}
	if err := s.o.Guard.Check(ctx, m.URL); err != nil {
		return m, fmt.Errorf("%w: mirror: %v", forge.ErrInvalid, err)
	}
	if err := s.credentialAllowed(ctx, m.Credential); err != nil {
		return m, err
	}
	m.RepoID, m.CreatedBy = r.ID, by
	if cur, err := s.PullOf(ctx, r.ID); err == nil {
		if err := s.rows.ChangePullMirror(s.scope(ctx), cur.ID, rowOf(m), ms(s.now())); err != nil {
			if errors.Is(err, istore.ErrConflict) {
				return m, fmt.Errorf("%w: this repository already has that mirror", forge.ErrExists)
			}
			return m, notFound(err, "mirror "+cur.ID)
		}
		s.kick()
		return s.Get(ctx, cur.ID)
	}
	if r.Mirror {
		return m, fmt.Errorf("%w: %s is a mirror already", forge.ErrExists, r.Path)
	}
	refs, err := s.sto.Refs(ctx, r.ID)
	if err != nil {
		return m, err
	}
	for n := range refs {
		if hasManaged(n) {
			return m, fmt.Errorf("%w: %s has branches or tags of its own. Mirroring it would replace them with whatever the address holds. Make a new repository for the mirror, or leave this one as it is", forge.ErrInvalid, r.Path)
		}
	}
	m, err = s.insert(ctx, m)
	if err != nil {
		return m, err
	}
	if err := s.st.SetMirror(ctx, r.ID, true); err != nil {
		return m, err
	}
	s.kick()
	return m, nil
}

func hasManaged(name string) bool {
	for _, p := range Managed {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// Update changes whether a mirror runs, how often, whether it prunes and, for
// a push mirror, whether it publishes releases (out may be nil).
func (s *Service) Update(ctx context.Context, id string, enabled *bool, interval *int64, prune *bool, out *OutsideChange) (Mirror, error) {
	m, err := s.Get(ctx, id)
	if err != nil {
		return m, err
	}
	if enabled != nil {
		m.Enabled = *enabled
	}
	if prune != nil {
		m.Prune = *prune
	}
	if out != nil && (out.PublishReleases != nil || out.OutsideAPI != nil) {
		if m.Direction != Push {
			return m, fmt.Errorf("%w: mirror: publish_releases and outside_api belong to a push mirror", forge.ErrInvalid)
		}
		if out.PublishReleases != nil {
			m.PublishReleases = *out.PublishReleases
		}
		if out.OutsideAPI != nil {
			if err := checkOutsideAPI(*out.OutsideAPI); err != nil {
				return m, fmt.Errorf("%w: mirror: %v", forge.ErrInvalid, err)
			}
			m.OutsideAPI = strings.TrimSpace(*out.OutsideAPI)
		}
	}
	if interval != nil {
		d := time.Duration(*interval) * time.Second
		if d < minInterval || d > maxInterval {
			return m, fmt.Errorf("%w: mirror: interval_seconds must be between 60 and %d", forge.ErrInvalid, int64(maxInterval/time.Second))
		}
		m.Interval = d
	}
	if err := s.rows.UpdateMirror(s.scope(ctx), rowOf(m), ms(s.now())); err != nil {
		return m, notFound(err, "mirror "+id)
	}
	s.kick()
	return s.Get(ctx, id)
}

// Remove deletes a push mirror. A pull mirror is ended with Promote, which is
// explicit about what it does to the repository.
func (s *Service) Remove(ctx context.Context, id string) (Mirror, error) {
	m, err := s.Get(ctx, id)
	if err != nil {
		return m, err
	}
	if m.Direction == Pull {
		return m, fmt.Errorf("%w: a pull mirror is ended by making the repository the primary (stop mirroring), which lets it take pushes", forge.ErrInvalid)
	}
	return m, notFound(s.rows.DeleteMirror(s.scope(ctx), id), "mirror "+id)
}

// Promote stops a repository being a mirror and makes it the primary: it
// takes pushes from now on, and the pull mirror is deleted. With syncFirst
// the mirror runs once more first, so the primary starts from everything the
// old primary had; if that run fails, nothing changes and the error is
// returned.
func (s *Service) Promote(ctx context.Context, repoPath string, syncFirst bool, by string) (Mirror, error) {
	r, err := s.repoByPath(ctx, repoPath)
	if err != nil {
		return Mirror{}, err
	}
	m, err := s.PullOf(ctx, r.ID)
	if err != nil {
		return m, err
	}
	if syncFirst {
		if _, err := s.SyncNow(ctx, m.ID); err != nil {
			return m, fmt.Errorf("the final sync failed, so the repository is still a mirror: %w", err)
		}
	}
	ok, err := s.claim(ctx, m.ID, 5*time.Minute)
	if err != nil {
		return m, err
	}
	if !ok {
		return m, ErrBusy
	}
	defer s.release(ctx, m.ID)
	if err := s.st.SetMirror(ctx, r.ID, false); err != nil {
		return m, err
	}
	if err := s.rows.DeleteMirror(s.scope(ctx), m.ID); err != nil {
		_ = s.st.SetMirror(ctx, r.ID, true)
		return m, err
	}
	s.event(ctx, r.ID, "mirror.promoted", "stopped mirroring "+m.URL+"; the repository is the primary", by)
	s.changed(ctx, r.ID) // its push mirrors now carry what the primary has
	return m, nil
}

// SyncNow runs one mirror now and returns it as it is afterwards. A failure
// of the run is the returned error as well as the mirror's last error.
func (s *Service) SyncNow(ctx context.Context, id string) (Mirror, error) {
	m, err := s.Get(ctx, id)
	if err != nil {
		return m, err
	}
	ok, err := s.claim(ctx, id, s.o.MaxDuration+time.Minute)
	if err != nil {
		return m, err
	}
	if !ok {
		return m, ErrBusy
	}
	defer s.release(ctx, id)
	runErr := s.run(ctx, m)
	m, err = s.Get(ctx, id)
	if err != nil {
		return m, err
	}
	return m, runErr
}

// event records something a mirror did in the connection's event log.
func (s *Service) event(ctx context.Context, repoID, kind, detail, outcome string) {
	conn, err := s.connOf(ctx)
	if err != nil {
		return
	}
	_ = s.st.AppendEvent(context.WithoutCancel(ctx), store.Event{Connection: conn.ID, Repository: repoID, Kind: forge.EventKind(kind), Outcome: outcome, Detail: detail})
}

func (s *Service) kick() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Start runs due mirrors until ctx ends, and raises the alert for a push
// mirror that has fallen behind.
// The returned channel is closed once it has stopped and no run is left.
func (s *Service) Start(ctx context.Context) <-chan struct{} {
	sem := make(chan struct{}, s.o.Concurrent)
	var wg sync.WaitGroup
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer wg.Wait()
		for {
			s.tick(ctx, sem, &wg)
			metrics.Worker("mirror")
			select {
			case <-ctx.Done():
				return
			case <-s.wake:
			case <-time.After(s.o.Tick):
			}
		}
	}()
	return done
}

// each runs fn for every Organization (EachBase) with a context that carries it; with none given, once under ctx.
func (s *Service) each(ctx context.Context, fn func(ctx context.Context) error) error {
	if s.o.EachBase == nil {
		return fn(ctx)
	}
	return s.o.EachBase(ctx, fn)
}

func (s *Service) tick(ctx context.Context, sem chan struct{}, wg *sync.WaitGroup) {
	if ctx.Err() != nil {
		return
	}
	// Every Organization's due mirrors are listed under that Organization's own context, and each is claimed and run under
	// the same one, so a mirror never acts for an Organization other than the one that holds it.
	type job struct {
		ctx context.Context
		m   Mirror
	}
	var queues [][]job
	if err := s.each(ctx, func(bctx context.Context) error {
		s.checkBehind(bctx)
		due, err := s.due(bctx, 50)
		if err != nil {
			s.o.Log.Warn("looking for mirrors that are due", "err", err)
			return nil
		}
		var q []job
		for _, m := range due {
			q = append(q, job{bctx, m})
		}
		if len(q) > 0 {
			queues = append(queues, q)
		}
		return nil
	}); err != nil {
		s.o.Log.Warn("walking the Organizations for mirrors that are due", "err", err)
	}
	// The Organization that goes first changes every tick, so that when the busy ones fill the slots the later ones are
	// not starved.
	if n := len(queues); n > 1 {
		k := int(s.rot.Add(1)) % n
		queues = append(queues[k:], queues[:k]...)
	}
	// One from each Organization in turn, so that one with many due mirrors does not keep the slots from the others.
	for round := 0; ; round++ {
		more := false
		for _, q := range queues {
			if round >= len(q) {
				continue
			}
			more = true
			j := q[round]
			select {
			case sem <- struct{}{}:
			default:
				return // all slots busy; the rest are picked up on the next tick
			}
			ok, err := s.claim(j.ctx, j.m.ID, s.o.MaxDuration+time.Minute)
			if err != nil || !ok {
				<-sem
				continue
			}
			wg.Add(1)
			go func() {
				defer func() { <-sem; wg.Done(); s.release(j.ctx, j.m.ID) }()
				_ = s.run(j.ctx, j.m)
			}()
		}
		if !more {
			return
		}
	}
}

// checkBehind raises an alert (a log line at warning level and an event in
// the connection's log, "mirror.behind") once when a mirror falls behind, and
// "mirror.recovered" when it catches up.
func (s *Service) checkBehind(ctx context.Context) {
	all, err := s.All(ctx)
	if err != nil {
		return
	}
	for _, m := range all {
		v := s.view(m, "")
		s.mu.Lock()
		was := s.alerted[m.ID]
		s.alerted[m.ID] = v.Behind
		s.mu.Unlock()
		switch {
		case v.Behind && !was:
			path := s.pathOf(ctx, m.RepoID)
			s.o.Log.Warn("a mirror is behind", "repository", path, "direction", m.Direction, "lag_seconds", v.LagSeconds, "error", m.LastError)
			s.event(ctx, m.RepoID, "mirror.behind", fmt.Sprintf("%s mirror of %s is %ds behind: %s", m.Direction, path, v.LagSeconds, m.LastError), "behind")
		case !v.Behind && was:
			path := s.pathOf(ctx, m.RepoID)
			s.o.Log.Info("a mirror caught up", "repository", path, "direction", m.Direction)
			s.event(ctx, m.RepoID, "mirror.recovered", fmt.Sprintf("%s mirror of %s caught up", m.Direction, path), "ok")
		}
	}
}

// backoff is how long to wait after the n-th failure in a row: a minute,
// doubling, at most an hour.
func backoff(n int) time.Duration {
	d := time.Minute
	for i := 1; i < n && d < time.Hour; i++ {
		d *= 2
	}
	return min(d, time.Hour)
}

// run runs one mirror, whose lease the caller holds, and records the result.
func (s *Service) run(ctx context.Context, m Mirror) error {
	ctx, cancel := context.WithTimeout(ctx, s.o.MaxDuration)
	defer cancel()
	started := s.now()
	if m.Direction == Push {
		gen, refs, err := s.runPush(ctx, m)
		s.finishPush(ctx, m, started, gen, refs, err)
		countMirror(err)
		return err
	}
	refs, err := s.runPull(ctx, m)
	s.finishPull(ctx, m, started, refs, err)
	countMirror(err)
	return err
}

func (s *Service) finishPull(ctx context.Context, m Mirror, started time.Time, refs int, err error) {
	ctx = context.WithoutCancel(ctx)
	now := s.now()
	if err == nil {
		uerr := s.rows.MirrorPullDone(s.scope(ctx), m.ID, StateOK, ms(started), ms(now), ms(now.Add(m.Interval)), refs)
		if uerr != nil {
			s.o.Log.Warn("recording a mirror's success", "mirror", m.ID, "err", uerr)
		}
		return
	}
	msg := s.clean(ctx, m, err.Error())
	uerr := s.rows.MirrorPullFailed(s.scope(ctx), m.ID, StateError, ms(started), msg, ms(now.Add(backoff(m.Failures+1))))
	if uerr != nil {
		s.o.Log.Warn("recording a mirror's failure", "mirror", m.ID, "err", uerr)
	}
	s.o.Log.Warn("a pull mirror failed", "repository", s.pathOf(ctx, m.RepoID), "error", msg)
}

// clean removes credentials from an error before it is kept or shown, and
// bounds its length.
func (s *Service) clean(ctx context.Context, m Mirror, msg string) string {
	msg = redactText(msg)
	if s.credentialAllowed(ctx, m.Credential) != nil {
		return msg
	}
	if tok, err := m.Credential.Resolve(); err == nil && len(tok) > 3 {
		msg = strings.ReplaceAll(msg, tok, "***")
	}
	msg = strings.TrimSpace(msg)
	if len(msg) > 800 {
		msg = msg[:800] + "…"
	}
	return msg
}

var errNotMirror = errors.New("this repository is not a mirror, so a sync will not write to it")

// countMirror counts a finished synchronisation in the metrics.
func countMirror(err error) {
	if err != nil {
		metrics.MirrorSyncs.Inc("error")
		return
	}
	metrics.MirrorSyncs.Inc("ok")
}
