package wall

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// errRollBack ends a transaction the suite does not want to keep.
var errRollBack = errors.New("wall: rolled back on purpose")

// maxVariants is how many different values of B's the suite tries in a query's arguments.
const maxVariants = 8

// attackReads runs every query of the module bound to self, with arguments made of other's values, in transactions that are
// rolled back, and reports what leaked in what came back. Nothing is kept, so the attack leaves no value of the other
// Organization in self's rows to be mistaken for a leak by the next call.
func attackReads(ctx context.Context, t testing.TB, tg target, self, other *side, res *Result) {
	t.Helper()
	secret := other.tokens.onlyIn(self.tokens)
	ids, texts := splitTokens(secret)
	queries := tg.queryNames()
	res.Queries = queries
	for _, name := range queries {
		runControl(ctx, t, tg, name, self, secret, res)
		for _, args := range attackArgs(self, other, ids, texts) {
			for _, f := range invoke(ctx, t, tg, name, self, args, secret, false).found {
				res.add(f)
			}
		}
	}
}

// attackWrites runs the same calls in transactions that commit, and reports a change to the other Organization's rows. It
// runs after every read attack, since what it writes stays.
func attackWrites(ctx context.Context, t testing.TB, tg target, tables []string, self, other *side, res *Result) {
	t.Helper()
	secret := other.tokens.onlyIn(self.tokens)
	ids, texts := splitTokens(secret)
	for _, name := range tg.queryNames() {
		for _, args := range attackArgs(self, other, ids, texts) {
			before := dumpAll(ctx, t, other.org, tables)
			invoke(ctx, t, tg, name, self, args, secret, true)
			after := dumpAll(ctx, t, other.org, tables)
			for _, table := range tables {
				if before[table] != after[table] {
					res.add(Finding{Kind: WriteLeak, Table: table, Query: name, Detail: "run as Organization " + self.label + ", it changed the rows of Organization " + other.label})
				}
			}
		}
	}
}

// attackArgs are the argument sources of the attack: the other Organization's id, and then self's own, each with the other's
// ids and text, the text once as it is (to find a row) and once changed (so a write changes what it finds).
func attackArgs(self, other *side, ids, texts []string) []argSource {
	var out []argSource
	for _, org := range []uuid.UUID{other.org.ID(), self.org.ID()} {
		for k := range variants(len(ids), len(texts)) {
			for _, changed := range []bool{false, true} {
				out = append(out, argSource{org: org, ids: ids, texts: texts, k: k, changed: changed})
			}
		}
	}
	return out
}

// add keeps a finding once.
func (r *Result) add(f Finding) {
	for _, have := range r.Findings {
		if have == f {
			return
		}
	}
	r.Findings = append(r.Findings, f)
}

func variants(ids, texts int) []int {
	n := min(max(ids, texts, 1), maxVariants)
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

func splitTokens(tokens []string) (ids, texts []string) {
	for _, tok := range tokens {
		if isUUID(tok) {
			ids = append(ids, tok)
		} else {
			texts = append(texts, tok)
		}
	}
	return ids, texts
}

// argSource says what values the arguments of a call are made of.
type argSource struct {
	// org is what an argument named OrgID gets.
	org uuid.UUID
	// ids and texts are the values other arguments get, the k-th (wrapping round).
	ids, texts []string
	k          int
	// changed makes a text differ from the value it was taken from, so a call that writes it changes the row it finds.
	changed bool
	// fresh, when set, makes every value new instead: for a call that must succeed.
	fresh bool
}

// OrgID is what an argument named OrgID gets.
func (a argSource) OrgID() uuid.UUID { return a.org }

// ID is a value for any other identifier.
func (a argSource) ID() uuid.UUID {
	if a.fresh || len(a.ids) == 0 {
		id, err := uuid.NewV7()
		if err != nil {
			return uuid.Nil
		}
		return id
	}
	return uuid.MustParse(a.ids[a.k%len(a.ids)])
}

// Text is a value for a text.
func (a argSource) Text() string {
	if a.fresh || len(a.texts) == 0 {
		return "control-" + uuid.NewString()
	}
	text := a.texts[a.k%len(a.texts)]
	if a.changed {
		return text + " (changed)"
	}
	return text
}

// IDs is the list of identifiers an argument that is a list gets.
func (a argSource) IDs() []uuid.UUID {
	out := make([]uuid.UUID, 0, len(a.ids))
	for _, id := range a.ids {
		out = append(out, uuid.MustParse(id))
	}
	return out
}

// Texts is the list of texts an argument that is a list gets.
func (a argSource) Texts() []string { return slices.Clone(a.texts) }

var _ call.Values = argSource{}

// runControl calls the query with values of the Organization's own and fresh ids, to show the suite can call it at all, and
// looks at what it returned.
func runControl(ctx context.Context, t testing.TB, tg target, name string, self *side, secret []string, res *Result) {
	t.Helper()
	if bad := tg.find(name).unsupported; len(bad) > 0 && tg.tune == nil {
		res.add(Finding{Kind: CannotCall, Query: name, Detail: "the suite cannot make a value of " + strings.Join(bad, ", ") + ": give the module a Tune function that fills it in"})
		return
	}
	args := argSource{org: self.org.ID(), fresh: true}
	got := invoke(ctx, t, tg, name, self, args, secret, false)
	if got.number > int64(self.mostRows) {
		res.add(Finding{Kind: AggregateLeak, Query: name, Detail: fmt.Sprintf("run as Organization %s, it returned %d, more than the %d rows of its fullest table: it counted rows of another Organization", self.label, got.number, self.mostRows)})
	}
	for _, f := range got.found {
		res.add(f)
	}
	if got.err != nil && !tenancy.IsNoRows(got.err) {
		res.add(Finding{Kind: CannotCall, Query: name, Detail: fmt.Sprintf("it failed with plain values of the Organization's own (%s): give the module a Tune function that makes values it accepts", testlib.ErrorText(got.err))})
	}
}

// ran is what one run of a query gave: the leaks in what it returned, and the error it ended with.
type ran struct {
	found  []Finding
	err    error
	number int64 // the number a query that returns one number returned, or 0
}

// invoke runs the query named in a read-write transaction bound to self and scans what it returned for the secret values.
// The transaction is rolled back unless commit says to keep it.
func invoke(ctx context.Context, t testing.TB, tg target, name string, self *side, args argSource, secret []string, commit bool) ran {
	t.Helper()
	var got ran
	scope := admin.OrgScope(self.org)
	err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		out := tg.find(name).run(ctx, tx, args, tg.tune)
		got.err = out.Err
		if out.HasNumber {
			got.number = out.Number
		}
		unechoed := slices.DeleteFunc(slices.Clone(secret), func(tok string) bool {
			return slices.ContainsFunc(out.Given, func(g string) bool { return matchSecret(g, []string{tok}) != "" })
		})
		for _, returned := range out.Returned {
			if leak := matchSecret(returned, unechoed); leak != "" {
				got.found = append(got.found, Finding{Kind: ReadLeak, Query: name, Detail: "run as Organization " + self.label + ", it returned a value of the other Organization: " + leak})
				break
			}
		}
		if !commit {
			return errRollBack
		}
		return nil
	})
	if err != nil && got.err == nil && !errors.Is(err, errRollBack) {
		t.Fatalf("wall: run %s: %v", name, err)
	}
	return got
}

// matchSecret returns the first of the secret values that s is or holds, or "".
func matchSecret(s string, secret []string) string {
	for _, tok := range secret {
		if s == tok || (len(tok) >= 6 && strings.Contains(s, tok)) {
			return tok
		}
	}
	return ""
}
