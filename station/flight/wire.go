package flight

import "github.com/jk-magic-creations/launchway-kernel/station/agent"

// The shapes of the module's routes, as the contract says them (modules/pipelines/contract.yaml): the module's fields, named alike.

// fenceBody asks for the work an item holds.
type fenceBody struct {
	Fence int64 `json:"fence"`
}

// credentialRef is a credential as a reference: the Station resolves it and sends the value to the repository's origin only.
type credentialRef struct {
	Store string `json:"store"`
	Key   string `json:"key"`
	Field string `json:"field,omitempty"`
}

// planWork is where to read the definition of a Flight from.
type planWork struct {
	RepositoryURL string         `json:"repository_url"`
	Credential    *credentialRef `json:"credential,omitempty"`
	// CloneToken is the server's run-only credential of a repository it hosts: a secret, held in memory only.
	CloneToken     string `json:"clone_token,omitempty"`
	Ref            string `json:"ref"`
	DefinitionPath string `json:"definition_path"`
}

// planResult is what the Station read.
type planResult struct {
	Fence      int64  `json:"fence"`
	Outcome    string `json:"outcome"`
	Code       string `json:"code"`
	Commit     string `json:"commit,omitempty"`
	RefKind    string `json:"ref_kind,omitempty"`
	Definition string `json:"definition,omitempty"`
}

// The codes of a plan result.
const (
	planRead         = "read"
	planNoRef        = "no_ref"
	planNoFile       = "no_file"
	planFileTooLarge = "file_too_large"
	planDenied       = "credential_refused"
	planGitFailed    = "git_failed"
	planNoRepository = "no_repository"
	planUnreachable  = "unreachable"
)

type checkoutWork struct {
	Enabled    bool     `json:"enabled"`
	Depth      int      `json:"depth"`
	Sparse     []string `json:"sparse"`
	Submodules string   `json:"submodules"`
	LargeFiles bool     `json:"large_files"`
}

type envWork struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type secretWork struct {
	Name  string `json:"name"`
	Store string `json:"store"`
	Key   string `json:"key"`
	Field string `json:"field,omitempty"`
	// Refs are the patterns on full ref names the secret may be used on, as the server says them; the Station checks them again.
	Refs []string `json:"refs"`
}

// withheldWork is a secret the step names and the server gave none of: its name and where it is kept, never a value.
type withheldWork struct {
	Name  string `json:"name"`
	Store string `json:"store"`
	Key   string `json:"key"`
	Field string `json:"field,omitempty"`
}

// serviceWork is a service to start beside the step.
type serviceWork struct {
	Name        string     `json:"name"`
	Image       string     `json:"image"`
	Env         []envWork  `json:"env"`
	Command     []string   `json:"command,omitempty"`
	Ready       *readyWork `json:"ready,omitempty"`
	CPUMillis   int        `json:"cpu_millis,omitempty"`
	MemoryBytes int64      `json:"memory_bytes,omitempty"`
}

// readyWork is when a service counts as started: Kind is run, tcp or http.
type readyWork struct {
	Kind          string `json:"kind"`
	Run           string `json:"run,omitempty"`
	Port          int    `json:"port,omitempty"`
	Path          string `json:"path,omitempty"`
	EverySeconds  int    `json:"every_seconds"`
	WithinSeconds int    `json:"within_seconds"`
}

// resourcesWork is the size a step asks for; a zero part was not asked for.
type resourcesWork struct {
	CPUMillis        int   `json:"cpu_millis,omitempty"`
	CPULimitMillis   int   `json:"cpu_limit_millis,omitempty"`
	MemoryBytes      int64 `json:"memory_bytes,omitempty"`
	MemoryLimitBytes int64 `json:"memory_limit_bytes,omitempty"`
}

// stepWork is everything needed to run one attempt of a step.
type stepWork struct {
	Flight        string         `json:"flight"`
	Step          string         `json:"step"`
	Attempt       int            `json:"attempt"`
	RepositoryURL string         `json:"repository_url"`
	Credential    *credentialRef `json:"credential,omitempty"`
	CloneToken    string         `json:"clone_token,omitempty"`
	Commit        string         `json:"commit"`
	// Ref and RefKind say what the Flight was started for, and Event what started it, when the module says so. A rule of the Station's
	// ceiling limited by branch or event matches only a branch and an event it was told of.
	Ref      string       `json:"ref,omitempty"`
	RefKind  string       `json:"ref_kind,omitempty"`
	Event    string       `json:"event,omitempty"`
	Checkout checkoutWork `json:"checkout"`
	Image    struct {
		Ref    string `json:"ref"`
		Digest string `json:"digest,omitempty"`
	} `json:"image"`
	Run            string       `json:"run"`
	Env            []envWork    `json:"env"`
	Secrets        []secretWork `json:"secrets"`
	TimeoutSeconds int          `json:"timeout_seconds"`
	Strict         string       `json:"strict"`
	// Services run beside the step, and Resources is what it asks for of CPU and memory.
	Services  []serviceWork `json:"services,omitempty"`
	Resources resourcesWork `json:"resources"`
	// Artifacts are the named sets of files the step keeps, sorted by name: the place of a set in the list is its slot on the server.
	Artifacts []artifactWork `json:"artifacts"`
	// Outputs are what the step hands to the steps that need it, sorted by name as the artifacts are, and Inputs what those it needs handed on.
	Outputs []outputWork `json:"outputs,omitempty"`
	Inputs  []inputWork  `json:"inputs,omitempty"`
	// Reports are the files of results the step writes, which the Station reads when it ends.
	Reports reportsWork `json:"reports"`
	// Split is set for a part of a divided step.
	Split *splitWork `json:"split,omitempty"`
	// SecretsWithheld says why the server gave the step none of the secrets it names (unlinked, ref_not_allowed, no_grant), Withheld lists
	// them, GrantHint says what grant is missing, and CredentialWithheld says why the clone credential was not given. Names and hints
	// only: the Station shows them in the step's log line.
	SecretsWithheld    string         `json:"secrets_withheld,omitempty"`
	Withheld           []withheldWork `json:"withheld,omitempty"`
	GrantHint          string         `json:"grant_hint,omitempty"`
	CredentialWithheld string         `json:"credential_withheld,omitempty"`
}

// splitWork is a part of a divided step: the commands that list what there is to do, and which part of how many this is.
type splitWork struct {
	List  string `json:"list"`
	Part  int    `json:"part"`
	Parts int    `json:"parts"`
}

// listBody is what the list of a part printed.
type listBody struct {
	Fence int64    `json:"fence"`
	Items []string `json:"items"`
}

// shareBody is what a part has to do, or how its list differs from the one the step was divided by.
type shareBody struct {
	Items        []string `json:"items"`
	DealtBy      string   `json:"dealt_by"`
	ExpectedMs   int64    `json:"expected_ms"`
	Differs      bool     `json:"differs"`
	Missing      []string `json:"missing"`
	New          []string `json:"new"`
	MissingCount int      `json:"missing_count"`
	NewCount     int      `json:"new_count"`
}

// stepResult is how an attempt ended.
type stepResult struct {
	Fence       int64  `json:"fence"`
	Outcome     string `json:"outcome"`
	Code        string `json:"code"`
	ExitCode    *int   `json:"exit_code,omitempty"`
	ImageDigest string `json:"image_digest,omitempty"`
	// Artifacts are the sets of files the Station sent and ended, with the files of each.
	Artifacts []artifactResult `json:"artifacts,omitempty"`
	// Outputs are the outputs the Station sent. Output is the one a step failed for.
	Outputs []outputResult `json:"outputs,omitempty"`
	Output  string         `json:"output,omitempty"`
	// Tests is what the test result files of the step say, for a step that names some.
	Tests *testsResult `json:"tests,omitempty"`
	// LogUnfinished says the server did not take all of the step's log, so it is not kept.
	LogUnfinished bool `json:"log_unfinished,omitempty"`
	// LogRefused is why the server took no more of the log, a word of refusalOf, and empty for a log that ended otherwise.
	LogRefused string `json:"log_refused,omitempty"`
	// Idle says the part of a divided step had nothing to do, and ItemTimes how long each of its items took, -1 for one nobody timed.
	Idle      bool    `json:"idle,omitempty"`
	ItemTimes []int64 `json:"item_times,omitempty"`
}

// The codes of a step result.
const (
	stepOK                = "ok"
	stepScriptExit        = "script_exit"
	stepTimeout           = "timeout"
	stepCouldNotRun       = "could_not_run"
	stepSecretUnavailable = "secret_unavailable"
	stepOther             = "other"
	// stepOutputMissing, stepOutputTooLarge, stepOutputUnusable and stepOutputNotKept are for commands that ended well and an output that cannot be handed on;
	// stepInputUnavailable is for a step that was not started without the files it needs.
	stepOutputMissing    = "output_missing"
	stepOutputTooLarge   = "output_too_large"
	stepOutputUnusable   = "output_unusable"
	stepOutputNotKept    = "output_not_kept"
	stepInputUnavailable = "input_unavailable"
	// stepListFailed, stepListTooLong, stepListEmpty and stepListDiffers are for a part of a divided step whose list was no use, so its commands did not run.
	stepListFailed  = agent.CodeListFailed
	stepListTooLong = agent.CodeListTooLong
	stepListEmpty   = "list_empty"
	stepListDiffers = "list_differs"
	// stepCanceled: the server asked for the step to be stopped, and it did not end by itself before.
	stepCanceled = "canceled"
	// stepRefused and stepUnreachable: the step's checkout could not read the repository, by the reason.
	stepRefused     = planDenied
	stepUnreachable = planUnreachable
)

const (
	outcomeSucceeded = "succeeded"
	outcomeFailed    = "failed"
)
