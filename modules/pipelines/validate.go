package pipelines

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
)

// A pipeline's values are checked here before they reach the tables, and each refusal says what is wrong in words. The bounds
// are the ones the migration keeps, so a value this module accepts always fits its row.

const (
	nameBound   = 100
	urlBound    = 2048
	branchBound = 200
	pathBound   = 256
	storeBound  = 100
	keyBound    = 200
	fieldBound  = 100
)

// The defaults of a pipeline made without them: the branch a repository names as its default, and the file a repository keeps
// its pipeline in.
const (
	DefaultBranch = "main"
	DefaultPath   = ".launchway/pipeline.yaml"
)

var (
	namePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	pathPattern  = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	scpPattern   = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9.-]+:[^\s]+$`)
	storePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	keyPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)
	fieldPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

// reservedNames are the names a pipeline cannot take, because the Organization's pages sit beside them in an address.
func reservedNames() []string { return []string{"trash"} }

// Refusal is an error of the module that says what is wrong in words: Reason is one of the module's errors (errors.Is finds it),
// and Detail is the sentence a person reads.
type Refusal struct {
	Reason error
	Detail string
}

func (r *Refusal) Error() string { return r.Reason.Error() + ": " + r.Detail }

// Unwrap is the reason of the refusal.
func (r *Refusal) Unwrap() error { return r.Reason }

func refuse(reason error, detail string) error { return &Refusal{Reason: reason, Detail: detail} }

// detailOf is the detail a refusal carries, or a plain sentence for an error that carries none.
func detailOf(err error) string {
	if r := (*Refusal)(nil); errors.As(err, &r) {
		return r.Detail
	}
	return "The value is not valid."
}

func validName(s string) error {
	switch {
	case s == "":
		return refuse(ErrInvalid, "a name cannot be empty")
	case len(s) > nameBound:
		return refuse(ErrInvalid, fmt.Sprintf("a name is at most %d characters", nameBound))
	case !namePattern.MatchString(s):
		return refuse(ErrInvalid, "a name starts with a letter or digit and uses only the letters A-Z, digits, '.', '_' and '-'")
	case strings.Contains(s, ".."):
		return refuse(ErrInvalid, "a name cannot contain two dots in a row")
	}
	lower := strings.ToLower(s)
	switch {
	case strings.HasSuffix(lower, ".") || strings.HasSuffix(lower, ".git") || strings.HasSuffix(lower, ".lock"):
		return refuse(ErrInvalid, "a name cannot end in a dot, .git or .lock")
	case slices.Contains(reservedNames(), lower):
		return refuse(ErrInvalid, fmt.Sprintf("%q is reserved", s))
	}
	return nil
}

// validURL accepts an https address or an ssh address, in the form it is written in, and refuses one that holds a credential: a
// password, any user name in an https address, which is where a token is often written, and a query or a fragment, which may hold
// a token too. The form user@host:path takes the conventional user git and no other. The value is stored as given.
func validURL(s string) error {
	switch {
	case s == "":
		return refuse(ErrInvalid, "the repository address cannot be empty")
	case len(s) > urlBound:
		return refuse(ErrInvalid, fmt.Sprintf("the repository address is at most %d characters", urlBound))
	case strings.IndexFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0:
		return refuse(ErrInvalid, "the repository address has a space or a control character")
	case strings.ContainsAny(s, "?#"):
		return refuse(ErrInvalid, "the repository address holds a query or a fragment; give the credential as a reference instead")
	case scpPattern.MatchString(s) && !strings.Contains(s, "://"):
		if !strings.HasPrefix(s, "git@") {
			return refuse(ErrInvalid, "the repository address in the form user@host:path takes the user git and no other")
		}
		return nil
	}
	return validParsedURL(s)
}

// validParsedURL checks an address in the URL form: an https address with no user name, or an ssh address with no password.
func validParsedURL(s string) error {
	u, err := url.Parse(s)
	if err != nil {
		return refuse(ErrInvalid, "the repository address is not a valid address")
	}
	if u.Host == "" {
		return refuse(ErrInvalid, "the repository address names no host")
	}
	switch u.Scheme {
	case "https":
		if u.User != nil {
			return refuse(ErrInvalid, "the repository address holds a user name; give the credential as a reference instead")
		}
	case "ssh":
		if _, hasPassword := passwordOf(u); hasPassword {
			return refuse(ErrInvalid, "the repository address holds a password; give the credential as a reference instead")
		}
	default:
		return refuse(ErrInvalid, "the repository address is an https or an ssh address")
	}
	return nil
}

// passwordOf is the password of an address's user, and whether it has one.
func passwordOf(u *url.URL) (string, bool) {
	if u.User == nil {
		return "", false
	}
	return u.User.Password()
}

// validCredential accepts no reference, or a store and a key with an optional field. It checks the shape of the reference only:
// the reference type has no value field, so a value cannot be given here at all.
func validCredential(ref keys.SecretRef) error {
	if ref == (keys.SecretRef{}) {
		return nil
	}
	switch {
	case ref.Store == "" || ref.Key == "":
		return refuse(ErrInvalid, "a credential reference names a store and a key")
	case len(ref.Store) > storeBound || !storePattern.MatchString(ref.Store):
		return refuse(ErrInvalid, fmt.Sprintf("a store is lower-case letters, digits, dash and underscore, at most %d characters", storeBound))
	case len(ref.Key) > keyBound || !keyPattern.MatchString(ref.Key):
		return refuse(ErrInvalid, fmt.Sprintf("a key is letters, digits, dot, dash, underscore and slash, at most %d characters", keyBound))
	case ref.Field != "" && (len(ref.Field) > fieldBound || !fieldPattern.MatchString(ref.Field)):
		return refuse(ErrInvalid, fmt.Sprintf("a field is letters, digits, dot, dash and underscore, at most %d characters", fieldBound))
	}
	return nil
}

// validBranch accepts the default branch of a pipeline that is made or given another one: a branch as git names one, and one a Flight can run at
// (validRef), so that a name no Flight takes is refused here and not at every start. A name that reads as a full commit id is refused too: a Flight
// takes it for the commit. A pipeline that was saved with one before is not held to
// it: it opens, and every change but one of this field is taken (setDefaultBranch).
func validBranch(s string) error {
	switch {
	case s == "":
		return refuse(ErrInvalid, "the default branch cannot be empty")
	case len(s) > branchBound:
		return refuse(ErrInvalid, fmt.Sprintf("the default branch is at most %d characters", branchBound))
	case strings.HasPrefix(s, "refs/"), s == "HEAD", !validRefName(s):
		return refuse(ErrInvalid, "the default branch is a branch name without refs/heads/, as git accepts it")
	}
	if fullCommit(s) {
		return refuse(ErrInvalid, fmt.Sprintf("the default branch %q reads as a full commit id: a Flight would run at that commit and not at the branch", s))
	}
	if c, held := oddInRef(s); held {
		return refuse(ErrInvalid, fmt.Sprintf("the default branch %q holds %q: a Flight runs only at a ref of letters a to z, digits and . _ / @ + { } -, so none could start here", s, c))
	}
	if err := validRef(s); err != nil {
		return refuse(ErrInvalid, fmt.Sprintf("no Flight could start at the default branch %q: %s", s, detailOf(err)))
	}
	return nil
}

// validRefName is git's check-ref-format for a branch name, and no name that starts with a dash, which a command would take for an option: the
// names the Git module takes for a branch.
func validRefName(s string) bool {
	if strings.HasPrefix(s, "-") || strings.HasSuffix(s, ".") || strings.Contains(s, "..") || strings.Contains(s, "@{") || strings.ContainsFunc(s, notInRef) {
		return false
	}
	for part := range strings.SplitSeq(s, "/") {
		if part == "" || part[0] == '.' || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

// notInRef says whether git allows the character in no ref name.
func notInRef(r rune) bool { return r < 0x20 || r == 0x7f || strings.ContainsRune(" ~^:?*[\\", r) }

// validPath accepts a relative path to a file, in plain characters, that names no folder above the repository. A path that is a
// folder, such as "." or one ending in a slash, is refused.
func validPath(s string) error {
	switch {
	case s == "":
		return refuse(ErrInvalid, "the definition path cannot be empty")
	case len(s) > pathBound:
		return refuse(ErrInvalid, fmt.Sprintf("the definition path is at most %d characters", pathBound))
	case s == ".", !pathPattern.MatchString(s), strings.HasPrefix(s, "/"), strings.HasSuffix(s, "/"), path.Clean(s) != s,
		slices.Contains(strings.Split(s, "/"), ".."):
		return refuse(ErrInvalid, "the definition path is a relative path to a file inside the repository, in letters, digits, dot, dash, underscore and slash")
	}
	return nil
}

// validSettings accepts the empty object and no other: no settings are defined yet, and the contract says so. A pipeline's settings
// are added with the keys they take, and the contract grows with them.
func validSettings(raw json.RawMessage) (json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return json.RawMessage("{}"), nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, refuse(ErrInvalid, "the settings are a JSON object")
	}
	if len(obj) > 0 {
		return nil, refuse(ErrInvalid, "a pipeline takes no settings yet: send an empty object")
	}
	return json.RawMessage("{}"), nil
}

// nameKey is the key a name is unique by in its Organization: its bytes in lower case.
func nameKey(name string) []byte { return []byte(strings.ToLower(name)) }
