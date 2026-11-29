package engine

// JobReports is what a runner collects after a step.
type JobReports struct {
	Tests []string `json:"tests"` // globs, relative to the workspace
	// MaxBytes is how many bytes of report files the server accepts for
	// one attempt; the runner sends no more.
	MaxBytes int64 `json:"max_bytes"`
	// Findings are globs of SARIF files, and FindingsMaxBytes how many
	// bytes of them the server accepts (schema 12).
	Findings         []string `json:"findings,omitempty"`
	FindingsMaxBytes int64    `json:"findings_max_bytes,omitempty"`
	// Coverage are globs of coverage reports, and CoverageMaxBytes how many
	// bytes of them the server accepts (schema 18). Only runners with
	// FeatureCoverage are given steps that declare them.
	Coverage         []string `json:"coverage,omitempty"`
	CoverageMaxBytes int64    `json:"coverage_max_bytes,omitempty"`
	JobReportsDebrief
}

// Result is how a step attempt ended, as reported by its runner.
type Result struct {
	// Cause says why a failed or lost attempt ended, in the terms of retry.on:
	// "infrastructure" (an image that cannot be pulled, a pod that was lost, a
	// workspace or artifacts that could not be prepared, a refusal), "timeout"
	// or "exit". Older runners send none, and the server then works it out
	// from the error text (see failureCause).
	Cause    string            `json:"cause,omitempty"`
	Outcome  string            `json:"outcome"` // succeeded, failed, canceled, lost (the machinery failed; run it again) or refused (OutcomeRefused)
	ExitCode *int              `json:"exit_code,omitempty"`
	Error    string            `json:"error,omitempty"`
	Outputs  map[string]string `json:"outputs,omitempty"`
	// Excerpt is, for a failed step, the last few lines it wrote: on stderr
	// if it wrote any, else on stdout. The runner masks secrets in it as in
	// the log; the server keeps at most MaxExcerptBytes of it.
	Excerpt  string `json:"excerpt,omitempty"`
	WaitCode string `json:"wait_code,omitempty"` // for the outcome waiting: why (quota_full, cluster_full); Error is the sentence
	// Tests, for a step that declares test reports, is what the runner
	// collected once the step ended, whether it passed or failed: nil if it
	// collected nothing (a runner that does not know reports, or one that is
	// shutting down).
	Tests *CollectedReports `json:"tests,omitempty"`
	// Findings, for a step that declares reports.findings, are the SARIF
	// files the runner collected, like Tests (schema 12).
	Findings *CollectedReports `json:"findings,omitempty"`
	// Coverage, for a step that declares reports.coverage, are the coverage
	// reports the runner collected, like Tests (schema 18).
	Coverage *CollectedReports `json:"coverage,omitempty"`
	// Deploy, for a deploy runner's action, is what it did.
	Deploy *DeployFacts `json:"deploy,omitempty"`
	// Image, for an image step, is what it made (schema 15): also when it
	// failed after building (a scan that failed it, a push that failed).
	Image *ImageRecord `json:"image,omitempty"`
	// Verify, for a verify step, is what the runner adds to the verdict
	// (schema 19); AI, for an ai step, what the call used.
	Verify *VerifyResult `json:"verify,omitempty"`
	AI     *AIRecord     `json:"ai,omitempty"`
	Caches []CacheResult `json:"caches,omitempty"` // what each cache did (schema 25)
	Notes  []StepNote    `json:"notes,omitempty"`  // the summary and annotations a custom step wrote (schema 63)
	Usage  *StepUsage    `json:"usage,omitempty"`  // what the attempt used (schema 54)
}

// CollectedReports are the report files a runner found after a step, and
// what it has to say about collecting them.
type CollectedReports struct {
	Files []ReportFile `json:"files"`
	// Notes say what was not collected and why: globs that matched no
	// file, files cut short, limits reached. The runner also writes them in
	// the step's log.
	Notes []string `json:"notes,omitempty"`
	// Workspace is where the step saw its workspace (/workspace in a
	// container), so that absolute paths in reports can be read as paths
	// in it (schema 18).
	Workspace string `json:"workspace,omitempty"`
}

// ReportFile is one report file, as the runner read it.
type ReportFile struct {
	Path string `json:"path"` // relative to the workspace
	Data []byte `json:"data"`
	// Size is the file's size when the runner knows it. Cut says the runner
	// kept only the start of the file, len(Data) bytes, because of its
	// limits.
	Size int64 `json:"size,omitempty"`
	Cut  bool  `json:"cut,omitempty"`
}

// LogLine is one line of a step's output.
type LogLine struct {
	Seq    int    `json:"seq"`
	At     int64  `json:"at"`
	Stream string `json:"stream"` // stdout, stderr or system
	Text   string `json:"text"`
}
