// Package alembic turns the output of the Alembic command line into the
// database delivery contract (internal/dbadapter) and runs Alembic as a child
// process. Alembic has no machine-readable output and no checksums of its own,
// so this package reads what "alembic heads -v", "current -v" and
// "history -v" print, and hashes each revision file itself.
package alembic

import (
	"bufio"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Limits on what the parser accepts, so a hostile or broken output cannot make
// it use unbounded memory.
const (
	MaxRevisions = 10000    // revisions in one output
	MaxLineBytes = 64 << 10 // one line
	MaxOutput    = 16 << 20 // the whole output
	maxDocBytes  = 4096     // the first paragraph of a revision's description, kept
	maxListItems = 1000     // parents, dependencies, labels of one revision
	maxIDBytes   = 256      // one revision id
	baseMarker   = "<base>" // what Alembic prints for "no parent"
	revPrefix    = "Rev: "  // starts each revision in the verbose form
	headerPrefix = "Current revision(s) for "
)

// Revision is one revision as the verbose form describes it.
type Revision struct {
	ID            string
	Parents       []string // the revisions it comes after; none for the first
	Dependencies  []string // "Also depends on": must be applied first, but are not its parents
	BranchLabels  []string
	BranchesInto  []string
	Path          string // as Alembic printed it
	Doc           string // the first paragraph of its description, cut to 4 KiB
	Head          bool
	EffectiveHead bool // only the short form prints this
	BranchPoint   bool
	MergePoint    bool
	Current       bool
}

// ParseRevisions reads the output of "alembic heads -v", "current -v" or
// "history -v". The order of the revisions is the order Alembic printed;
// nothing here depends on it. An empty database gives no revisions and no
// error. It returns an error for text it does not understand, never a guess.
func ParseRevisions(output string) ([]Revision, error) {
	if len(output) > MaxOutput {
		return nil, fmt.Errorf("alembic output is %d bytes, at most %d", len(output), MaxOutput)
	}
	var (
		revs   []Revision
		cur    *Revision
		inDoc  bool // after the blank line that ends a revision's header lines
		docEnd bool // the first paragraph of the description is complete
	)
	flush := func() {
		if cur != nil {
			cur.Doc = strings.TrimSpace(cur.Doc)
			revs = append(revs, *cur)
			cur = nil
		}
	}
	sc := bufio.NewScanner(strings.NewReader(output))
	sc.Buffer(make([]byte, 0, 4096), MaxLineBytes)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		switch {
		case strings.HasPrefix(line, revPrefix):
			flush()
			if len(revs) >= MaxRevisions {
				return nil, fmt.Errorf("more than %d revisions", MaxRevisions)
			}
			r, err := parseRevLine(strings.TrimPrefix(line, revPrefix))
			if err != nil {
				return nil, err
			}
			cur, inDoc, docEnd = &r, false, false
		case cur == nil:
			if strings.TrimSpace(line) == "" || strings.HasPrefix(line, headerPrefix) {
				continue
			}
			if strings.HasPrefix(line, "FAILED:") {
				continue // the caller reads failures with FindFailure
			}
			return nil, fmt.Errorf("unexpected line before the first revision: %q", cut(line, 80))
		case inDoc:
			if strings.TrimSpace(line) == "" {
				if cur.Doc != "" {
					docEnd = true
				}
				continue
			}
			if !docEnd && strings.HasPrefix(line, "    ") && len(cur.Doc) < maxDocBytes {
				if cur.Doc != "" {
					cur.Doc += "\n"
				}
				cur.Doc += strings.TrimSpace(line)
			}
		case strings.TrimSpace(line) == "":
			inDoc = true
		default:
			if err := parseHeaderLine(cur, line); err != nil {
				return nil, err
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("alembic output: %w", err)
	}
	flush()
	return revs, nil
}

// parseRevLine reads what follows "Rev: ": the id and its markers.
func parseRevLine(rest string) (Revision, error) {
	id, marks, _ := strings.Cut(strings.TrimSpace(rest), " ")
	if !validID(id) {
		return Revision{}, fmt.Errorf("not a revision id: %q", cut(id, 80))
	}
	r := Revision{ID: id}
	for _, m := range strings.Split(marks, ")") {
		switch strings.TrimSpace(m) {
		case "":
		case "(head":
			r.Head = true
		case "(effective head":
			r.EffectiveHead = true
		case "(branchpoint":
			r.BranchPoint = true
		case "(mergepoint":
			r.MergePoint = true
		case "(current":
			r.Current = true
		default:
			return Revision{}, fmt.Errorf("revision %s: unknown marker %q", id, cut(m, 40))
		}
	}
	return r, nil
}

func parseHeaderLine(r *Revision, line string) error {
	key, val, ok := strings.Cut(line, ": ")
	if !ok {
		key, val, ok = strings.Cut(line, ":") // "Revises:" with nothing after it
		if !ok {
			return fmt.Errorf("revision %s: unexpected line %q", r.ID, cut(line, 80))
		}
	}
	val = strings.TrimSpace(val)
	switch key {
	case "Parent", "Merges":
		ids, err := idList(r.ID, key, val)
		if err != nil {
			return err
		}
		r.Parents = nonBase(ids)
	case "Also depends on":
		ids, err := idList(r.ID, key, val)
		if err != nil {
			return err
		}
		r.Dependencies = ids
	case "Branches into":
		ids, err := idList(r.ID, key, val)
		if err != nil {
			return err
		}
		r.BranchesInto = ids
	case "Branch names":
		r.BranchLabels = splitList(val)
		if len(r.BranchLabels) > maxListItems {
			return fmt.Errorf("revision %s: too many branch names", r.ID)
		}
	case "Path":
		r.Path = val
	default:
		// a key a later release added: ignored, so the parser keeps working
	}
	return nil
}

func idList(rev, key, val string) ([]string, error) {
	ids := splitList(val)
	if len(ids) > maxListItems {
		return nil, fmt.Errorf("revision %s: %s lists more than %d revisions", rev, key, maxListItems)
	}
	for _, id := range ids {
		if id != baseMarker && !validID(id) {
			return nil, fmt.Errorf("revision %s: %s: not a revision id: %q", rev, key, cut(id, 80))
		}
	}
	return ids, nil
}

func nonBase(ids []string) []string {
	var out []string
	for _, id := range ids {
		if id != baseMarker {
			out = append(out, id)
		}
	}
	return out
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// validID accepts what Alembic accepts in a revision id: letters, digits,
// underscore, hyphen and dot. Anything else is a sign that the text is not an
// id (or is hostile) and must not travel into a result.
func validID(id string) bool {
	if id == "" || len(id) > maxIDBytes {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

// ParseShort reads the short form ("alembic heads", "alembic current"): one
// revision per line, with its branch labels in parentheses and its markers.
// This is the only form that prints "(effective head)".
func ParseShort(output string) ([]Revision, error) {
	if len(output) > MaxOutput {
		return nil, fmt.Errorf("alembic output is %d bytes, at most %d", len(output), MaxOutput)
	}
	var revs []Revision
	sc := bufio.NewScanner(strings.NewReader(output))
	sc.Buffer(make([]byte, 0, 4096), MaxLineBytes)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, headerPrefix) {
			continue
		}
		if len(revs) >= MaxRevisions {
			return nil, fmt.Errorf("more than %d revisions", MaxRevisions)
		}
		id, marks, _ := strings.Cut(line, " ")
		if !validID(id) {
			return nil, fmt.Errorf("not a revision id: %q", cut(id, 80))
		}
		r := Revision{ID: id}
		for _, m := range strings.Split(marks, ")") {
			switch m = strings.TrimSpace(m); {
			case m == "":
			case m == "(head":
				r.Head = true
			case m == "(effective head":
				r.EffectiveHead = true
			case m == "(current":
				r.Current = true
			case m == "(branchpoint":
				r.BranchPoint = true
			case m == "(mergepoint":
				r.MergePoint = true
			case strings.HasPrefix(m, "("): // a branch label
				r.BranchLabels = append(r.BranchLabels, strings.TrimPrefix(m, "("))
			default:
				return nil, fmt.Errorf("revision %s: unexpected text %q", id, cut(m, 40))
			}
		}
		revs = append(revs, r)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("alembic output: %w", err)
	}
	return revs, nil
}

// HeadIDs returns the ids of the revisions marked "(head)" or "(effective
// head)", in the order given.
func HeadIDs(revs []Revision) []string {
	var out []string
	for _, r := range revs {
		if r.Head || r.EffectiveHead {
			out = append(out, r.ID)
		}
	}
	return out
}

// IDs returns the ids of revs, in the order given.
func IDs(revs []Revision) []string {
	out := make([]string, 0, len(revs))
	for _, r := range revs {
		out = append(out, r.ID)
	}
	return out
}

// OldestFirst returns revs with the oldest first. "history" prints every
// revision before the revisions it comes after, so reversing is a valid
// application order.
func OldestFirst(revs []Revision) []Revision {
	out := make([]Revision, len(revs))
	for i, r := range revs {
		out[len(revs)-1-i] = r
	}
	return out
}

// Failure is an error Alembic reported on a line that starts with "FAILED:".
type Failure struct {
	Message         string
	UnknownRevision string // the id, when Alembic could not locate a revision
}

var unknownRev = regexp.MustCompile(`Can't locate revision identified by '([^']{1,256})'`)

// FindFailure returns the first "FAILED:" line of the output, or nil.
func FindFailure(output string) *Failure {
	sc := bufio.NewScanner(strings.NewReader(output))
	sc.Buffer(make([]byte, 0, 4096), MaxLineBytes)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "FAILED:") {
			continue
		}
		f := &Failure{Message: cut(strings.TrimSpace(strings.TrimPrefix(line, "FAILED:")), 1000)}
		if m := unknownRev.FindStringSubmatch(line); m != nil {
			f.UnknownRevision = m[1]
		}
		return f
	}
	return nil
}

// UpgradeStep is one "Running upgrade" line of "alembic upgrade".
type UpgradeStep struct {
	From []string // empty for the first revision
	To   string
	Doc  string
}

var upgradeLine = regexp.MustCompile(`Running upgrade ([^>]*?) -> ([A-Za-z0-9_.\-]{1,256})(?:, (.*))?$`)

// ParseUpgradeLog returns the "Running upgrade X -> Y" lines of the standard
// error output of "alembic upgrade", in order.
func ParseUpgradeLog(output string) ([]UpgradeStep, error) {
	var steps []UpgradeStep
	sc := bufio.NewScanner(strings.NewReader(output))
	sc.Buffer(make([]byte, 0, 4096), MaxLineBytes)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if !strings.Contains(line, "Running upgrade ") {
			continue
		}
		m := upgradeLine.FindStringSubmatch(line)
		if m == nil {
			return nil, errors.New("a Running upgrade line was not understood")
		}
		if len(steps) >= MaxRevisions {
			return nil, fmt.Errorf("more than %d upgrade steps", MaxRevisions)
		}
		var from []string
		for _, id := range splitList(m[1]) {
			if !validID(id) {
				return nil, fmt.Errorf("not a revision id: %q", cut(id, 80))
			}
			from = append(from, id)
		}
		steps = append(steps, UpgradeStep{From: from, To: m[2], Doc: cut(m[3], maxDocBytes)})
	}
	return steps, sc.Err()
}
