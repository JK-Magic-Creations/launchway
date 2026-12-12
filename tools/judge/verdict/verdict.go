// Package verdict holds the judge's decisions, with no input or output of its own: which paths are protected and
// which of them a change touched, which inputs are refused before anything runs, what the exit status is, and what
// the owner is shown. Every function is pure, so each rule of the published contract is tested here alone.
//
// The exit statuses are the contract of docs/development/gates/judge.md:
//
//	0  the verdict is pass and no protected path changed
//	1  the verdict is fail, an input was refused, the history cannot be trusted, or an approval could not be given
//	3  the verdict is pass, a protected path changed, the change's own gates pass: the owner must approve
//	4  the base's gates failed, a protected path changed, the change's own gates pass and the comparison of the
//	   protected files ran: only an explicit approve-despite action of the owner may merge it
//
// What "loosened" means is not decided here: Compare runs the comparison of tools/protect/check over two fresh
// exports of the protected files, and its result is information for the owner, never the verdict.
package verdict

// Status is an exit status of the judge.
type Status int

// The exit statuses of the contract.
const (
	Pass           Status = 0
	Fail           Status = 1
	Approve        Status = 3
	ApproveDespite Status = 4
)

// FailKind says why a verdict is a failure: the base's gates failed (Gates), or the inputs were refused or a run
// changed something the judge trusts (Integrity). Only a failure of the gates can be approved despite the base.
type FailKind int

// The kinds of failure.
const (
	NoFailure FailKind = iota
	Gates
	Integrity
)

// Own is the outcome of the change's own gates.
type Own int

// The outcomes of the change's own gates.
const (
	OwnSkipped Own = iota
	OwnPass
	OwnFail
)

// Comparison is the outcome of the comparison of the protected files.
type Comparison int

// The outcomes of the comparison: it did not run, it found nothing it knows how to call a loosening, it found a
// loosening, or it could not read a tree (its own failure, never a loosening and never silence).
const (
	NotCompared Comparison = iota
	NothingLoosened
	Loosened
	CompareFailed
)

// Outcome is everything the exit status depends on.
type Outcome struct {
	Bootstrap bool
	// Changed lists the protected paths the change touched, and the go.mod and go.sum findings.
	Changed  []string
	Verdict  bool
	FailKind FailKind
	Reason   string
	Own      Own
	Compared Comparison
}

// Decision is the exit status and the one line that says why.
type Decision struct {
	Status  Status
	Message string
	// Despite is true for status 4.
	Despite bool
}
