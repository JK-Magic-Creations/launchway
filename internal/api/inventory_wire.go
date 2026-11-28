package api

// What the inventory of Projects needs from the server: the repositories, pipelines, images and Projects Launchway
// knows (for the built-in inventory), the connection to a CMDB through the egress guard with its credentials sealed,
// and a step on a Runner that answers for a CMDB when no mapping can (docs/guide/projects.md).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	forgeegress "github.com/jk-magic-creations/launchway/internal/forge/egress"
	"github.com/jk-magic-creations/launchway/internal/ids"
	"github.com/jk-magic-creations/launchway/internal/inventory"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/settings"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// inventoryManager is the inventory of the Base this request is in.
func (s *Server) inventoryManager(r *http.Request) *inventory.Manager {
	return &inventory.Manager{
		Store: s.Engine.Inventory(), Scope: s.requestScope(r), Sources: apiSources{s},
		Provider: s.cmdbProvider, NewProject: s.makeUnit, NewID: ids.New, Now: s.Now,
	}
}

// apiSources tells the inventory what the server knows.
type apiSources struct{ s *Server }

const perFlightBudget = 8 * time.Second

func (a apiSources) layout() *settings.Layout {
	if a.s.Settings == nil || !a.s.Settings.Available() {
		return nil
	}
	l, err := a.s.Settings.Levels()
	if err != nil {
		return nil
	}
	return l
}

// Repositories lists the repositories with their pipeline files and service file. A repository that cannot be read right
// now is listed without them, so a refresh does not stop for it.
func (a apiSources) Flights(ctx context.Context) ([]inventory.FlightInfo, error) {
	if a.s.Projects == nil {
		return nil, nil
	}
	var unit map[string]string
	if l := a.layout(); l != nil {
		unit = l.ProjectUnit
	}
	out := []inventory.FlightInfo{}
	for _, b := range a.s.briefs() {
		f := inventory.FlightInfo{Name: b.Name, Unit: unit[b.Name]}
		fctx, cancel := context.WithTimeout(ctx, perFlightBudget)
		if infos, err := a.s.Projects.ListPipelines(fctx, b.Name, ""); err == nil {
			for _, p := range infos {
				f.Pipelines = append(f.Pipelines, p.Key)
			}
		}
		if data, err := a.s.Projects.ReadRepoFile(fctx, b.Name, "", inventory.ServiceFilePath); err == nil && data != nil {
			f.Declaration = data
			if d, err := inventory.ParseDeclaration(data); err == nil {
				f.Topics = d.Topics
			}
		}
		cancel()
		out = append(out, f)
	}
	return out, nil
}

// Images lists the image repositories builds have made.
func (a apiSources) Images(context.Context) ([]string, error) {
	m, err := a.s.Engine.Inventory().ImageRepositories()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(m))
	for r := range m {
		out = append(out, r)
	}
	sort.Strings(out)
	return out, nil
}

// Units lists the Projects.
func (a apiSources) Units(context.Context) ([]string, error) {
	out := []string{}
	if l := a.layout(); l != nil {
		for _, u := range l.Units {
			out = append(out, u.Name)
		}
	}
	return out, nil
}

// makeUnit makes the Project an imported application service becomes. The person who asked is on the audit entry.
func (s *Server) makeUnit(_ context.Context, name, display string) error {
	st := s.Settings
	if st == nil || !st.Available() {
		return errors.New("this server does not keep its configuration in the database, so it cannot make a Project; make one in the configuration file and bind it")
	}
	if p := settings.UnitNameProblem(name); p != "" {
		return errors.New(p)
	}
	if lay, err := st.Levels(); err == nil {
		for _, u := range lay.Units {
			if u.Name == name {
				return nil // it exists: the service is bound to it
			}
		}
	}
	spec, _ := json.Marshal(settings.Unit{DisplayName: display})
	_, err := st.Apply(s.Engine.LiveScope(), "inventory", []settings.Change{{Kind: unitKind(), Name: name, Action: engine.ConfigUpdate, Spec: spec, IfVersion: 0, ManagedBy: engine.ManagedByAPI, Comment: "made from an application service in the CMDB"}})
	return err
}

// cmdbProvider builds the provider the connection names. Outbound connections go through the egress guard, and an
// installation that turned them off cannot reach a CMDB.
func (s *Server) cmdbProvider(ctx context.Context, c store.Connection) (inventory.Provider, error) {
	if c.Provider == inventory.KindBuiltin {
		return nil, nil
	}
	var secret []byte
	if c.ConfigSealed != "" {
		svc, err := s.secretStore()
		if err != nil {
			return nil, err
		}
		if secret, err = s.Engine.Inventory().ConnectionSecret(ctx, s.Engine.InventoryScope(), c, svc.CMDBConnection()); err != nil {
			return nil, err
		}
	}
	var run inventory.CodeRunner
	if c.Provider == inventory.KindCode {
		run = s.runCMDBCode
	} else if s.AdaptersOff || s.AdapterGuard == nil {
		return nil, errors.New("this server has outbound connections turned off, so it cannot reach a CMDB")
	}
	var client *http.Client
	if s.AdapterGuard != nil {
		client = guardedClient(s.AdapterGuard)
	}
	return inventory.NewProvider(c.Provider, []byte(c.Config), secret, client, run)
}

const codeConnectionBudget = 3 * time.Minute

// runCMDBCode answers one operation of a code connection by running its step as a Flight of its own, the way a form's
// lookup is run, and reading the JSON the step wrote to its options output.
func (s *Server) runCMDBCode(ctx context.Context, cfg inventory.CodeConfig, op string, payload json.RawMessage) (json.RawMessage, error) {
	if s.Projects == nil {
		return nil, errors.New("running code needs the Repositories of this server")
	}
	ctx, cancel := context.WithTimeout(ctx, codeConnectionBudget)
	defer cancel()
	run, err := s.Projects.StartLookup(ctx, cfg.Flight, "", cfg.File, cfg.Step, "inventory", map[string]string{"op": op, "payload": string(payload)})
	if err != nil {
		return nil, fmt.Errorf("the code connection's step did not start: %v", err)
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		d, err := s.Engine.GetRun(run)
		if err != nil {
			return nil, err
		}
		if d.Status.Terminal() {
			for i := range d.StepList {
				if d.StepList[i].ID != cfg.Step {
					continue
				}
				if d.StepList[i].Status != engine.StepSucceeded {
					return nil, fmt.Errorf("the code connection's step did not succeed: %s", d.StepList[i].Error)
				}
				out := d.StepList[i].Outputs[pipeline.LookupOutput]
				if len(out) > pipeline.MaxLookupOutput {
					return nil, fmt.Errorf("the step wrote more than %d KiB", pipeline.MaxLookupOutput>>10)
				}
				return json.RawMessage(out), nil
			}
			return nil, errors.New("the code connection's step is not in the Flight it started")
		}
		select {
		case <-ctx.Done():
			return nil, errors.New("the code connection's step did not finish in time")
		case <-tick.C:
		}
	}
}

// guardedClient is an HTTP client that connects only to the addresses the egress guard allows (checked after the name
// is resolved, on every connection), never follows a redirect and uses no proxy.
func guardedClient(g *forgeegress.Guard) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: g.Control}
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 30 * time.Second,
			DisableKeepAlives: true, Proxy: nil},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// requestScope is the Base a request acts in. Until a request knows its Base (the router's doors have no caller yet), it
// is the one Base an installation has; every inventory route asks here, so that the day a request carries its Base this
// is the only place that changes. A job with no request (r nil) acts in the same Base.
func (s *Server) requestScope(_ *http.Request) store.Scope { return s.Engine.InventoryScope() }
