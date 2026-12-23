// Package peer is the Git module's reads and commits asked of another server of the same cell, the one that holds the repositories:
// Client is what the module of a server with no disk is given in place of its own Git, and Handler is what the server with the disk
// answers it with. Who may ask is the connection's business (kernel/cellpeer): the handler takes the ids it is given, decides nothing
// about people, and the server that asks has made every check already. Each call says who it is made for, for the log.
//
// The errors of a read cross as the sentinels of gitview they match, so that what the module makes of an error is the same wherever
// the repository is.
package peer

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// pathPrefix is the version of the protocol. A server answers only the versions it knows.
const pathPrefix = "/v1/"

// The operations, each the name of a method of git.Browser.
const (
	opRefs    = "refs"
	opNames   = "names"
	opCommits = "commits"
	opCommit  = "commit"
	opRaw     = "raw"
	opArchive = "archive"
	opTree    = "tree"
	opBlob    = "blob"
	opCompare = "compare"
	opBlame   = "blame"
	opPrepare = "prepare-write"
	opMerge   = "prepare-merge"
	opPublish = "publish-write"
	opHolds   = "holds"
)

// encode writes a message. Nothing is escaped for HTML, which no one reads it as: a text of markup would be six times as long.
func encode(v any) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// The bounds of a message: a commit of files is at most gitview.MaxUpload of bytes and its pack little more, which base64 makes a
// third longer, and an answer is a file, a page or a pack.
const (
	maxRequest = 32 << 20
	maxAnswer  = 64 << 20
)

// archiveType is the type of the answer that is the bytes of a snapshot.
const archiveType = "application/octet-stream"

// request is what every call sends: who reads and for which repository, and the operation's own arguments.
type request[A any] struct {
	Caller gitview.Caller `json:"caller"`
	Args   A              `json:"args"`
}

type revPath struct {
	Rev  string `json:"rev"`
	Path string `json:"path"`
}

type branchCommit struct {
	Branch string `json:"branch"`
	Commit string `json:"commit"`
}

// answer is what every call gets back: the result, or the failure.
type answer[R any] struct {
	Result R        `json:"result"`
	Error  *failure `json:"error,omitempty"`
}

// failure is an error on the wire.
type failure struct {
	// Kinds are the names of the sentinels the error matches.
	Kinds []string `json:"kinds,omitempty"`
	// Refused says the error is a gitview.Refusal, whose Detail is the sentence to show. No other error's words cross: the server that had
	// it logs them.
	Refused bool   `json:"refused,omitempty"`
	Detail  string `json:"detail,omitempty"`
	// Conflict is the gitview.Conflict of a commit that was not made.
	Conflict *gitview.Conflict `json:"conflict,omitempty"`
	// NoMerge is the gitview.NoMerge of a merge that cannot be made.
	NoMerge *gitview.NoMerge `json:"no_merge,omitempty"`
}

type sentinel struct {
	name string
	err  error
}

// sentinels are the errors that cross, the more exact before the more general: the first one a refusal matches is its reason.
func sentinels() []sentinel {
	return []sentinel{
		{"no_repository", gitview.ErrNoRepository},
		{"no_path", gitview.ErrNoPath},
		{"invalid", gitview.ErrInvalid},
		{"not_found", gitview.ErrNotFound},
		{"busy", gitview.ErrBusy},
		{"not_ready", gitview.ErrNotReady},
		{"too_slow", gitview.ErrTooSlow},
		{"too_large", gitview.ErrTooLarge},
		{"command_failed", gitview.ErrCommandFailed},
		{"conflict", gitview.ErrConflict},
		{"unknown", gitview.ErrUnknown},
	}
}

func encodeError(err error) *failure {
	f := &failure{}
	for _, s := range sentinels() {
		if errors.Is(err, s.err) {
			f.Kinds = append(f.Kinds, s.name)
		}
	}
	var refusal *gitview.Refusal
	var conflict *gitview.Conflict
	var noMerge *gitview.NoMerge
	switch {
	case errors.As(err, &noMerge):
		f.NoMerge = noMerge
	case errors.As(err, &conflict):
		f.Conflict = conflict
	case errors.As(err, &refusal):
		f.Refused, f.Detail = true, refusal.Detail
	}
	return f
}

// remoteError is an error the other server had that is neither a refusal, a conflict nor a merge that cannot be made.
type remoteError struct {
	kinds   []string
	matches []error
}

func (e *remoteError) Error() string {
	return "the Git server had an error: " + cmp.Or(strings.Join(e.kinds, ", "), "see its log")
}
func (e *remoteError) Unwrap() []error { return e.matches }

func (f *failure) decode() error {
	if f.Conflict != nil {
		return f.Conflict
	}
	if f.NoMerge != nil {
		return f.NoMerge
	}
	var matches []error
	for _, s := range sentinels() {
		if slices.Contains(f.Kinds, s.name) {
			matches = append(matches, s.err)
		}
	}
	if f.Refused && len(matches) > 0 {
		return &gitview.Refusal{Reason: matches[0], Detail: f.Detail}
	}
	return &remoteError{kinds: f.Kinds, matches: matches}
}

// apart takes the contents that are bytes out of a write, so that they follow the message as they are and are held in it neither
// here nor there. What is left of each in the message is its size.
func apart(w gitview.Write) (gitview.Write, []*gitview.Stream) {
	var files []*gitview.Stream
	changes := slices.Clone(w.Changes)
	for i, c := range changes {
		if c.Binary == nil && c.Stream == nil {
			continue
		}
		content, size, ok := c.Content()
		if !ok {
			continue
		}
		file := &gitview.Stream{Size: size, Open: func() io.Reader { return content }}
		changes[i].Binary, changes[i].Stream = nil, file
		files = append(files, file)
	}
	w.Changes = changes
	return w, files
}

// attach gives each content of a write that was read from a message its bytes, which follow it in rest. They are read once each, in
// the order of the changes; a size that is none is left for the write's own check to refuse.
func attach(w *gitview.Write, rest io.Reader) {
	for _, c := range w.Changes {
		if c.Stream != nil {
			size := max(c.Stream.Size, 0)
			c.Stream.Open = func() io.Reader { return io.LimitReader(rest, size) }
		}
	}
}
