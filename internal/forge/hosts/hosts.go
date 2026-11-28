// Package hosts is the connection to a Git host Launchway does not host: the
// service behind "keep your code on another host". A connection holds a
// narrow credential by reference; a Flight (a project) is attached to one
// repository on it; and through the connection Launchway checks out, reports
// commit statuses and a pull request summary, cuts tags and releases, and
// commits files. Every write is audited by the caller with the connection and
// the acting person or run. The calls themselves are the provider's
// (internal/forge/providers/github); this package owns the rows, the
// allow-list, the webhook intake and the per-Flight switches.
package hosts

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/forge"
	"github.com/jk-magic-creations/launchway/internal/forge/egress"
	"github.com/jk-magic-creations/launchway/internal/forge/store"
	engstore "github.com/jk-magic-creations/launchway/internal/store"
)

// ErrNotAttached is wrapped (with forge.ErrNotFound) when a project has no outside repository.
var ErrNotAttached = errors.New("not attached")

// FlightStore keeps which project is attached to which repository, the
// report switches and the summary comment keys (the engine implements it).
type FlightStore interface {
	PutOutsideFlight(project, connection, repo string) error
	DeleteOutsideFlight(project string) (bool, error)
	SetOutsideReports(project string, statuses, comment bool) error
	OutsideFlightOf(project string) (engstore.FlightRow, bool, error)
	OutsideFlightsOfRepository(connection, repo string) ([]engstore.FlightRow, error)
	OutsideFlightsOfConnection(connection string) ([]engstore.FlightRow, error)
	OutsideSummaryComment(project string, number int) (string, error)
	OutsideLastDelivery(ctx context.Context, connection string) (int64, bool, error)
	PutOutsideSummaryComment(project string, number int, key string) error
}

// Service is the connections and the Flights attached to them.
type Service struct {
	// PublicURL is the address people open Launchway at; links in reports use it.
	PublicURL string
	// HookCap is the webhook calls a connection accepts a minute; 0 is DefaultHookCap.
	HookCap   int
	hookMu    sync.Mutex
	hookWin   *time.Time
	hookN     map[string]int
	lastPrune time.Time
	st        *store.Store
	fl        FlightStore
	guard     *egress.Guard
	now       func() time.Time
	// denied remembers repositories whose host refused a commit status (see fallback.go).
	denied sync.Map
	// hookSeal seals the secrets of the webhooks made on the hosts (see hooks.go).
	hookSeal engstore.HookSealer
	// Jitter is the longest random wait before a scheduled call to a host (0: none; New sets a few hundred milliseconds).
	Jitter time.Duration
}

// New makes the service. The guard is the installation's egress allow-list
// (forge.mirror_allow): a connection whose host is internal is refused unless
// it is listed there.
func New(db store.DB, fl FlightStore, g *egress.Guard) *Service {
	if g == nil {
		g, _ = egress.New(nil)
	}
	return &Service{st: store.New(db), fl: fl, guard: g, now: time.Now, Jitter: 400 * time.Millisecond}
}

// SetClock replaces the clock; for tests.
func (s *Service) SetClock(now func() time.Time) { s.now = now; s.st.SetClock(now) }

// Store returns the underlying store (delivery de-duplication).
func (s *Service) Store() *store.Store { return s.st }

// View is a connection as the API shows it: never the credential, only where it is read from.
type View struct {
	Name          string             `json:"name"`
	Kind          string             `json:"kind"`
	BaseURL       string             `json:"base_url,omitempty"`
	UploadURL     string             `json:"upload_url,omitempty"`
	Credential    string             `json:"credential"`
	WebhookSecret string             `json:"webhook_secret,omitempty"`
	AuthKind      string             `json:"auth_kind"`
	Owners        []string           `json:"owners,omitempty"`
	Enabled       bool               `json:"enabled"`
	Capabilities  forge.Capabilities `json:"capabilities"`
	// Additions is what the host offers beyond the built-in forge.
	Additions []forge.Addition `json:"additions,omitempty"`
}

func (s *Service) view(c forge.Connection) View {
	v := View{Name: c.Name, Kind: string(c.Kind), BaseURL: c.BaseURL, UploadURL: c.UploadURL, Credential: c.Credential.String(),
		WebhookSecret: c.WebhookSecret.String(), AuthKind: c.AuthKind, Owners: c.Owners, Enabled: c.Enabled}
	if v.AuthKind == "" {
		v.AuthKind = "token"
	}
	if p, err := s.newProvider(c); err == nil {
		v.Capabilities = p.Capabilities()
		v.Additions = p.Additions()
	}
	return v
}

// AddInput is a request to connect a host.
type AddInput struct {
	Name          string          `json:"name"`
	Kind          forge.Kind      `json:"kind"`
	BaseURL       string          `json:"base_url,omitempty"`
	UploadURL     string          `json:"upload_url,omitempty"`
	Credential    forge.SecretRef `json:"credential"`
	WebhookSecret forge.SecretRef `json:"webhook_secret,omitzero"`
	Owners        []string        `json:"owners,omitempty"`
}

// Add records a connection. The credential is a reference that must resolve
// now: a connection that cannot read its own token is refused with a message
// that names the reference, never the value.
func (s *Service) Add(ctx context.Context, in AddInput, by string) (View, error) {
	e, ok := entryOf(in.Kind)
	if !ok {
		return View{}, fmt.Errorf("%w: a connection to keep code on is of kind %s, not %q", forge.ErrInvalid, kindNames(), in.Kind)
	}
	if in.Credential.IsZero() {
		return View{}, fmt.Errorf("%w: connection: a credential reference is required (credential.env, credential.file or sealed:NAME)", forge.ErrInvalid)
	}
	c := forge.Connection{Name: in.Name, Kind: in.Kind, BaseURL: in.BaseURL, UploadURL: in.UploadURL, Credential: in.Credential,
		WebhookSecret: in.WebhookSecret, Owners: in.Owners, AuthKind: "token", Events: forge.EventsWebhook, Enabled: true}
	if err := c.Validate(); err != nil {
		return View{}, err
	}
	urls, err := e.Endpoints(c)
	if err != nil {
		return View{}, fmt.Errorf("%w: connection: %v", forge.ErrInvalid, err)
	}
	for _, u := range urls {
		if err := s.guard.Check(ctx, u); err != nil {
			return View{}, fmt.Errorf("%w: connection: %v", forge.ErrInvalid, err)
		}
	}
	if _, err := in.Credential.Resolve(); err != nil {
		return View{}, fmt.Errorf("%w: connection: %v", forge.ErrInvalid, err)
	}
	made, err := s.st.CreateConnection(ctx, c, by)
	if err != nil {
		return View{}, err
	}
	return s.view(made), nil
}

// isOurs says a connection is one of the outside hosts this service serves: its kind is registered. The one
// exception is the watcher's own internal connection (store.PlainConnectionName), which has the kind plain and
// no base address or credential: it is what a Flight that watches a bare Git address belongs to, not a host.
func isOurs(c forge.Connection) bool {
	if c.Name == store.PlainConnectionName {
		return false
	}
	_, ok := entryOf(c.Kind)
	return ok
}

// List lists the connections of this service.
func (s *Service) List(ctx context.Context) ([]View, error) {
	all, err := s.st.Connections(ctx)
	if err != nil {
		return nil, err
	}
	out := []View{}
	for _, c := range all {
		if isOurs(c) {
			out = append(out, s.view(c))
		}
	}
	return out, nil
}

func (s *Service) conn(ctx context.Context, name string) (forge.Connection, error) {
	c, err := s.st.ConnectionByName(ctx, name)
	if err != nil {
		return c, err
	}
	if !isOurs(c) {
		return c, fmt.Errorf("%w: connection %q", forge.ErrNotFound, name)
	}
	return c, nil
}

// Get returns one connection.
func (s *Service) Get(ctx context.Context, name string) (View, error) {
	c, err := s.conn(ctx, name)
	if err != nil {
		return View{}, err
	}
	return s.view(c), nil
}

// Remove deletes a connection that no Flight uses.
func (s *Service) Remove(ctx context.Context, name string) (View, error) {
	c, err := s.conn(ctx, name)
	if err != nil {
		return View{}, err
	}
	used, err := s.fl.OutsideFlightsOfConnection(c.ID)
	if err != nil {
		return View{}, err
	}
	if len(used) > 0 {
		return View{}, fmt.Errorf("%w: %d Repositories keep their code on %s; detach them first", forge.ErrInvalid, len(used), name)
	}
	return s.view(c), s.st.DeleteConnection(ctx, c.ID)
}

// Provider opens the provider of a connection.
func (s *Service) Provider(ctx context.Context, name string) (forge.Provider, forge.Connection, error) {
	c, err := s.conn(ctx, name)
	if err != nil {
		return nil, c, err
	}
	if !c.Enabled {
		return nil, c, fmt.Errorf("%w: the connection %s is turned off", forge.ErrInvalid, name)
	}
	p, err := s.newProvider(c)
	return p, c, err
}

// TestResult is what "test connection" answers.
type TestResult struct {
	Connection   string             `json:"connection"`
	Report       forge.HostReport   `json:"report"`
	Capabilities forge.Capabilities `json:"capabilities"`
}

// Test asks the host who the credential is and which permissions it has.
func (s *Service) Test(ctx context.Context, name string) (TestResult, error) {
	p, _, err := s.Provider(ctx, name)
	if err != nil {
		return TestResult{}, err
	}
	pr, ok := p.(Prober)
	if !ok {
		return TestResult{}, fmt.Errorf("%w: this host has no connection test", forge.ErrInvalid)
	}
	rep, err := pr.Probe(ctx)
	if err != nil {
		return TestResult{}, err
	}
	return TestResult{Connection: name, Report: rep, Capabilities: p.Capabilities()}, nil
}

// Repositories lists what the connection reaches, narrowed by a search text
// that is matched against the repository's path.
func (s *Service) Repositories(ctx context.Context, name, cursor, q string) (forge.Page[forge.Repository], error) {
	p, _, err := s.Provider(ctx, name)
	if err != nil {
		return forge.Page[forge.Repository]{}, err
	}
	page, err := p.Repositories().List(ctx, cursor)
	if err != nil || q == "" {
		return page, err
	}
	q = strings.ToLower(q)
	kept := page.Items[:0]
	for _, r := range page.Items {
		if strings.Contains(strings.ToLower(r.Path), q) {
			kept = append(kept, r)
		}
	}
	page.Items = kept
	return page, nil
}

// Flight is a project attached to a repository on a connection.
type Flight struct {
	Project        string `json:"project"`
	Connection     string `json:"connection"`
	Repository     string `json:"repository"`
	ReportStatuses bool   `json:"report_statuses"`
	ReportComment  bool   `json:"report_comment"`
	// connID is the connection's ID.
	connID string
}

// Attach ties a project to a repository on a connection. The repository must
// be visible to the credential and its owner on the allow-list.
func (s *Service) Attach(ctx context.Context, project, connection, repoPath string) (Flight, error) {
	if project == "" {
		return Flight{}, fmt.Errorf("%w: a project is required", forge.ErrInvalid)
	}
	p, c, err := s.Provider(ctx, connection)
	if err != nil {
		return Flight{}, err
	}
	repo, err := p.Repositories().Get(ctx, repoPath)
	if err != nil {
		return Flight{}, err
	}
	if err := s.fl.PutOutsideFlight(project, c.ID, repo.Path); err != nil {
		return Flight{}, err
	}
	// The webhook is made now, with the connection's own credential. Whatever the host answers is its status; the
	// attachment stands either way, polling being the fallback.
	if _, err := s.EnsureHook(ctx, connection, repo.Path); err != nil {
		return Flight{}, err
	}
	return s.Flight(ctx, project)
}

// Detach removes the attachment; the project goes back to its Git address alone.
func (s *Service) Detach(ctx context.Context, project string) error {
	prev, had, err := s.fl.OutsideFlightOf(project)
	if err != nil {
		return err
	}
	ok, err := s.fl.DeleteOutsideFlight(project)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %w: project %s is not attached to an outside repository", forge.ErrNotFound, ErrNotAttached, project)
	}
	if had {
		// The hook goes with the last Flight that used the repository; a failure leaves it as an orphan to retry.
		if left, err := s.fl.OutsideFlightsOfRepository(prev.ConnectionID, prev.Repository); err == nil && len(left) == 0 {
			return s.RemoveHook(ctx, prev.ConnectionID, prev.Repository)
		}
	}
	return nil
}

func (s *Service) flightOf(ctx context.Context, row engstore.FlightRow) (Flight, error) {
	c, err := s.st.Connection(ctx, row.ConnectionID)
	if err != nil {
		return Flight{}, err
	}
	return Flight{Project: row.Project, Connection: c.Name, Repository: row.Repository, ReportStatuses: row.ReportStatuses, ReportComment: row.ReportComment, connID: row.ConnectionID}, nil
}

// Flight returns the attachment of a project; ErrNotFound when it has none
// (its repository is hosted here, or is a plain Git address).
func (s *Service) Flight(ctx context.Context, project string) (Flight, error) {
	row, ok, err := s.fl.OutsideFlightOf(project)
	if err != nil {
		return Flight{}, err
	}
	if !ok {
		return Flight{}, fmt.Errorf("%w: %w: project %s is not attached to an outside repository", forge.ErrNotFound, ErrNotAttached, project)
	}
	return s.flightOf(ctx, row)
}

// flightsOf lists the projects attached to a repository of a connection.
func (s *Service) flightsOf(ctx context.Context, connID, repoPath string) ([]Flight, error) {
	rows, err := s.fl.OutsideFlightsOfRepository(connID, repoPath)
	if err != nil {
		return nil, err
	}
	var out []Flight
	for _, r := range rows {
		f, err := s.flightOf(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// SetReports switches the commit statuses and the pull request summary comment
// of a Flight; nil leaves one as it is.
func (s *Service) SetReports(ctx context.Context, project string, statuses, comment *bool) (Flight, error) {
	f, err := s.Flight(ctx, project)
	if err != nil {
		return f, err
	}
	if statuses != nil {
		f.ReportStatuses = *statuses
	}
	if comment != nil {
		f.ReportComment = *comment
	}
	if err := s.fl.SetOutsideReports(project, f.ReportStatuses, f.ReportComment); err != nil {
		return f, err
	}
	return f, nil
}

// FlightView is a Flight with what its host cannot do, in the host's own
// declared words, so a page says so plainly.
type FlightView struct {
	Flight
	Unsupported map[forge.Capability]forge.Declaration `json:"unsupported,omitempty"`
	// WebhookURL is the address the host's webhook calls (when Launchway knows
	// its own address), and LastDelivery when one last arrived, in Unix ms (0:
	// none on record). The page shows both so the setup can be checked.
	WebhookURL   string `json:"webhook_url,omitempty"`
	LastDelivery int64  `json:"last_delivery_at,omitempty"`
	// Webhook is the webhook Launchway made on the host for the repository: whether it works, or why the Flight is polled.
	Webhook *HookStatus `json:"webhook,omitempty"`
	// Kind is the connection's host kind.
	Kind string `json:"kind,omitempty"`
	// Additions is what the host adds beyond the built-in forge, shown "from" the host.
	Additions []forge.Addition `json:"additions,omitempty"`
}

// View returns the attachment of a project with the features its host lacks.
func (s *Service) View(ctx context.Context, project string) (FlightView, error) {
	f, err := s.Flight(ctx, project)
	if err != nil {
		return FlightView{}, err
	}
	v := FlightView{Flight: f, Unsupported: map[forge.Capability]forge.Declaration{}}
	if c, err := s.conn(ctx, f.Connection); err == nil {
		if p, err := s.newProvider(c); err == nil {
			for k, d := range p.Capabilities() {
				if d.Support != forge.Native {
					v.Unsupported[k] = d
				}
			}
			v.Additions = p.Additions()
		}
		if n, ok := resultsNote(s.StatusVia(ctx, project)); ok {
			v.Unsupported[forge.CapResults] = n
		}
		v.Kind = string(c.Kind)
		if at, ok, err := s.fl.OutsideLastDelivery(ctx, c.ID); err == nil && ok {
			v.LastDelivery = at
		}
	}
	if hs, err := s.HookOfFlight(ctx, project); err == nil {
		v.Webhook = &hs
	}
	if base := strings.TrimSuffix(s.PublicURL, "/"); base != "" {
		v.WebhookURL = base + "/api/v1/outside-hosts/" + url.PathEscape(f.Connection) + "/webhook"
	}
	return v, nil
}

// repoOf finds the repository of a Flight on its connection.
func (s *Service) repoOf(ctx context.Context, project string) (forge.Provider, Flight, forge.Repository, error) {
	f, err := s.Flight(ctx, project)
	if err != nil {
		return nil, f, forge.Repository{}, err
	}
	p, _, err := s.Provider(ctx, f.Connection)
	if err != nil {
		return nil, f, forge.Repository{}, err
	}
	repo, err := p.Repositories().Get(ctx, f.Repository)
	if err != nil {
		return nil, f, repo, err
	}
	return p, f, repo, nil
}
