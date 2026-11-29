// Package dbadapter is the contract between the database delivery helper and
// whatever reads its answer. An adapter turns one verb into a database
// engine's own command and turns the engine's output into one Result, a JSON
// document written to a file. This package holds the types, the error kinds,
// the exit codes and the size limits; it uses the standard library only so
// that any program, inside or outside the product, can link it.
package dbadapter

import (
	"regexp"
	"strings"
)

// Format is the value of Result.Format: the name and version of the document.
const Format = "launchway-db/1"

// Verb names one thing an adapter can be asked to do.
type Verb string

const (
	VerbDescribe Verb = "describe" // engine, version, supported verbs, transactional DDL
	VerbCurrent  Verb = "current"  // the revisions the database is at
	VerbPending  Verb = "pending"  // changes between current and the target
	VerbPreview  Verb = "preview"  // the SQL the pending changes would run
	VerbApply    Verb = "apply"    // apply up to the target
	VerbVerify   Verb = "verify"   // applied changes match the files
	VerbRevert   Verb = "revert"   // go back to a revision (not supported yet)
	VerbMark     Verb = "mark"     // record a revision without running it (not supported yet)
)

// Verbs lists every verb, in the order the documentation shows them.
func Verbs() []Verb {
	return []Verb{VerbDescribe, VerbCurrent, VerbPending, VerbPreview, VerbApply, VerbVerify, VerbRevert, VerbMark}
}

// Valid reports whether v is one of the known verbs.
func (v Verb) Valid() bool {
	for _, k := range Verbs() {
		if v == k {
			return true
		}
	}
	return false
}

// ErrorKind says why a verb did not succeed.
type ErrorKind string

const (
	ErrLockTimeout      ErrorKind = "lock_timeout"      // the engine waited for a lock and gave up
	ErrChecksumMismatch ErrorKind = "checksum_mismatch" // an applied change no longer matches its file
	ErrMultipleHeads    ErrorKind = "multiple_heads"    // the change files have more than one head
	ErrUnknownRevision  ErrorKind = "unknown_revision"  // the database is at a revision these files do not know
	ErrFailed           ErrorKind = "failed"            // the engine failed
	ErrNotSupported     ErrorKind = "not_supported"     // the verb or the feature is not supported
	ErrBusy             ErrorKind = "busy"              // the database lock was not obtained in time
	ErrUnsafeRole       ErrorKind = "unsafe_role"       // the database role has more power than a migration may use
	ErrInvalidInput     ErrorKind = "invalid_input"     // the helper's input is wrong (a flag, a path, the address); nothing was touched
	ErrUnavailable      ErrorKind = "unavailable"       // the database could not be reached or read before anything was changed
)

// ErrorKinds lists every kind.
func ErrorKinds() []ErrorKind {
	return []ErrorKind{ErrLockTimeout, ErrChecksumMismatch, ErrMultipleHeads, ErrUnknownRevision, ErrFailed, ErrNotSupported, ErrBusy, ErrUnsafeRole, ErrInvalidInput, ErrUnavailable}
}

// Valid reports whether k is one of the known kinds.
func (k ErrorKind) Valid() bool {
	for _, x := range ErrorKinds() {
		if k == x {
			return true
		}
	}
	return false
}

// Exit codes of the helper.
const (
	ExitDone         = 0 // done
	ExitEngineFailed = 1 // the engine failed
	ExitRefused      = 2 // refused before anything was touched; safe to retry
	ExitNotSupported = 3 // the verb is not supported; nothing was touched
)

// ExitCode maps an error kind to the helper's exit code. An unknown kind is an
// engine failure, the one code that never claims the database was untouched.
func (k ErrorKind) ExitCode() int {
	switch k {
	case ErrChecksumMismatch, ErrMultipleHeads, ErrUnknownRevision, ErrBusy, ErrUnsafeRole, ErrInvalidInput, ErrUnavailable:
		return ExitRefused
	case ErrNotSupported:
		return ExitNotSupported
	default:
		return ExitEngineFailed
	}
}

// Describe is what an adapter says about its engine.
type Describe struct {
	Engine           string `json:"engine"`
	EngineVersion    string `json:"engine_version"`
	Family           string `json:"family"` // the database family, for example postgresql
	Verbs            []Verb `json:"verbs"`
	TransactionalDDL bool   `json:"transactional_ddl"`
}

// Change is one change file of the engine.
type Change struct {
	ID            string   `json:"id"`
	Parents       []string `json:"parents"`
	Checksum      string   `json:"checksum"` // sha256 of the change file's bytes, lower-case hex
	File          string   `json:"file"`
	DurationMS    int64    `json:"duration_ms"`
	Transactional bool     `json:"transactional"`
}

// Error is the reason a verb did not succeed.
type Error struct {
	Kind    ErrorKind `json:"kind"`
	Message string    `json:"message"`
}

// Result is the one document an adapter writes.
type Result struct {
	Format         string    `json:"format"`
	Verb           Verb      `json:"verb"`
	OK             bool      `json:"ok"`
	Describe       *Describe `json:"describe,omitempty"`
	RevisionBefore []string  `json:"revision_before"`
	RevisionAfter  []string  `json:"revision_after"`
	// RevisionAfterUnknown is true when the database's revision could not be
	// read after a failure; revision_after is then empty and says nothing.
	RevisionAfterUnknown bool     `json:"revision_after_unknown,omitempty"`
	Target               string   `json:"target,omitempty"`
	Changes              []Change `json:"changes"`
	SQLFile              string   `json:"sql_file,omitempty"`
	SQLSHA256            string   `json:"sql_sha256,omitempty"`
	EngineMessages       []string `json:"engine_messages"`
	Error                *Error   `json:"error,omitempty"`
	// PreviewError says why no preview SQL was produced, when the apply went on
	// without one. Its kind is usually not_supported.
	PreviewError *Error `json:"preview_error,omitempty"`
}

// ExitCode is the exit code that goes with r: 0 when it is ok, otherwise the
// code of its error kind.
func (r Result) ExitCode() int {
	if r.OK {
		return ExitDone
	}
	if r.Error == nil {
		return ExitEngineFailed
	}
	return r.Error.Kind.ExitCode()
}

// Redacted is what replaces a secret in text.
const Redacted = "[redacted]"

// Scrub replaces every occurrence of each non-empty secret in s. Longer
// secrets are replaced first, so a secret that contains another is hidden
// whole.
func Scrub(s string, secrets ...string) string {
	order := make([]string, 0, len(secrets))
	for _, x := range secrets {
		if x != "" {
			order = append(order, x)
		}
	}
	for i := 1; i < len(order); i++ { // insertion sort, longest first; the list is tiny
		for j := i; j > 0 && len(order[j]) > len(order[j-1]); j-- {
			order[j], order[j-1] = order[j-1], order[j]
		}
	}
	for _, x := range order {
		s = strings.ReplaceAll(s, x, Redacted)
	}
	return s
}

// ScrubResult returns r with every secret removed from its text fields: the
// messages, the error messages and the file names. It copies; r is unchanged.
func ScrubResult(r Result, secrets ...string) Result {
	return MapText(r, func(s string) string { return Scrub(s, secrets...) })
}

// ScrubIdentity hides a host name and a user name in a message. Each is hidden
// only as a whole word: a host called "db" does not damage "db-preview.sql",
// nor a host "postgres" the word "postgresql". A word here is a run of letters,
// digits, "_" and "-" (and "." inside a host name).
func ScrubIdentity(s, host, user string) string {
	for _, w := range []string{host, user} {
		if w == "" {
			continue
		}
		re := regexp.MustCompile(`(^|[^A-Za-z0-9_.-])` + regexp.QuoteMeta(w) + `($|[^A-Za-z0-9_-])`)
		for i := 0; i < 4 && re.MatchString(s); i++ { // adjacent matches share a boundary character
			s = re.ReplaceAllString(s, "${1}"+Redacted+"${2}")
		}
	}
	return s
}

// MapMessages returns r with f applied to the messages only: the engine
// messages and the error messages. Names that must stay exact (the target, the
// SQL file, the change files) are not touched. It copies; r is unchanged.
func MapMessages(r Result, f func(string) string) Result {
	out := r
	out.EngineMessages = make([]string, len(r.EngineMessages))
	for i, m := range r.EngineMessages {
		out.EngineMessages[i] = f(m)
	}
	if r.Error != nil {
		e := *r.Error
		e.Message = f(e.Message)
		out.Error = &e
	}
	if r.PreviewError != nil {
		e := *r.PreviewError
		e.Message = f(e.Message)
		out.PreviewError = &e
	}
	return out
}

// MapText returns r with f applied to every free-text field: the target, the
// SQL file name, the engine messages, the error messages and the change files.
// Ids, revisions and checksums are not touched. It copies; r is unchanged.
func MapText(r Result, f func(string) string) Result {
	out := r
	out.EngineMessages = make([]string, len(r.EngineMessages))
	for i, m := range r.EngineMessages {
		out.EngineMessages[i] = f(m)
	}
	if r.Error != nil {
		e := *r.Error
		e.Message = f(e.Message)
		out.Error = &e
	}
	if r.PreviewError != nil {
		e := *r.PreviewError
		e.Message = f(e.Message)
		out.PreviewError = &e
	}
	out.Target = f(r.Target)
	out.SQLFile = f(r.SQLFile)
	out.Changes = make([]Change, len(r.Changes))
	for i, c := range r.Changes {
		c.File = f(c.File)
		out.Changes[i] = c
	}
	return out
}
