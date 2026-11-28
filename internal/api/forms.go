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

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/source"
)

// formsState is the server's option lookups, made once.
type formsState struct {
	once     sync.Once
	resolver *pipeline.Resolver
	mu       sync.Mutex
	lookups  map[string]*lookupRun
}

// lookupRun is a Sortie of a lookup step that a form is waiting for.
type lookupRun struct {
	runID   string
	started time.Time
}

// maxLookupRuns bounds the lookup Sorties that are open at once, so that forms
// cannot fill the Stations.
const maxLookupRuns = 4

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
	return s.Projects.StartRunWith(r.Context(), rq)
}

func (s *Server) formResolver() *pipeline.Resolver {
	s.fs().once.Do(func() {
		s.fs().lookups = map[string]*lookupRun{}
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
	ctx := pipeline.WithScope(r.Context(), project)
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
	ctx = pipeline.WithScope(ctx, project)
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
			return nil, fmt.Errorf("no Flights are configured")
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
		return nil, fmt.Errorf("the Depot is off on this server")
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
		return nil, fmt.Errorf("the Depot is off on this server")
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
		return nil, fmt.Errorf("%q is not a repository of this Flight's Depot", clip(image, 60))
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
	for _, p := range s.Engine.Pools() {
		out = append(out, pipeline.Option{Value: p.Name, Label: p.Name, Description: p.Kind + " pool"})
	}
	return out, nil
}

// lookupSource runs the lookup step of the pipeline on a Station, once for each
// set of answers, and gives its list when it has ended. Until then it says the list is
// being prepared.
func (s *Server) lookupSource(ref, key string) pipeline.SourceFunc {
	return func(ctx context.Context, q pipeline.SourceQuery) ([]pipeline.Option, error) {
		step := q.Params["step"]
		answers, _ := json.Marshal(q.Inputs)
		k := strings.Join([]string{q.Scope, ref, key, step, string(answers)}, "\x00")
		s.fs().mu.Lock()
		lr := s.fs().lookups[k]
		if lr != nil && time.Since(lr.started) > 2*time.Minute+30*time.Second {
			delete(s.fs().lookups, k) // too old to trust: ask again
			lr = nil
		}
		if lr == nil {
			if len(s.fs().lookups) >= maxLookupRuns {
				s.fs().mu.Unlock()
				return nil, fmt.Errorf("too many lists are being prepared; try again in a moment")
			}
			lr = &lookupRun{started: time.Now()}
			s.fs().lookups[k] = lr
		}
		s.fs().mu.Unlock()
		if lr.runID == "" {
			actor := "lookup"
			if id := identityOf(ctx); id != nil && id.User != "" {
				actor = id.User
			}
			run, err := s.Projects.StartLookup(ctx, q.Scope, ref, key, step, actor, q.Inputs)
			if err != nil {
				s.fs().mu.Lock()
				delete(s.fs().lookups, k)
				s.fs().mu.Unlock()
				return nil, err
			}
			s.fs().mu.Lock()
			lr.runID = run
			s.fs().mu.Unlock()
			return nil, pipeline.ErrPreparing
		}
		d, err := s.Engine.GetRun(lr.runID)
		if err != nil {
			return nil, err
		}
		if !d.Status.Terminal() {
			return nil, pipeline.ErrPreparing
		}
		var out *engine.StepView
		for i := range d.StepList {
			if d.StepList[i].ID == step {
				out = &d.StepList[i]
			}
		}
		switch {
		case out == nil || out.Status != engine.StepSucceeded:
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
	got, err := s.Engine.Answer(runID, step, engine.Decider{Actor: id.User, Groups: id.Groups}, given)
	if err != nil {
		s.fail(w, err)
		return
	}
	setAudit(r, runID+"/"+step, "answered"+inputsDetail(got.Answers))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "answers": got.Answers})
}

func (s *Server) checkAnswerChoices(ctx context.Context, id *identity, runID, step string, given map[string]string) pipeline.InputErrors {
	def, err := s.Engine.InputStep(runID, step)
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
	def, err := s.Engine.InputStep(runID, r.PathValue("step"))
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
