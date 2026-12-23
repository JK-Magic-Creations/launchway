package pipelines

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// PlanFence is the body of a Station's read of a plan item it holds: the fence of its claim.
type PlanFence struct {
	Fence int64 `json:"fence"`
}

// CredentialRefBody names where a credential is kept: a store, a key and a field. It is a reference; the value is never in it.
type CredentialRefBody struct {
	Store string `json:"store"`
	Key   string `json:"key"`
	Field string `json:"field,omitempty"`
}

// PlanWorkBody is what a Station reads of a plan item: where the Flight's definition is read from.
type PlanWorkBody struct {
	RepositoryURL string             `json:"repository_url"`
	Credential    *CredentialRefBody `json:"credential,omitempty"`
	// CredentialWithheld says the pipeline names a credential and no grant covers it, so none is given (no_grant).
	CredentialWithheld string `json:"credential_withheld,omitempty"`
	// CloneToken is the run-only credential of a repository this installation hosts. It is a secret: keep it in memory.
	CloneToken     string `json:"clone_token,omitempty"`
	Ref            string `json:"ref"`
	DefinitionPath string `json:"definition_path"`
	FlightRef      string `json:"flight_ref"`
	RefKind        string `json:"ref_kind,omitempty"`
	Event          string `json:"event"`
}

// PlanResultBody is a Station's report of a plan item.
type PlanResultBody struct {
	Fence      int64  `json:"fence"`
	Outcome    string `json:"outcome"`
	Code       string `json:"code"`
	Commit     string `json:"commit,omitempty"`
	RefKind    string `json:"ref_kind,omitempty"`
	Definition string `json:"definition,omitempty"`
}

// PlanFinishedBody answers a report: Replayed says the same report was made before, and nothing changed now.
type PlanFinishedBody struct {
	Replayed bool `json:"replayed"`
}

// itemOfPath reads the item of the path; an id that is not one is the conflict a Station's route answers.
func itemOfPath(call *api.OrgCall) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("item"))
	if err != nil {
		return uuid.Nil, ErrNotHeld
	}
	return id, nil
}

func (h *handlers) heldPlan(ctx context.Context, call *api.OrgCall, in PlanFence) (PlanWorkBody, error) {
	item, err := itemOfPath(call)
	if err != nil {
		return PlanWorkBody{}, flightProblem(err)
	}
	w, err := h.HeldPlan(ctx, call.Unit, item, in.Fence)
	if err != nil {
		return PlanWorkBody{}, flightProblem(err)
	}
	if w.Refused {
		// What ended the work is kept, and the Station is answered as for an item it does not hold.
		api.KeepAndRefuse(call, flightProblem(ErrNotHeld))
		return PlanWorkBody{}, nil
	}
	out := PlanWorkBody{RepositoryURL: w.RepositoryURL, Ref: w.Ref, DefinitionPath: w.DefinitionPath, FlightRef: w.FlightRef, RefKind: w.RefKind, Event: w.Event, CredentialWithheld: w.CredentialWithheld, CloneToken: w.CloneToken}
	if w.Credential != nil {
		out.Credential = &CredentialRefBody{Store: w.Credential.Store, Key: w.Credential.Key, Field: w.Credential.Field}
	}
	return out, nil
}

func (h *handlers) finishPlan(ctx context.Context, call *api.OrgCall, in PlanResultBody) (PlanFinishedBody, error) {
	item, err := itemOfPath(call)
	if err != nil {
		return PlanFinishedBody{}, flightProblem(err)
	}
	replayed, err := h.FinishPlan(ctx, call.Unit, item, PlanResult(in))
	if err != nil {
		return PlanFinishedBody{}, flightProblem(err)
	}
	return PlanFinishedBody{Replayed: replayed}, nil
}

// StepWorkBody is what a Station reads of a step item: everything to run. Secrets are references to be resolved on the Station, never values.
type StepWorkBody struct {
	Flight        string             `json:"flight"`
	Step          string             `json:"step"`
	Attempt       int                `json:"attempt"`
	RepositoryURL string             `json:"repository_url"`
	Credential    *CredentialRefBody `json:"credential,omitempty"`
	// CredentialWithheld says the pipeline names a credential for the clone and no grant covers it, so none is given (no_grant).
	CredentialWithheld string       `json:"credential_withheld,omitempty"`
	CloneToken         string       `json:"clone_token,omitempty"`
	Commit             string       `json:"commit"`
	Ref                string       `json:"ref"`
	RefKind            string       `json:"ref_kind,omitempty"`
	Event              string       `json:"event"`
	Checkout           CheckoutBody `json:"checkout"`
	Image              ImageBody    `json:"image"`
	Run                string       `json:"run"`
	Env                []EnvBody    `json:"env"`
	Secrets            []SecretBody `json:"secrets"`
	// SecretsWithheld says why the step, which names secrets, was given none or only some (unlinked, ref_not_allowed, no_grant); empty when it
	// was given them. Withheld names those it was given none of, and GrantHint says how a missing grant is made.
	SecretsWithheld string         `json:"secrets_withheld,omitempty"`
	Withheld        []WithheldBody `json:"withheld,omitempty"`
	GrantHint       string         `json:"grant_hint,omitempty"`
	// Services run beside the step, and Resources is what it asks for of CPU and memory.
	Services       []ServiceBody  `json:"services,omitempty"`
	Resources      *ResourcesBody `json:"resources,omitempty"`
	TimeoutSeconds int            `json:"timeout_seconds"`
	// Strict is why the step runs with nothing of root, and where that is changed; empty when its Station decides.
	Strict    string         `json:"strict,omitempty"`
	Artifacts []ArtifactBody `json:"artifacts"`
	// Reports are the files of results the Station reads when the step ends; absent for a step that names none.
	Reports *ReportsBody `json:"reports,omitempty"`
	// Outputs are what the step hands on, and Inputs what the steps it needs handed on.
	Outputs []OutputBody `json:"outputs,omitempty"`
	Inputs  []InputBody  `json:"inputs,omitempty"`
	// Split is set for a part of a divided step.
	Split *PartWorkBody `json:"split,omitempty"`
}

// OutputBody is a file or a directory a step hands on.
type OutputBody struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Path string `json:"path"`
}

// InputBody is an output of a step that this one needs, as it is stored.
type InputBody struct {
	ID     string `json:"id"`
	Step   string `json:"step"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Path   string `json:"path"`
	Files  int    `json:"files"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// ServiceBody is a service a Station starts beside a step.
type ServiceBody struct {
	Name        string     `json:"name"`
	Image       string     `json:"image"`
	Env         []EnvBody  `json:"env"`
	Command     []string   `json:"command,omitempty"`
	Ready       *ReadyBody `json:"ready,omitempty"`
	CPUMillis   int        `json:"cpu_millis,omitempty"`
	MemoryBytes int64      `json:"memory_bytes,omitempty"`
}

// ReadyBody is when a service counts as started.
type ReadyBody struct {
	Kind          string `json:"kind"`
	Run           string `json:"run,omitempty"`
	Port          int    `json:"port,omitempty"`
	Path          string `json:"path,omitempty"`
	EverySeconds  int    `json:"every_seconds"`
	WithinSeconds int    `json:"within_seconds"`
}

// ResourcesBody is the CPU and memory a step asks for; a part that is zero is left to the Station.
type ResourcesBody struct {
	CPUMillis        int   `json:"cpu_millis,omitempty"`
	CPULimitMillis   int   `json:"cpu_limit_millis,omitempty"`
	MemoryBytes      int64 `json:"memory_bytes,omitempty"`
	MemoryLimitBytes int64 `json:"memory_limit_bytes,omitempty"`
}

// WithheldBody is a secret a step names and was given none of.
type WithheldBody struct {
	Name  string `json:"name"`
	Store string `json:"store"`
	Key   string `json:"key"`
	Field string `json:"field,omitempty"`
}

// EnvBody is one variable of the environment the author wrote. It is text, not a secret.
type EnvBody struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// SecretBody is a variable a step reads from a secret: the name of the variable and the reference to resolve on the Station.
type SecretBody struct {
	Name  string `json:"name"`
	Store string `json:"store"`
	Key   string `json:"key"`
	Field string `json:"field,omitempty"`
	// Refs are the patterns on full ref names the secret may be used on; a Station resolves it only for a step whose ref matches one.
	Refs []string `json:"refs"`
}

// CheckoutBody is the options of the clone a Station makes for a step.
type CheckoutBody struct {
	Enabled    bool     `json:"enabled"`
	Depth      int      `json:"depth"`
	Sparse     []string `json:"sparse"`
	Submodules string   `json:"submodules"`
	LargeFiles bool     `json:"large_files"`
}

// ImageBody is the image a step runs in, as written; a Station pins a tag to a digest when the step starts.
type ImageBody struct {
	Ref    string `json:"ref"`
	Digest string `json:"digest,omitempty"`
}

// ReportsBody are the patterns of the files of results a step writes, by what they hold.
type ReportsBody struct {
	Tests []string `json:"tests,omitempty"`
}

// ArtifactBody is a set of files a step keeps.
type ArtifactBody struct {
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
}

// StepResultBody is a Station's report of a step item.
type StepResultBody struct {
	Fence       int64  `json:"fence"`
	Outcome     string `json:"outcome"`
	Code        string `json:"code"`
	ExitCode    *int   `json:"exit_code,omitempty"`
	ImageDigest string `json:"image_digest,omitempty"`
	// Artifacts are the artifacts the Station wrote, by the name the definition gave: the files of each.
	Artifacts []ArtifactResult `json:"artifacts,omitempty"`
	// Outputs are the outputs the Station wrote, and Output the one a step failed for.
	Outputs []OutputResult `json:"outputs,omitempty"`
	Output  string         `json:"output,omitempty"`
	// LogUnfinished says the Station could not end the step's log.
	LogUnfinished bool `json:"log_unfinished,omitempty"`
	// LogRefused is why the server took no more of the log.
	LogRefused string `json:"log_refused,omitempty"`
	// Tests is what the test result files of the step say.
	Tests *TestsResult `json:"tests,omitempty"`
	// Idle says a part had nothing to do, and ItemTimes how long each of its items took.
	Idle      bool    `json:"idle,omitempty"`
	ItemTimes []int64 `json:"item_times,omitempty"`
}

func (h *handlers) heldStep(ctx context.Context, call *api.OrgCall, in PlanFence) (StepWorkBody, error) {
	item, err := itemOfPath(call)
	if err != nil {
		return StepWorkBody{}, flightProblem(err)
	}
	w, err := h.HeldStep(ctx, call.Unit, item, in.Fence)
	if err != nil {
		return StepWorkBody{}, flightProblem(err)
	}
	if w.Refused {
		// What ended the work is kept, and the Station is answered as for an item it does not hold.
		api.KeepAndRefuse(call, flightProblem(ErrNotHeld))
		return StepWorkBody{}, nil
	}
	if w.GitSilent {
		api.KeepAndRefuse(call, flightProblem(ErrGitSilent)) // keeps that the Flight says why the step is held
		return StepWorkBody{}, nil
	}
	named, _ := call.Header("Launchway-Station-Runs")
	return stepWorkBodyOf(w.For(strings.Split(named, ","))), nil
}

func stepWorkBodyOf(w StepWork) StepWorkBody {
	out := StepWorkBody{
		Flight: w.FlightID.String(), Step: w.Step, Attempt: w.Attempt, RepositoryURL: w.RepositoryURL, Commit: w.Commit, Ref: w.Ref, RefKind: w.RefKind, Event: w.Event, SecretsWithheld: w.SecretsWithheld, CredentialWithheld: w.CredentialWithheld, CloneToken: w.CloneToken, GrantHint: w.GrantHint, Run: w.Run, Strict: w.Strict,
		Checkout: CheckoutBody{Enabled: w.Checkout.Enabled, Depth: w.Checkout.Depth, Sparse: nonNil(w.Checkout.Sparse), Submodules: w.Checkout.Submodules, LargeFiles: w.Checkout.LargeFiles},
		Image:    ImageBody{Ref: w.Image.Ref, Digest: w.Image.Digest}, TimeoutSeconds: w.TimeoutSeconds,
		Secrets: []SecretBody{}, Artifacts: []ArtifactBody{},
	}
	out.Env = envBodies(w.Env)
	for _, v := range w.Services {
		body := ServiceBody{Name: v.Name, Image: v.Image.Ref, Env: envBodies(v.Env), Command: v.Command, CPUMillis: v.CPUMillis, MemoryBytes: v.MemoryBytes}
		if v.Ready != nil {
			ready := ReadyBody(*v.Ready)
			body.Ready = &ready
		}
		out.Services = append(out.Services, body)
	}
	if w.Resources != nil {
		resources := ResourcesBody(*w.Resources)
		out.Resources = &resources
	}
	if w.Credential != nil {
		out.Credential = &CredentialRefBody{Store: w.Credential.Store, Key: w.Credential.Key, Field: w.Credential.Field}
	}
	for _, x := range w.Withheld {
		out.Withheld = append(out.Withheld, WithheldBody(x))
	}
	for _, name := range slices.Sorted(maps.Keys(w.Secrets)) {
		ref := w.Secrets[name]
		out.Secrets = append(out.Secrets, SecretBody{Name: name, Store: ref.Store, Key: ref.Key, Field: ref.Field, Refs: w.SecretRefs})
	}
	for _, a := range w.Artifacts {
		out.Artifacts = append(out.Artifacts, ArtifactBody{Name: a.Name, Paths: nonNil(a.Paths)})
	}
	for _, o := range w.Outputs {
		out.Outputs = append(out.Outputs, OutputBody(o))
	}
	for _, o := range w.Inputs {
		out.Inputs = append(out.Inputs, InputBody{ID: o.ID.String(), Step: o.Step, Name: o.Name, Type: o.Type, Path: o.Path, Files: o.Files, Bytes: o.Bytes, SHA256: o.SHA256})
	}
	if w.Split != nil {
		split := PartWorkBody(*w.Split)
		out.Split = &split
	}
	if len(w.Tests) > 0 {
		out.Reports = &ReportsBody{Tests: w.Tests}
	}
	return out
}

// envBodies is an environment by name.
func envBodies(env map[string]string) []EnvBody {
	out := make([]EnvBody, 0, len(env))
	for _, name := range slices.Sorted(maps.Keys(env)) {
		out = append(out, EnvBody{Name: name, Value: env[name]})
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// readInput gives a Station the files of a step that the step it holds needs.
func (h *handlers) readInput(ctx context.Context, call *api.OrgCall, _ api.None) (api.File, error) {
	item, err := itemOfPath(call)
	if err != nil {
		return api.File{}, flightProblem(err)
	}
	id, err := uuid.Parse(call.Path("input"))
	if err != nil {
		return api.File{}, flightProblem(ErrNoOutput)
	}
	asked, _ := call.Query("fence")
	fence, err := strconv.ParseInt(asked, 10, 64)
	if err != nil {
		return api.File{}, flightProblem(ErrNotHeld)
	}
	file, err := h.OutputFile(ctx, call.Unit, item, fence, id)
	if err != nil {
		return api.File{}, flightProblem(err)
	}
	return file, nil
}

func (h *handlers) finishStep(ctx context.Context, call *api.OrgCall, in StepResultBody) (PlanFinishedBody, error) {
	item, err := itemOfPath(call)
	if err != nil {
		return PlanFinishedBody{}, flightProblem(err)
	}
	replayed, err := h.FinishStep(ctx, call.Unit, item, StepResult(in))
	if err != nil {
		return PlanFinishedBody{}, flightProblem(err)
	}
	return PlanFinishedBody{Replayed: replayed}, nil
}
