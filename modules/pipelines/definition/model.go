package definition

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// SchemaVersion is the highest version of the normalized definition this package reads and writes. The version
// of one Definition is the lowest that can read it (see Definition.Schema): it rises only when a definition
// uses a key that an older reader would misread, so a definition written today stays readable as the format
// grows. A reader that meets a higher version refuses the definition and leaves it alone (PIPE-14).
//
// Version 2 added retry, on_failure and if_disconnected: a reader of version 1 would run such a step once, fail the Flight, and let a step
// that has to end with its connection run on. Version 3 added when: failed and always, services, resources, the test results of reports and
// station: a reader of version 2 would run such a step at the wrong time, without the database or the memory it needs, or on the pipeline's
// own pool where the file chose other Stations, and read no tests. Version 4 added sandbox and split: a reader of version 3 would run a
// strict step with root, and the whole of a divided step once for each of its parts. A key that a released reader does not run is of a new
// version, also when that reader has a field for it, which it would leave out.
const SchemaVersion = 4

// heldSchema is the version of a definition that holds a setting written ahead of what runs it. Parse gives no
// such definition, and Decode refuses one, so that nothing runs a definition while leaving a setting of it out.
const heldSchema = 5

// ErrNewerSchema is returned by Decode for a definition that needs a newer reader than this package.
var ErrNewerSchema = errors.New("the definition needs a newer version of the format than this reader knows")

// Definition is a pipeline definition after it has been read, checked and normalized: defaults are applied to
// every step, every list is present (empty, never null), and nothing of the file's layout (comments, order of
// keys, flow or block style, positions) is kept. Its JSON form is stable: the same meaning always gives the
// same bytes, so it can be stored by hash and sent to a Station.
//
// A Definition holds no secret value and no value of any expression: a secret is a reference to be resolved
// on the Station, and a condition is text with the version of the language it was checked under.
type Definition struct {
	// Schema is the lowest version of this format that can read the definition.
	Schema int `json:"schema"`
	// Name is the pipeline's name: the pipeline key of the file, or the file's name when the file gives none.
	Name string `json:"name"`
	// On says what starts a Flight. Empty means manual start only.
	On Triggers `json:"on"`
	// Checkout is the clone step the planner adds (PIPE-26).
	Checkout Checkout `json:"checkout"`
	// Supersede says that the Flight of a newer push to a branch cancels those of older ones: nil when the file writes none, which means
	// that it does not, but for the changes to one pull request, where nil means that it does. SupersedeDefaultBranch says so for the default branch of the repository too.
	Supersede              *bool `json:"supersede,omitempty"`
	SupersedeDefaultBranch bool  `json:"supersede_default_branch,omitempty"`
	// Workspace says what is left out of the workspace that travels between steps.
	Workspace *Workspace `json:"workspace,omitempty"`
	// Inputs are the values a run is started with, in the order the file declares them.
	Inputs []Input `json:"inputs,omitempty"`
	// Services are the service containers by name.
	Services map[string]Service `json:"services,omitempty"`
	// Station is where the steps run that say nothing else (see StationOf); nil means the pipeline's own pool.
	Station *Station `json:"station,omitempty"`
	// Sandbox is SandboxStrict or empty: strict takes root in the container from every step (see StrictOf).
	Sandbox string `json:"sandbox,omitempty"`
	// Steps are the steps in the order the file wrote them.
	Steps []Step `json:"steps"`
}

// Triggers are the events that start a Flight. A nil trigger is not set.
type Triggers struct {
	Push        *PushTrigger        `json:"push,omitempty"`
	PullRequest *PullRequestTrigger `json:"pull_request,omitempty"`
}

// PushTrigger starts a Flight on a push.
type PushTrigger struct {
	// AllBranches is true when the file lists no branch and no tag: the pipeline starts for a push to any branch,
	// and for no tag. A list of branches or of tags narrows it, and AllBranches is then false. Tags are in the
	// trigger only when listed.
	AllBranches bool     `json:"all_branches"`
	Branches    []string `json:"branches"`
	Tags        []string `json:"tags"`
	Paths       []string `json:"paths"`
	PathsIgnore []string `json:"paths_ignore"`
}

// PullRequestTrigger starts a Flight for a pull request. With no Into it matches every pull request.
type PullRequestTrigger struct {
	Into        []string `json:"into"`
	Paths       []string `json:"paths"`
	PathsIgnore []string `json:"paths_ignore"`
}

// Submodules values of Checkout.Submodules.
const (
	SubmodulesOff       = "off"
	SubmodulesOn        = "on"
	SubmodulesRecursive = "recursive"
)

// Checkout is the options of the clone step. When Enabled is false the file wrote checkout: false and the
// other fields are the defaults, which mean nothing. A step the file names checkout replaces the clone step
// too (PIPE-26); that is the planner's to see, because it is a fact about the steps.
type Checkout struct {
	Enabled bool `json:"enabled"`
	// Depth is the number of commits fetched: 1 by default, 0 for the whole history.
	Depth      int      `json:"depth"`
	Sparse     []string `json:"sparse"`
	Submodules string   `json:"submodules"`
	LargeFiles bool     `json:"large_files"`
}

// Step is one step: an image and the commands run in it.
type Step struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Kind is empty for a step that runs commands, and otherwise approval, image, deploy, verify or rollback.
	Kind string `json:"kind,omitempty"`
	// Image is the image a step that runs commands runs in; the other kinds have none.
	Image Image `json:"image,omitzero"`
	// Run is the commands, run with sh -e. It is text: nothing is ever placed into it (PIPE-7).
	Run string `json:"run,omitempty"`
	// Needs are the steps that must finish first, in the order the file wrote them.
	Needs []string `json:"needs"`
	// When is the condition under which the step runs; nil means always.
	When           *Condition                `json:"when,omitempty"`
	TimeoutSeconds int                       `json:"timeout_seconds"`
	Env            map[string]string         `json:"env"`
	Secrets        map[string]keys.SecretRef `json:"secrets"`
	Artifacts      []Artifact                `json:"artifacts"`
	// Outputs are the files and directories the step hands to the steps that need it, sorted by name.
	Outputs []Output `json:"outputs,omitempty"`
	// Services are the names of the services the step starts, sorted. Empty when the pipeline has none or the
	// step wrote services: []; a step that wrote no services starts every service, and lists them all here.
	Services []string `json:"services,omitempty"`
	// Resources is nil when the step says nothing about CPU and memory.
	Resources *Resources `json:"resources,omitempty"`
	// After is AfterFailed or AfterAlways for a step that does not ask for the success of what is before it, else empty.
	After string `json:"after,omitempty"`
	// Retry is nil when neither the step nor defaults say anything.
	Retry *Retry `json:"retry,omitempty"`
	// OnFailure is OnFailureContinue or empty, which is stop.
	OnFailure string `json:"on_failure,omitempty"`
	// IfDisconnected is IfDisconnectedStop or empty, which is continue.
	IfDisconnected string `json:"if_disconnected,omitempty"`
	// Station is the step's own Station; nil means the pipeline's.
	Station *Station `json:"station,omitempty"`
	// Sandbox is SandboxStrict or empty (see StrictOf).
	Sandbox string `json:"sandbox,omitempty"`
	// Split is how the step is divided into parts; nil for one that is not. Member says which part a step is, once the parts were made (Expand).
	Split  *Split  `json:"split,omitempty"`
	Member *Member `json:"member,omitempty"`
	// Body holds the keys of a step that does not run commands, read and checked by kind (see body.go): numbers are
	// whole or decimal, durations are seconds, a value is { text }, { output }, { run } or { input }, and a key
	// left out or written with its default is not in it.
	Body map[string]any `json:"body,omitempty"`
	// Cache are the step's caches, sorted by name; the defaults' when the step writes none.
	Cache []Cache `json:"cache,omitempty"`
	// Reports are the files the platform reads once the step ends.
	Reports *Reports `json:"reports,omitempty"`
}

// Workspace is the file's workspace hints.
type Workspace struct {
	// Exclude are paths left out of the workspace that is carried from step to step, sorted.
	Exclude []string `json:"exclude"`
}

// Station says which Stations may run work: those of a pool, with all of the labels. Either may be empty, not both.
type Station struct {
	Pool   string   `json:"pool,omitempty"`
	Labels []string `json:"labels"`
}

// SandboxStrict is the one value of sandbox: the step has nothing of root.
const SandboxStrict = "strict"

// StrictOf is why the file has a step run strict and where that is changed, "" when it does not.
func (d *Definition) StrictOf(s Step) string {
	switch {
	case s.Sandbox != "":
		return "the step says sandbox: strict. To allow installs, remove that line from the pipeline file"
	case d.Sandbox != "":
		return "the pipeline file says sandbox: strict. To allow installs, remove that line"
	}
	return ""
}

// StationOf is where a step runs as the file says it, the one place the two station keys are combined. pool is the step's, else the
// file's, else "" for the pipeline's own pool. labels are those of the step's station when the step writes one, else those of the
// file's: the two are never added together, so a step that names another pool does not carry labels meant for the first.
func (d *Definition) StationOf(s Step) (pool string, labels []string) {
	own := s.Station
	if own == nil {
		own = d.Station
	}
	if own != nil {
		pool = own.Pool
		if len(own.Labels) > 0 {
			labels = own.Labels
		}
	}
	if pool == "" && d.Station != nil {
		pool = d.Station.Pool
	}
	return pool, labels
}

// Service is a container that runs beside the steps that name it.
type Service struct {
	Image   Image             `json:"image"`
	Env     map[string]string `json:"env"`
	Command []string          `json:"command,omitempty"`
	Ready   *Ready            `json:"ready,omitempty"`
	// CPUMillis and MemoryBytes are what the service is promised; zero is the Station's default.
	CPUMillis   int   `json:"cpu_millis,omitempty"`
	MemoryBytes int64 `json:"memory_bytes,omitempty"`
}

// Ready values of Ready.Kind.
const (
	ReadyRun  = "run"
	ReadyTCP  = "tcp"
	ReadyHTTP = "http"
)

// Ready is when a service counts as started.
type Ready struct {
	Kind string `json:"kind"`
	// Run is the command of a run check.
	Run string `json:"run,omitempty"`
	// Port is the port of a tcp or http check, on localhost.
	Port int `json:"port,omitempty"`
	// Path is the path of an http check.
	Path          string `json:"path,omitempty"`
	EverySeconds  int    `json:"every_seconds"`
	WithinSeconds int    `json:"within_seconds"`
}

// Resources are the CPU and memory of a step. A limit is never below what is promised; zero means not written.
type Resources struct {
	CPUMillis        int   `json:"cpu_millis,omitempty"`
	CPULimitMillis   int   `json:"cpu_limit_millis,omitempty"`
	MemoryBytes      int64 `json:"memory_bytes,omitempty"`
	MemoryLimitBytes int64 `json:"memory_limit_bytes,omitempty"`
}

// The values of After: the step runs when a step before it failed, or however those ended, also when the Flight was canceled.
const (
	AfterFailed = flight.AfterFailed
	AfterAlways = flight.AfterAlways
)

// OnFailureContinue is the OnFailure of a step whose failure does not stop the pipeline.
const OnFailureContinue = "continue"

// IfDisconnectedStop is the IfDisconnected of a step that its Station ends when it cannot reach the server.
const IfDisconnectedStop = "stop"

// Retry is how a failed step is tried again.
type Retry struct {
	// Times is the extra attempts, 0 to 10; 0 is no retry.
	Times       int `json:"times"`
	WaitSeconds int `json:"wait_seconds,omitempty"`
	// Backoff multiplies the pause for each retry after the first; 1 when not written and a wait is.
	Backoff int `json:"backoff,omitempty"`
	// On are the causes retried, sorted; empty means every cause.
	On []string `json:"on"`
}

// Image is an image reference that names its registry and is either pinned by a digest or a tag the Station
// pins to a digest when the step starts (STN-7). Whether the registry is one the Organization connected is the
// planner's to decide: it has the connections, this package has only the file.
type Image struct {
	// Ref is the reference as written.
	Ref        string `json:"ref"`
	Registry   string `json:"registry"`
	Repository string `json:"repository"`
	Tag        string `json:"tag,omitempty"`
	Digest     string `json:"digest,omitempty"`
	// Pinned is true when the reference carries a digest, so nothing is left to resolve at start.
	Pinned bool `json:"pinned"`
}

// Condition is a CEL expression that decides whether a step runs. Language is the version of the expression
// language it was checked under, which it keeps for as long as it is stored (EXP-7).
type Condition struct {
	If       string `json:"if"`
	Language int    `json:"language"`
}

// Artifact is a set of files a step keeps for download, taken from the workspace.
type Artifact struct {
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
}

// JSON returns the stable JSON form of the definition, indented for reading and storage by hash.
func (d *Definition) JSON() ([]byte, error) {
	return marshal(d)
}

// marshal writes v as indented JSON that keeps < > & as they are, and ends with a newline.
func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("writing JSON: %w", err)
	}
	return buf.Bytes(), nil
}

// Decode reads the JSON form back. It refuses an unknown field and a definition that needs a newer reader
// (ErrNewerSchema): a reader must not run what it does not understand. It trusts the rest: the text it reads
// was written by JSON after a check, and Decode does not check it again.
func Decode(data []byte) (*Definition, error) { return decode(data, SchemaVersion) }

// decode reads a definition of at most the version newest.
func decode(data []byte, newest int) (*Definition, error) {
	version, err := schemaMember(data)
	if err != nil {
		return nil, fmt.Errorf("reading the definition: %w", err)
	}
	if version > newest {
		return nil, fmt.Errorf("%w: it needs version %d and this reader knows %d", ErrNewerSchema, version, newest)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var d Definition
	if err := dec.Decode(&d); err != nil {
		return nil, fmt.Errorf("reading the definition: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("reading the definition: text after the end of the definition")
	}
	return &d, nil
}

// schemaMember reads the version of a definition from its top level, which must have exactly one member named
// schema, in lower case, holding a whole number. The JSON reader of the standard library matches names without
// regard to case and keeps the last of a repeated member, which would let two readers see two versions in one
// text.
func schemaMember(data []byte) (int, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return 0, errors.New("a definition is a JSON object")
	}
	version, found := 0, false
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return 0, err
		}
		name, isName := tok.(string)
		if !isName {
			return 0, errors.New("a definition is a JSON object")
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return 0, err
		}
		switch {
		case name == "schema" && found:
			return 0, errors.New("the schema member is repeated")
		case name == "schema":
			n, err := strconv.Atoi(string(value))
			if err != nil || n < 1 {
				return 0, errors.New("the schema member is not a whole number of 1 or more")
			}
			version, found = n, true
		case strings.EqualFold(name, "schema"):
			return 0, fmt.Errorf("the member %q is not the member schema", clip(name, 20))
		}
	}
	if !found {
		return 0, errors.New("the definition has no schema member")
	}
	return version, nil
}

// schemaRequired is the lowest version of the format that can read the definition. A setting that is not run yet
// (workspace, cache, reports other than the paths of tests, a kind of step) raises it past what any reader knows, for the
// definitions that hold it and no others.
func schemaRequired(d *Definition) int {
	version := 1
	if d.Workspace != nil {
		version = heldSchema
	}
	if len(d.Services) > 0 || d.Station != nil {
		version = max(version, 3)
	}
	if d.Sandbox != "" {
		version = max(version, 4)
	}
	for _, s := range d.Steps {
		version = max(version, s.schemaRequired())
	}
	return version
}

// schemaRequired is the lowest version of the format that can read the step.
func (s Step) schemaRequired() int {
	switch {
	case len(s.Cache) > 0 || s.Reports.held() || s.Kind != "":
		return heldSchema
	case s.Sandbox != "" || s.Split != nil:
		return 4
	case s.After != "" || s.Resources != nil || s.Reports != nil || s.Station != nil:
		return 3
	case s.Retry != nil || s.OnFailure != "" || s.IfDisconnected != "":
		return 2
	}
	return 1
}

// size estimates the bytes of text the definition holds, for the limit on its growth.
func (d *Definition) size() int {
	n := textSize(len(d.Name))
	if d.On.Push != nil {
		n.add(d.On.Push.Branches...)
		n.add(d.On.Push.Tags...)
		n.add(d.On.Push.Paths...)
		n.add(d.On.Push.PathsIgnore...)
	}
	if d.On.PullRequest != nil {
		n.add(d.On.PullRequest.Into...)
		n.add(d.On.PullRequest.Paths...)
		n.add(d.On.PullRequest.PathsIgnore...)
	}
	n.add(d.Checkout.Sparse...)
	if d.Workspace != nil {
		n.add(d.Workspace.Exclude...)
	}
	n.station(d.Station)
	for name, sv := range d.Services {
		n.service(name, sv)
	}
	for _, s := range d.Steps {
		copies := 1
		if s.Split != nil && s.Member == nil {
			copies = s.Split.Most()
		}
		var one textSize
		one.step(s)
		n += one * textSize(copies)
	}
	return int(n)
}

// textSize counts the text a definition holds.
type textSize int

func (n *textSize) add(ss ...string) {
	for _, s := range ss {
		*n += textSize(len(s) + 8)
	}
}

func (n *textSize) station(s *Station) {
	if s != nil {
		n.add(s.Pool)
		n.add(s.Labels...)
	}
}

func (n *textSize) env(env map[string]string) {
	for k, v := range env {
		n.add(k, v)
	}
}

func (n *textSize) service(name string, sv Service) {
	n.add(name, sv.Image.Ref)
	n.add(sv.Command...)
	n.env(sv.Env)
	if sv.Ready != nil {
		n.add(sv.Ready.Run, sv.Ready.Path)
	}
	*n += 128
}

func (n *textSize) step(s Step) {
	n.add(s.Name, s.Description, s.Image.Ref, s.Image.Registry, s.Image.Repository, s.Image.Tag, s.Image.Digest, s.Run)
	n.add(s.Needs...)
	if s.When != nil {
		n.add(s.When.If)
	}
	n.env(s.Env)
	for k, r := range s.Secrets {
		n.add(k, r.Store, r.Key, r.Field)
	}
	for _, a := range s.Artifacts {
		n.add(a.Name)
		n.add(a.Paths...)
	}
	for _, o := range s.Outputs {
		n.add(o.Name, o.Type, o.Path)
	}
	n.add(s.Services...)
	for _, c := range s.Cache {
		n.cache(c)
	}
	n.reports(s.Reports)
	n.station(s.Station)
	if s.Split != nil {
		n.add(s.Split.List)
	}
	*n += 128
}

func (n *textSize) cache(c Cache) {
	n.add(c.Name, c.Key.Text, c.Share)
	n.add(c.Paths...)
	n.add(c.Key.Files...)
	for _, v := range c.Key.Versions {
		n.add(v.Run, v.File)
	}
}

func (n *textSize) reports(r *Reports) {
	if r == nil {
		return
	}
	n.add(r.Findings...)
	n.add(r.SBOM...)
	if r.Tests != nil {
		n.add(r.Tests.Paths...)
		n.add(r.Tests.Attachments)
	}
	if r.Coverage != nil {
		n.add(r.Coverage.Paths...)
	}
	for _, h := range r.HTML {
		n.add(h.Name, h.Path, h.Index)
	}
}
