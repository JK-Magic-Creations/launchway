package module

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/sealer"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// StartBudget is the time a module's Start may take.
const StartBudget = 5 * time.Second

// ErrStart means a module did not start: its Start failed or took too long, or what it bound does not match what it declared.
var ErrStart = errors.New("module: the module did not start")

// Kit is what a module is given when it starts: where it binds the handlers of what its manifest declares. It is the module's own
// (it binds under the module's name), and is of no use once Start has returned.
type Kit struct {
	name      string
	declare   Manifest
	api       *api.Registry
	jobs      *jobs.Registry
	enqueue   *Jobs
	signals   *Signals
	finders   *Lookups
	reporter  *Reports
	authz     api.UnitAuthorizer
	orgs      api.Organizations
	set       *Set
	places    *projects.Units
	// variables reads the Organization's variables; every module has it.
	variables *projects.Units
	graph     *graph.Units
	clock     clock.Clock
	logger    *slog.Logger
	bound     map[string]bool
	health    map[string]func(ctx context.Context) error
	settings  *Settings
	stations  *stations.Units
	sealer    *sealer.Units
	transport *transportBinding
	protocol  *api.ProtocolDecl
	closed    bool
	// blobs is the module's way to the bytes of its work (Kit.Blobs).
	blobs *Blobs
}

// API is where the module binds the handlers of its operations, with api.HandleOrg (and api.Handle, api.HandleStream): each is
// bound under the module's name, so its unit of work is the module's.
func (k *Kit) API() *api.Registry { return k.api }

// transportBinding is the one raw transport a module declares. Its decide and record functions run only in the short units the
// API transport door makes; the raw handler itself is supplied by the server's wiring and runs after the decide unit has ended.
type transportBinding struct {
	path     string
	routes   []string
	validate func(string) error
	decide   api.TransportDecide
	record   api.TransportRecord
	// judge, when the module gave one, judges the refs of a receive before Git runs.
	judge api.TransportJudge
}

// Transport declares the module's raw transport routes (for example info/refs, git-upload-pack and git-receive-pack) under a
// path such as /git/{org}/{name}. The path names an Organization and a repository by name; validate applies the module's name rule before any lookup. decide runs in a short read-only unit and answers with the repository's id, optimistic version and whether the request is allowed;
// its operation is "fetch" or "receive", and authorize asks the door whether the caller holds a permission. record, when given,
// runs in a short write unit after the raw transport reports refs a receive acknowledged. Neither unit is held while the raw
// transport streams. A module declares at most one transport.
func (k *Kit) Transport(path string, routes []string, validate func(string) error,
	decide func(context.Context, *work.Unit, string, string, func(context.Context, string) error) (uuid.UUID, int64, bool, error),
	record func(context.Context, *work.Unit, uuid.UUID, map[string]api.RefUpdate) error,
) error {
	switch {
	case k.closed:
		return fmt.Errorf("%w: module %s bound a transport after it started", ErrStart, k.name)
	case k.transport != nil:
		return fmt.Errorf("%w: module %s bound a transport twice", ErrStart, k.name)
	case validate == nil:
		return fmt.Errorf("%w: module %s bound a transport with no name validation", ErrStart, k.name)
	case decide == nil:
		return fmt.Errorf("%w: module %s bound a transport with no decide function", ErrStart, k.name)
	case len(routes) == 0:
		return fmt.Errorf("%w: module %s bound a transport with no routes", ErrStart, k.name)
	}
	k.transport = &transportBinding{path: path, routes: slices.Clone(routes), validate: validate, decide: decide, record: record}
	return nil
}

// TransportJudge gives the module's transport the judgement of a push before Git runs: it is asked, in a short read-only unit in the
// name of the pusher, with the refs the push asks to move, and it refuses the push, says Git must refuse a forced update, or names the
// rules that were bypassed (which the record of the push carries). It is asked after Transport and only for a receive; an error that is
// not a refusal refuses the push. Without it a push is not judged by the module.
func (k *Kit) TransportJudge(judge api.TransportJudge) error {
	switch {
	case k.closed:
		return fmt.Errorf("%w: module %s bound a judge after it started", ErrStart, k.name)
	case k.transport == nil:
		return fmt.Errorf("%w: module %s bound a judge with no transport", ErrStart, k.name)
	case judge == nil:
		return fmt.Errorf("%w: module %s bound no judge", ErrStart, k.name)
	}
	k.transport.judge = judge
	return nil
}

// Job binds the handler of a kind of job the module declared (not of the long form).
func (k *Kit) Job(kind string, h jobs.Handler, opts jobs.KindOptions) error {
	if err := k.declared(kind, false); err != nil {
		return err
	}
	return k.jobs.Register(k.name, kind, h, opts)
}

// JobLong binds the handler of a kind of job of the long form the module declared.
func (k *Kit) JobLong(kind string, h jobs.LongHandler, opts jobs.KindOptions) error {
	if err := k.declared(kind, true); err != nil {
		return err
	}
	return k.jobs.RegisterLong(k.name, kind, h, opts)
}

func (k *Kit) declared(kind string, long bool) error {
	if k.closed {
		return fmt.Errorf("%w: module %s bound kind %s after it started", ErrStart, k.name, kind)
	}
	i := slices.IndexFunc(k.declare.Jobs, func(j JobKind) bool { return j.Kind == kind })
	switch {
	case i < 0:
		return fmt.Errorf("%w: module %s binds kind %s, which its manifest does not declare", ErrStart, k.name, kind)
	case k.declare.Jobs[i].Long != long:
		return fmt.Errorf("%w: module %s binds kind %s in the other form than its manifest declares", ErrStart, k.name, kind)
	}
	k.bound[kind] = true
	return nil
}

// Jobs is how the module enqueues its own jobs: in the transaction of its unit of work, for the unit's Organization, claimed
// only when the unit commits and gone if it does not. It enqueues only the kinds the module's manifest declares (Manifest.Jobs);
// any other kind, another module's or a kernel part's or one the module made up, is refused with jobs.ErrInvalid. The queue runs
// once the server is up: enqueue from a handler or a job, not from Start (jobs.ErrNoQueue). Nil when the server gave no queue.
func (k *Kit) Jobs() *Jobs { return k.enqueue }

// newJobs is the enqueuer of a module: made once, when the module's kit is, from the kinds its manifest declares. Nil with no queue.
func newJobs(man Manifest, queue *jobs.Units) *Jobs {
	if queue == nil {
		return nil
	}
	kinds := make(map[string]bool, len(man.Jobs))
	for _, j := range man.Jobs {
		kinds[j.Kind] = true
	}
	return &Jobs{module: man.Name, kinds: kinds, queue: queue}
}

// Jobs enqueues the jobs of one module's declared kinds. A module is given it by Kit.Jobs and holds no other way to the queue.
type Jobs struct {
	module string
	kinds  map[string]bool
	queue  *jobs.Units
}

// EnqueueFor adds a job of kind to the queue of the unit's Organization, in the unit's transaction (see jobs.Units.EnqueueFor).
// The kind must be one the module declared, and the unit must be the module's own.
func (j *Jobs) EnqueueFor(ctx context.Context, u *work.Unit, kind string, payload any, opts ...jobs.Option) (jobs.JobID, error) {
	if !j.kinds[kind] || u.Module() != j.module {
		return jobs.JobID{}, fmt.Errorf("%w: kind %q is not a job kind module %q declared", jobs.ErrInvalid, kind, j.module)
	}
	return j.queue.EnqueueFor(ctx, u, kind, payload, opts...)
}

// Health binds a health check the module declared. A check that fails makes the server not ready.
func (k *Kit) Health(name string, check func(ctx context.Context) error) error {
	switch {
	case k.closed:
		return fmt.Errorf("%w: module %s bound health check %s after it started", ErrStart, k.name, name)
	case !slices.Contains(k.declare.Health, name):
		return fmt.Errorf("%w: module %s binds health check %s, which its manifest does not declare", ErrStart, k.name, name)
	case check == nil || k.health[name] != nil:
		return fmt.Errorf("%w: module %s binds health check %s twice or with no check", ErrStart, k.name, name)
	}
	k.health[name] = check
	return nil
}

// Settings are the module's settings, read at run time in a unit of work of the module. The module keeps them from its start.
func (k *Kit) Settings() *Settings { return k.settings }

// Projects is the register of resources: where the module places, moves and removes the resources of the kinds it declared,
// with its unit of work. Nil for a module that declared none.
func (k *Kit) Projects() *projects.Units { return k.places }

// Stations queues the module's work for Stations and finishes it, in the module's units of work (stations.Units). It is nil when the
// server gives none.
func (k *Kit) Stations() *stations.Units { return k.stations }

// Blobs is the module's way to the objects the Stations of its items write and to the reading of its stored objects (Blobs). It is nil
// when the server gives none.
func (k *Kit) Blobs() *Blobs { return k.blobs }

// Migrated says whether the database has had the module's own migration of the name, without its number and extension, such as
// contract_reruns. What an older build would get wrong waits for a removing migration, which the operator runs once every server of that
// build has stopped. It reads in the unit's transaction. A name that no migration of the module has is an error.
func (k *Kit) Migrated(ctx context.Context, u *work.Unit, name string) (bool, error) {
	if !k.declare.Migrations.has(name) {
		return false, fmt.Errorf("module: %s has no migration named %q", k.name, name)
	}
	return work.Migrated(ctx, u, k.name, name)
}

// Clock is the kernel's clock.
func (k *Kit) Clock() clock.Clock { return k.clock }

// Logger is the server's logger, with the module's name.
func (k *Kit) Logger() *slog.Logger { return k.logger }

// Deps are what the kernel gives the set of modules when they start.
type Deps struct {
	// Jobs is the registry of kinds of the server's job queue.
	Jobs *jobs.Registry
	// Queue is the module's way to enqueue its own jobs (Kit.Jobs); it may be a queue the server makes after the modules start
	// (jobs.Late). Nil gives a module no way to enqueue, and Kit.Jobs is then nil.
	Queue *jobs.Units
	Clock clock.Clock
	// Logger is the server's logger.
	Logger *slog.Logger
	// Projects is the register of resources, given to the modules that declare kinds of resource; a set with such a module does not
	// start without it.
	Projects *projects.Units
	// Graph is the software graph, given to the modules that declare kinds of it (Manifest.Graph) or need a module that does; a set
	// with a module that declares kinds does not start without it.
	Graph *graph.Graph
	// StartBudget is the time each module's Start may take; zero is StartBudget.
	StartBudget time.Duration
	// Stations is the queue of station items as the modules use it; nil when the server has none.
	Stations *stations.Units
	// Blobs is the module's way to the bytes of its work; nil when the server has none.
	Blobs *Blobs
	// Authorizer is the server's way to ask whether an actor holds a permission (Kit.Authorize); it may be a LateAuthorizer. Nil gives a
	// module no way to ask.
	Authorizer api.UnitAuthorizer
	// Organizations finds the Organization of a unit by its slug, which Kit.Authorize needs to ask the Authorizer about it.
	Organizations api.Organizations
	// Crypt is the key service, given to the modules that declare sealed columns; a set with such a module does not start without it.
	Crypt *crypt.Service
}

// Started is a set of modules that started: what the API part serves and the checks of readiness.
type Started struct {
	api        []api.Module
	ready      []api.ReadyCheck
	transports map[string]transportBinding
	finders    map[string]*Lookups
	protocols  []ProtocolDoor
	reporters  map[string]*Reports
}

// API are the modules as the API part takes them: name, contract part and the handlers each bound.
func (s *Started) API() []api.Module { return slices.Clone(s.api) }

// Ready are the modules' health checks, named module/check, for the server's readiness.
func (s *Started) Ready() []api.ReadyCheck { return slices.Clone(s.ready) }

// Transport returns the raw transport the named module declared. The server's wiring uses it to make an API transport door; a
// module never receives the raw handler or a transaction outside the two short units.
func (s *Started) Transport(name string) (string, []string, func(string) error, api.TransportDecide, api.TransportRecord, bool) {
	b, ok := s.transports[name]
	return b.path, slices.Clone(b.routes), b.validate, b.decide, b.record, ok
}

// TransportJudge returns the judge of pushes the named module declared, or nil when it declared none.
func (s *Started) TransportJudge(name string) api.TransportJudge { return s.transports[name].judge }

// keepTransport keeps the transport a module bound, if it bound one.
func (s *Started) keepTransport(module string, bound *transportBinding) {
	if bound != nil {
		s.transports[module] = *bound
	}
}

// Start starts the modules in their order, each with its own kit and within StartBudget, and checks that each bound a handler for
// every kind of job and every health check it declared (the operations of its contract are checked by the API part when the
// server is made: one with no handler, or a handler of another module, does not start). It returns at the first module that fails.
func (s *Set) Start(ctx context.Context, d Deps) (*Started, error) {
	if d.Jobs == nil || d.Clock == nil || d.Logger == nil {
		return nil, fmt.Errorf("%w: the kernel gave no job registry, clock or logger", ErrStart)
	}
	budget := d.StartBudget
	if budget <= 0 {
		budget = StartBudget
	}
	out := &Started{transports: map[string]transportBinding{}, finders: map[string]*Lookups{}, reporters: map[string]*Reports{}}
	for i, m := range s.mods {
		man := s.manifests[i]
		if len(man.Resources) > 0 && d.Projects == nil {
			return nil, fmt.Errorf("%w: module %s declares kinds of resource and the kernel gave no register of them", ErrStart, man.Name)
		}
		var places *projects.Units
		if len(man.Resources) > 0 {
			places = d.Projects
		}
		forms, doors, err := doorsFor(d, man)
		if err != nil {
			return nil, err
		}
		k := &Kit{
			name: man.Name, declare: man, api: api.RegistryFor(api.NewRegistry(), man.Name), jobs: d.Jobs, enqueue: newJobs(man, d.Queue), signals: newSignals(man, s.subscribers(), d.Queue), finders: s.newLookups(man), reporter: s.newReports(man), set: s, authz: d.Authorizer, orgs: d.Organizations, clock: d.Clock, places: places, variables: d.Projects, graph: doors,
			logger: d.Logger.With(slog.String("module", man.Name)), bound: map[string]bool{}, health: map[string]func(context.Context) error{},
			settings: s.Settings(man.Name), stations: d.Stations, sealer: forms,
		}
		k.blobs = d.Blobs
		sctx, cancel := context.WithTimeout(ctx, budget)
		err = m.Start(sctx, k)
		late := sctx.Err() != nil
		cancel()
		k.closed = true
		switch {
		case err != nil:
			return nil, fmt.Errorf("%w: module %s: %w", ErrStart, man.Name, err)
		case late:
			return nil, fmt.Errorf("%w: module %s took more than %s to start", ErrStart, man.Name, budget)
		}
		if err = k.complete(); err != nil {
			return nil, err
		}
		out.finders[man.Name] = k.finders
		out.reporters[man.Name] = k.reporter
		out.keepTransport(man.Name, k.transport)
		if err = out.admitProtocol(man.Name, k.protocol); err != nil {
			return nil, err
		}
		out.api = append(out.api, bound{name: man.Name, fragment: contract.Fragment{Name: man.Name, Data: man.Contract}, reg: k.api})
		for _, h := range man.Health {
			check := k.health[h]
			out.ready = append(out.ready, api.ReadyCheck{Name: man.Name + "/" + h, Check: check})
		}
	}
	return out, nil
}

// complete refuses a module that left a declared kind of job or health check without its handler.
func (k *Kit) complete() error {
	if err := errors.Join(k.completeLookups(), k.completeReports()); err != nil {
		return err
	}
	for _, j := range k.declare.Jobs {
		if !k.bound[j.Kind] {
			return fmt.Errorf("%w: module %s declares kind %s and bound no handler for it", ErrStart, k.name, j.Kind)
		}
	}
	for _, h := range k.declare.Health {
		if k.health[h] == nil {
			return fmt.Errorf("%w: module %s declares health check %s and bound no check for it", ErrStart, k.name, h)
		}
	}
	return nil
}

// bound is a started module as the API part takes it.
type bound struct {
	name     string
	fragment contract.Fragment
	reg      *api.Registry
}

func (b bound) Name() string                   { return b.name }
func (b bound) Contract() contract.Fragment    { return b.fragment }
func (b bound) Register(r *api.Registry) error { return api.Adopt(r, b.reg) }

// DeclareKinds declares the modules' kinds of entry in the ledger's catalogue.
func (s *Set) DeclareKinds(r *entry.Registry) error {
	for _, m := range s.manifests {
		if err := r.Declare(m.Name, m.Records...); err != nil {
			return fmt.Errorf("module %s: %w", m.Name, err)
		}
	}
	return nil
}

// Bookkeeping is every table declared bookkeeping: the kernel's own (work.KernelBookkeeping) and the modules'. The end check of units of work is
// made from it (work.NewChecker).
func (s *Set) Bookkeeping() []work.Bookkeeping {
	out := work.KernelBookkeeping()
	for _, m := range s.manifests {
		out = append(out, m.Bookkeeping...)
	}
	return out
}

// Participants are the modules' parts in the deletion of an Organization, in the order they erase: a module before every module
// it needs (the reverse of the start order). The cell puts the key service before them and blob storage after.
func (s *Set) Participants(clk clock.Clock) []tenancy.Participant {
	var out []tenancy.Participant
	for i := len(s.manifests) - 1; i >= 0; i-- {
		if p := s.manifests[i].Participant; p != nil {
			out = append(out, work.Participate(s.manifests[i].Name, p, clk))
		}
	}
	return out
}

// ResourceKinds are the modules' kinds of resource, by module.
func (s *Set) ResourceKinds() map[string][]projects.KindDecl {
	out := map[string][]projects.KindDecl{}
	for _, m := range s.manifests {
		if len(m.Resources) > 0 {
			out[m.Name] = slices.Clone(m.Resources)
		}
	}
	return out
}

// PlaceJobs are the modules' jobs that place what has no place (Manifest.PlaceJob).
func (s *Set) PlaceJobs() []string {
	var out []string
	for _, m := range s.manifests {
		if m.PlaceJob != "" {
			out = append(out, m.PlaceJob)
		}
	}
	return out
}

// BlobKinds are the modules' kinds of stored object.
func (s *Set) BlobKinds() []blob.KindDecl {
	var out []blob.KindDecl
	for _, m := range s.manifests {
		out = append(out, m.Blobs...)
	}
	return out
}
