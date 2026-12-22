package git_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// Every limit of the module is a setting: an empty Config takes the defaults, a setting holds the module to it, and one beyond
// what the tables can keep, or below zero, is refused when the module is made.
func TestTheLimitsAreSettingsWithDefaultsAndBounds(t *testing.T) {
	h, err := git.New(git.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Config(); got != git.DefaultConfig() {
		t.Errorf("an empty Config: %+v, want %+v", got, git.DefaultConfig())
	}
	short, err := git.New(git.Config{MaxNameLength: 10, MaxBranchLength: 20})
	if err != nil {
		t.Fatal(err)
	}
	if err = short.ValidName(strings.Repeat("a", 11)); !errors.Is(err, git.ErrBadName) {
		t.Errorf("a name beyond the setting: %v", err)
	}
	if err = short.ValidBranch(strings.Repeat("b", 21)); !errors.Is(err, git.ErrBadBranch) {
		t.Errorf("a branch beyond the setting: %v", err)
	}
	for _, c := range []git.Config{
		{MaxNameLength: 101}, {MaxBranchLength: 201}, {MaxNameLength: -1}, {EraseBatch: -1}, {EraseDiskBatch: -1}, {ReconcilePage: -1}, {ReconcilePage: 1001}, {OldNameDays: -1},
	} {
		if _, err = git.New(c); err == nil {
			t.Errorf("%+v was taken", c)
		}
	}
}

// Every branch name the module allows can be read: the check of what is given to Git takes it by its full name, up to the longest one. What the
// one refuses as an expression the other refuses too.
func TestEveryBranchNameTheModuleAllowsCanBeRead(t *testing.T) {
	h, err := git.New(git.Config{})
	if err != nil {
		t.Fatal(err)
	}
	longest := strings.Repeat("b", git.DefaultConfig().MaxBranchLength)
	for _, name := range []string{"main", "fix@home", "@", "a/@", "@x", "x@", "{curly}", "a{b", "a}", "}@", "ünï/cödé", "x/-y", longest} {
		if err := h.ValidBranch(name); err != nil {
			t.Errorf("%q is not allowed: %v", name, err)
		}
		if err := gitview.CheckRev("refs/heads/" + name); err != nil {
			t.Errorf("%q is allowed and cannot be read: %v", name, err)
		}
	}
	for _, name := range []string{"main@{1}", "@{-1}", "@{upstream}", "a@{", "main^{commit}", "main^", "a..b", "a:b", longest + "b"} {
		if h.ValidBranch(name) == nil {
			t.Errorf("%q is allowed", name)
		}
		if gitview.CheckRev("refs/heads/"+name) == nil {
			t.Errorf("%q reaches Git", name)
		}
	}
}

// The list, the search by prefix and the trash each read one range of one index, bound to the Organization, and throw little
// away, among many repositories of the Organization and of others.
func TestTheListTheSearchAndTheTrashReadOneIndexRange(t *testing.T) {
	w := newWorld(t)
	for _, scope := range []struct {
		name string
		n    int
	}{{"a", 300}, {"b", 300}} {
		s := w.a
		if scope.name == "b" {
			s = w.b
		}
		for i := range scope.n {
			r := w.mustCreate(t, s, fmt.Sprintf("repo-%03d", i))
			if i%5 == 0 {
				w.mustTrash(t, s, r)
			}
		}
	}
	testlib.Analyze(t, w.url, "git.repositories")
	org := w.a.Organization().ID().String()
	lit := func(s string) string { return "'" + s + "'" }
	key := func(s string) string { return lit(s) + "::bytea" }
	dir := "modules/git/gitdb"
	for _, c := range []struct {
		query, index string
		args         []string
	}{
		{"listLive", "repositories_org_id_name_key_key", []string{lit(org) + "::uuid", key("repo-100"), "20"}},
		{"searchLive", "repositories_org_id_name_key_key", []string{lit(org) + "::uuid", key("repo-1"), key("repo-2"), key(""), "20"}},
		{"listTrashed", "repositories_org_id_id_idx", []string{lit(org) + "::uuid", lit(uuid.Nil.String()) + "::uuid", "20"}},
	} {
		p := testlib.ExplainGenericBound(t, w.url, org, dir, c.query, c.args...)
		if len(p.SeqScans) != 0 || len(p.Indexes) != 1 || p.Indexes[0] != c.index {
			t.Errorf("%s reads %v from beginning to end and the indexes %v, want only %s", c.query, p.SeqScans, p.Indexes, c.index)
		}
		if p.Returned == 0 || p.Discarded > p.Returned {
			t.Errorf("%s returned %d rows and threw %d away", c.query, p.Returned, p.Discarded)
		}
	}
}
