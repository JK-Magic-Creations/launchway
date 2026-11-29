package api

// Run forms: the form definition of a pipeline's inputs, worked out on the
// server for the answers so far (POST …/inputs/resolve), the option sources
// behind it, and the answer to an input step. The web form, the command line,
// MCP and a start by API all use these, so they cannot disagree.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/source"
)

// formsState is the server's option lookups, made once.
type formsState struct {
	once      sync.Once
	resolver  *pipeline.Resolver
	mu        sync.Mutex
	lookups   map[string]*lookupRun
	lastStart map[string]time.Time
}

// lookupRun is a Sortie of a lookup step that a form is waiting for.
type lookupRun struct {
	runID   string
	started time.Time
	scope   string
	user    string
	done    bool // its Sortie ended: it no longer counts toward the limits
	// rows and err are what a custom widget made of the list (dashboard_custom_data.go).
	rows []WidgetRow
	err  string
}

var formStates sync.Map // *Server → *formsState

func (s *Server) fs() *formsState {
	v, _ := formStates.LoadOrStore(s, &formsState{})
	return v.(*formsState)
}

// startChecked starts a Sortie by hand after the choices whose options are looked up are checked against the options now.
func (s *Server) startChecked(r *http.Request, rq source.StartRequest) (*engine.RunSummary, error) {
	if errs := s.checkChoices(r.Context(), identityFrom(r), rq.Project, rq.Ref, rq.Pipeline, rq.Inputs); errs != nil {
		return nil, errs
	}
	return s.Projects.StartRunWith(pipeline.WithAsker(r.Context(), askerOf(identityFrom(r))), rq)
}

func (s *Server) formResolver() *pipeline.Resolver {
	s.fs().once.Do(func() {
		s.fs().lookups, s.fs().lastStart = map[string]*lookupRun{}, map[string]time.Time{}
		s.fs().resolver = pipeline.NewResolver(map[string]pipeline.SourceFunc{
			pipeline.SourceGitBranches: s.gitSource("branch"),
			pipeline.SourceGitTags:     s.gitSource("tag"),
			pipeline.SourceDepotImages: s.depotImages,
			pipeline.SourceDepotTags:   s.depotTags,
			pipeline.SourceAirfields:   s.airfieldSource,
			pipeline.SourceStations:    s.stationSource,
		})
	})
	return s.fs().resolver
}

// formSources adds, to the resolver's sources, the lookup step of a pipeline.
// A resolver is shared, so the lookup source is a function of the call.
func (s *Server) formResolverFor(ref, key string) *pipeline.Resolver {
	r := s.formResolver()
	return r.With(pipeline.SourceLookup, s.lookupSource(ref, key))
}

type resolveIn struct {
	Ref          string                     `json:"ref"`
	PipelineFile string                     `json:"pipeline_file"`
	Inputs       map[string]json.RawMessage `json:"inputs"`
	// Field, Search, Cursor and Limit fetch more of one field's options.
	Field  string `json:"field"`
	Search string `json:"search"`
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

// resolveInputs works out the form of a pipeline for the answers so far.
func (s *Server) resolveInputs(w http.ResponseWriter, r *http.Request) {
	if s.Projects == nil {
		writeErr(w, http.StatusNotFound, "no {projects} are configured")
		return
	}
	var in resolveIn
	if !decode(w, r, &in) {
		return
	}
	given, ie := inputValues(in.Inputs)
	if ie != nil {
		writeInputErrors(w, ie)
		return
	}
	project := r.PathValue("name")
	pl, err := s.Projects.FormPipeline(r.Context(), project, in.Ref, in.PipelineFile)
	if err != nil {
		s.fail(w, err)
		return
	}
	who := askerOf(identityFrom(r))
	ctx := withLookupMode(pipeline.WithScope(r.Context(), project), lookupMayStart)
	st := s.formResolverFor(in.Ref, in.PipelineFile).Form(ctx, pl, who, pipeline.FormRequest{
		Given: given, Field: in.Field, Request: pipeline.Request{Search: in.Search, Cursor: in.Cursor, Limit: in.Limit}})
	writeJSON(w, http.StatusOK, st)
}

// checkChoices refuses values of looked-up choices that are not options now.
func (s *Server) checkChoices(ctx context.Context, id *identity, project, ref, key string, given map[string]string) pipeline.InputErrors {
	pl, err := s.Projects.FormPipeline(ctx, project, ref, key)
	if err != nil {
		return nil // starting reports what is wrong with the pipeline
	}
	dynamic := false
	for _, in := range pl.Inputs {
		dynamic = dynamic || in.Dynamic()
	}
	if !dynamic {
		return nil
	}
	ctx = withLookupMode(pipeline.WithScope(ctx, project), lookupCachedOnly)
	return s.formResolverFor(ref, key).CheckChoices(ctx, pl, given, askerOf(id))
}

func askerOf(id *identity) pipeline.Asker {
	if id == nil {
		return pipeline.Asker{}
	}
	return pipeline.Asker{User: id.User, Groups: id.Groups}
}

func identityOf(ctx context.Context) *identity {
	id, _ := ctx.Value(identityKey).(*identity)
	return id
}

// ---- sources ----

func (s *Server) gitSource(kind string) pipeline.SourceFunc {
	return func(ctx context.Context, q pipeline.SourceQuery) ([]pipeline.Option, error) {
		if s.Projects == nil {
			return nil, fmt.Errorf("no Repositories are configured")
		}
		refs, err := s.Projects.Refs(ctx, q.Scope)
		if err != nil {
			return nil, err
		}
		var out []pipeline.Option
		for _, ref := range refs {
			if ref.Kind != kind {
				continue
			}
			o := pipeline.Option{Value: ref.Name, Label: ref.Name, Description: ref.Subject}
			out = append(out, o)
		}
		return out, nil // Refs are newest first
	}
}

func (s *Server) depotImages(ctx context.Context, q pipeline.SourceQuery) ([]pipeline.Option, error) {
	if s.Registry == nil || s.Registry.Svc == nil {
		return nil, fmt.Errorf("the artifacts is off on this server")
	}
	repos, err := s.Registry.Svc.ListRepositories(ctx, q.Scope, nil)
	if err != nil {
		return nil, err
	}
	var out []pipeline.Option
	for _, repo := range repos {
		out = append(out, pipeline.Option{Value: repo.Name, Label: repo.Name})
	}
	return out, nil
}

func (s *Server) depotTags(ctx context.Context, q pipeline.SourceQuery) ([]pipeline.Option, error) {
	if s.Registry == nil || s.Registry.Svc == nil {
		return nil, fmt.Errorf("the artifacts is off on this server")
	}
	// Only the repositories of this project: the form was allowed for the project, not for the whole Depot.
	repos, err := s.Registry.Svc.ListRepositories(ctx, q.Scope, nil)
	if err != nil {
		return nil, err
	}
	image := q.Params["image"]
	found := false
	for _, repo := range repos {
		found = found || repo.Name == image
	}
	if !found {
		return nil, fmt.Errorf("%q is not a repository of this Repository's artifacts", clip(image, 60))
	}
	images, err := s.Registry.Svc.Images(ctx, image)
	if err != nil {
		return nil, err
	}
	var out []pipeline.Option // images are newest first
	for _, im := range images {
		for _, tag := range im.Tags {
			desc := im.Digest
			if len(desc) > 19 {
				desc = desc[:19]
			}
			out = append(out, pipeline.Option{Value: tag, Label: tag, Description: desc})
		}
	}
	return out, nil
}

func (s *Server) airfieldSource(ctx context.Context, q pipeline.SourceQuery) ([]pipeline.Option, error) {
	id := identityOf(ctx)
	var out []pipeline.Option
	for _, env := range s.Engine.EnvironmentsFor(q.Scope) {
		if s.envRefusal(id, q.Scope, env.Name) != "" {
			continue // an Airfield the person may not launch to is absent, not disabled
		}
		label := env.Name
		if env.Protected {
			label += " (protected)"
		}
		out = append(out, pipeline.Option{Value: env.Name, Label: label, Description: env.Target})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Value < out[j].Value })
	return out, nil
}

func (s *Server) stationSource(ctx context.Context, q pipeline.SourceQuery) ([]pipeline.Option, error) {
	var out []pipeline.Option
	for _, p := range s.Engine.PoolsFor(q.Scope) { // the pools this Flight's steps may run on
		out = append(out, pipeline.Option{Value: p.Name, Label: p.Name, Description: p.Kind + " pool"})
	}
	return out, nil
}

// Limits on the Sorties that make option lists. They are small and never global: one Flight or one person
// cannot use up what another needs.
const (
	maxLookupsPerFlight = 3
	maxLookupsPerPerson = 2
	lookupOpenFor       = 2*time.Minute + 30*time.Second // a lookup step's timeout is at most two minutes
	lookupKeptFor       = 5 * time.Minute
	lookupEvery         = time.Second // the least between two lookups a person starts
)

type lookupMode int

const (
	lookupMayStart   lookupMode = iota // resolve, by someone who may start a Sortie of the Flight
	lookupCachedOnly                   // validate and start: only a list that was already made
)

type lookupModeKey struct{}

func withLookupMode(ctx context.Context, m lookupMode) context.Context {
	return context.WithValue(ctx, lookupModeKey{}, m)
}

// sweep drops the lookups that are old; the caller holds the lock.
func (f *formsState) sweep(now time.Time) {
	for k, lr := range f.lookups {
		if now.Sub(lr.started) > lookupKeptFor {
			delete(f.lookups, k)
		}
	}
}

// open counts the lookups of a Flight, and of a person, that may still be running.
func (f *formsState) open(now time.Time, scope, user string) (flight, person int) {
	for _, lr := range f.lookups {
		if lr.scope != scope || now.Sub(lr.started) > lookupOpenFor || lr.done {
			continue
		}
		flight++
		if lr.user == user {
			person++
		}
	}
	return flight, person
}

// lookupSource gives the list a lookup step made. The step runs code on a Station, so only someone who may
// start a Sortie of the Flight starts it, and only when the answers it reads change (not at every keystroke);
// everyone else, and a check that is not asking for a new list, gets nothing new and no Sortie is started
// for them. The list is read from the Sortie when it has ended, and until then the field says it is being prepared.
func (s *Server) lookupSource(ref, key string) pipeline.SourceFunc {
	return func(ctx context.Context, q pipeline.SourceQuery) ([]pipeline.Option, error) {
		id := identityOf(ctx)
		if id == nil || !s.authorize(id, auth.Operate, q.Scope) {
			return nil, fmt.Errorf("%w: "+"this list is made by a step that runs code; you need the operator role on this Repository to see it", pipeline.ErrRefused)
		}
		step := q.Params["step"]
		pl, err := s.Projects.FormPipeline(ctx, q.Scope, ref, key)
		if err != nil {
			return nil, err
		}
		var def *pipeline.Step
		for _, st := range pl.LookupSteps() {
			if st.ID == step {
				def = st
			}
		}
		if def == nil {
			return nil, fmt.Errorf("the pipeline has no lookup step called %s", clip(step, 60))
		}
		answers := pipeline.LookupAnswers(pl, def, q.Inputs)
		raw, _ := json.Marshal(answers)
		k := strings.Join([]string{q.Scope, ref, key, step, string(raw)}, "\x00")
		mode, _ := ctx.Value(lookupModeKey{}).(lookupMode)
		f := s.fs()
		now := time.Now()
		f.mu.Lock()
		f.sweep(now)
		lr := f.lookups[k]
		if lr != nil && now.Sub(lr.started) > lookupOpenFor && !lr.done && lr.runID == "" {
			delete(f.lookups, k) // a start that never finished
			lr = nil
		}
		starter := false
		if lr == nil {
			if mode != lookupMayStart {
				f.mu.Unlock()
				return nil, fmt.Errorf("%w: "+"the list was not prepared: choose again to prepare it", pipeline.ErrRefused)
			}
			flight, person := f.open(now, q.Scope, id.User)
			switch {
			case flight >= maxLookupsPerFlight:
				f.mu.Unlock()
				return nil, fmt.Errorf("%w: "+"too many lists of this Repository are being prepared; try again in a moment", pipeline.ErrRefused)
			case person >= maxLookupsPerPerson, now.Sub(f.lastStart[id.User]) < lookupEvery:
				f.mu.Unlock()
				return nil, pipeline.ErrPreparing // asked again at once; the form tries again
			}
			lr = &lookupRun{started: now, scope: q.Scope, user: id.User}
			f.lookups[k] = lr
			f.lastStart[id.User] = now
			starter = true
		}
		runID := lr.runID
		f.mu.Unlock()
		if starter {
			run, err := s.Projects.StartLookup(ctx, q.Scope, ref, key, step, id.User, q.Inputs)
			f.mu.Lock()
			if err != nil {
				delete(f.lookups, k)
				f.mu.Unlock()
				return nil, err
			}
			lr.runID = run
			f.mu.Unlock()
			return nil, pipeline.ErrPreparing
		}
		if runID == "" {
			return nil, pipeline.ErrPreparing // another call is starting it
		}
		d, err := s.Engine.GetRun(runID)
		if err != nil {
			return nil, err
		}
		if !d.Status.Terminal() {
			return nil, pipeline.ErrPreparing
		}
		f.mu.Lock()
		lr.done = true // its slot is free
		f.mu.Unlock()
		var out *engine.StepView
		for i := range d.StepList {
			if d.StepList[i].ID == step {
				out = &d.StepList[i]
			}
		}
		if out == nil || out.Status != engine.StepSucceeded {
			why := "the lookup step did not succeed"
			if out != nil && out.Error != "" {
				why += ": " + out.Error
			}
			return nil, fmt.Errorf("%s", why)
		}
		return pipeline.ParseLookupOutput(out.Outputs[pipeline.LookupOutput])
	}
}

// ---- the input step ----

type answerIn struct {
	Inputs map[string]json.RawMessage `json:"inputs"`
}

// answerStep answers an input step that is waiting.
func (s *Server) answerStep(w http.ResponseWriter, r *http.Request) {
	var in answerIn
	if !decode(w, r, &in) {
		return
	}
	runID, step := r.PathValue("id"), r.PathValue("step")
	given, ie := inputValues(in.Inputs)
	setAudit(r, runID+"/"+step, "answered"+inputsDetail(given))
	if ie != nil {
		writeInputErrors(w, ie)
		return
	}
	id := identityFrom(r)
	if errs := s.checkAnswerChoices(r.Context(), id, runID, step, given); errs != nil {
		writeInputErrors(w, errs)
		return
	}
	got, err := s.Engine.Answer(s.baseScope(r), runID, step, engine.Decider{Actor: id.User, Groups: id.Groups}, given)
	if err != nil {
		s.fail(w, err)
		return
	}
	setAudit(r, runID+"/"+step, "answered"+inputsDetail(got.Answers))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "answers": got.Answers})
}

func (s *Server) checkAnswerChoices(ctx context.Context, id *identity, runID, step string, given map[string]string) pipeline.InputErrors {
	def, err := s.Engine.InputStep(s.Engine.ScopeOf(ctx), runID, step)
	if err != nil {
		return nil // the answer reports it
	}
	project, err := s.Engine.RunProject(runID)
	if err != nil {
		return nil
	}
	pl := &pipeline.Pipeline{Inputs: def.Ask.Fields}
	ctx = pipeline.WithScope(ctx, project)
	return s.formResolver().CheckChoices(ctx, pl, given, askerOf(id))
}

// resolveAnswer works out the form of an input step for the answers so far.
func (s *Server) resolveAnswer(w http.ResponseWriter, r *http.Request) {
	var in resolveIn
	if !decode(w, r, &in) {
		return
	}
	given, ie := inputValues(in.Inputs)
	if ie != nil {
		writeInputErrors(w, ie)
		return
	}
	runID := r.PathValue("id")
	def, err := s.Engine.InputStep(s.baseScope(r), runID, r.PathValue("step"))
	if err != nil {
		s.fail(w, err)
		return
	}
	project, err := s.Engine.RunProject(runID)
	if err != nil {
		s.fail(w, err)
		return
	}
	id := identityFrom(r)
	ctx := pipeline.WithScope(r.Context(), project)
	st := s.formResolver().Form(ctx, &pipeline.Pipeline{Inputs: def.Ask.Fields}, askerOf(id), pipeline.FormRequest{
		Given: given, Field: in.Field, Request: pipeline.Request{Search: in.Search, Cursor: in.Cursor, Limit: in.Limit}})
	writeJSON(w, http.StatusOK, st)
}

// validateInputs checks answers as a start would, without starting anything:
// every check the server makes (types, patterns, bounds, conditions, and that a
// looked-up value is an option now). It answers 200 whether or not the values
// pass, so a client can show what to fix.
func (s *Server) validateInputs(w http.ResponseWriter, r *http.Request) {
	if s.Projects == nil {
		writeErr(w, http.StatusNotFound, "no {projects} are configured")
		return
	}
	var in resolveIn
	if !decode(w, r, &in) {
		return
	}
	given, ie := inputValues(in.Inputs)
	if ie != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "errors": ie})
		return
	}
	project := r.PathValue("name")
	pl, err := s.Projects.FormPipeline(r.Context(), project, in.Ref, in.PipelineFile)
	if err != nil {
		s.fail(w, err)
		return
	}
	vals, err := pipeline.ResolveInputs(pl, given)
	if err != nil {
		var errs pipeline.InputErrors
		if errors.As(err, &errs) {
			writeJSON(w, http.StatusOK, map[string]any{"valid": false, "errors": errs})
			return
		}
		s.fail(w, err)
		return
	}
	if errs := s.checkChoices(r.Context(), identityFrom(r), project, in.Ref, in.PipelineFile, given); errs != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "errors": errs})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "errors": pipeline.InputErrors{}, "values": vals})
}

// inputsSchema is the JSON Schema of the values of a pipeline's run form.
func (s *Server) inputsSchema(w http.ResponseWriter, r *http.Request) {
	if s.Projects == nil {
		writeErr(w, http.StatusNotFound, "no {projects} are configured")
		return
	}
	pl, err := s.Projects.FormPipeline(r.Context(), r.PathValue("name"), r.URL.Query().Get("ref"), r.URL.Query().Get("pipeline_file"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pipeline.ValuesSchema(pl.Inputs))
}
