package wall

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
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
	queries := queryNames(tg.newQueries(nil))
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
	for _, name := range queryNames(tg.newQueries(nil)) {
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

// queryNames lists the methods of the generated queries that take a context first: the queries. WithTx takes a
// transaction first and is not one.
func queryNames(q any) []string {
	typ := reflect.TypeOf(q)
	ctxType := reflect.TypeFor[context.Context]()
	var out []string
	for i := range typ.NumMethod() {
		m := typ.Method(i)
		if m.Type.NumIn() >= 2 && m.Type.In(1) == ctxType {
			out = append(out, m.Name)
		}
	}
	sort.Strings(out)
	return out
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

func (a argSource) uuid() uuid.UUID {
	if a.fresh || len(a.ids) == 0 {
		id, err := uuid.NewV7()
		if err != nil {
			return uuid.Nil
		}
		return id
	}
	return uuid.MustParse(a.ids[a.k%len(a.ids)])
}

func (a argSource) text() string {
	if a.fresh || len(a.texts) == 0 {
		return "control-" + uuid.NewString()
	}
	text := a.texts[a.k%len(a.texts)]
	if a.changed {
		return text + " (changed)"
	}
	return text
}

// runControl calls the query with values of the Organization's own and fresh ids, to show the suite can call it at all, and
// looks at what it returned.
func runControl(ctx context.Context, t testing.TB, tg target, name string, self *side, secret []string, res *Result) {
	t.Helper()
	if bad := unsupportedArgs(tg.newQueries(nil), name); len(bad) > 0 && tg.tune == nil {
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

// call is what one run of a query gave: the leaks in what it returned, and the error it ended with.
type call struct {
	found  []Finding
	err    error
	number int64 // the number a query that returns one number returned, or 0
}

// invoke runs the query named in a read-write transaction bound to self and scans what it returned for the secret values.
// The transaction is rolled back unless commit says to keep it.
func invoke(ctx context.Context, t testing.TB, tg target, name string, self *side, args argSource, secret []string, commit bool) call {
	t.Helper()
	var got call
	scope := admin.OrgScope(self.org)
	err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		method := reflect.ValueOf(tg.newQueries(tx)).MethodByName(name)
		in := buildArgs(ctx, method.Type(), name, args, tg.tune)
		results := method.Call(in)
		if last := results[len(results)-1]; !last.IsNil() {
			got.err = asError(last)
		}
		given := echoed(in)
		unechoed := slices.DeleteFunc(slices.Clone(secret), func(tok string) bool {
			return slices.ContainsFunc(given, func(g string) bool { return matchSecret(g, []string{tok}) != "" })
		})
		if len(results) == 2 {
			switch r := results[0]; r.Kind() {
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
				got.number = r.Int()
			}
		}
		for _, r := range results[:len(results)-1] {
			if leak := scan(r, unechoed); leak != "" {
				got.found = append(got.found, Finding{Kind: ReadLeak, Query: name, Detail: "run as Organization " + self.label + ", it returned a value of the other Organization: " + leak})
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

// unsupportedArgs names the types of the arguments of the query the suite does not know how to make a value of.
func unsupportedArgs(q any, name string) []string {
	m, ok := reflect.TypeOf(q).MethodByName(name)
	if !ok {
		return nil
	}
	var out []string
	for i := 2; i < m.Type.NumIn(); i++ { // the receiver and the context come first
		if !supportedType(m.Type.In(i)) {
			out = append(out, m.Type.In(i).String())
		}
	}
	return out
}

// supportedType says whether makeValue can make a value of the type, every field of a struct included.
func supportedType(typ reflect.Type) bool {
	switch {
	case typ == uuidType(), typ == timeType():
		return true
	}
	switch typ.Kind() {
	case reflect.String, reflect.Int, reflect.Int32, reflect.Int64, reflect.Float32, reflect.Float64, reflect.Bool:
		return true
	case reflect.Pointer:
		e := typ.Elem()
		return e == uuidType() || e.Kind() == reflect.String
	case reflect.Slice:
		e := typ.Elem()
		return e == uuidType() || e.Kind() == reflect.String || e.Kind() == reflect.Uint8
	case reflect.Struct:
		for i := range typ.NumField() {
			if f := typ.Field(i); f.IsExported() && !supportedType(f.Type) {
				return false
			}
		}
		return true
	}
	return false
}

// buildArgs makes the arguments of a call: the context, then the values the query takes.
func buildArgs(ctx context.Context, typ reflect.Type, query string, args argSource, tune func(string, any)) []reflect.Value {
	in := []reflect.Value{reflect.ValueOf(ctx)}
	for i := 0; i < typ.NumIn(); i++ {
		if i == 0 {
			continue // the context
		}
		v := makeValue(typ.In(i), "", args)
		if tune != nil {
			p := reflect.New(typ.In(i))
			p.Elem().Set(v)
			tune(query, p.Interface())
			v = p.Elem()
		}
		in = append(in, v)
	}
	return in
}

func uuidType() reflect.Type { return reflect.TypeFor[uuid.UUID]() }
func timeType() reflect.Type { return reflect.TypeFor[time.Time]() }

// makeValue makes a value of the type. name is the name of the struct field it is for.
func makeValue(typ reflect.Type, name string, a argSource) reflect.Value {
	switch {
	case typ == uuidType():
		if name == "OrgID" {
			return reflect.ValueOf(a.org)
		}
		return reflect.ValueOf(a.uuid())
	case typ == timeType():
		return reflect.Zero(typ)
	}
	switch typ.Kind() {
	case reflect.String:
		return reflect.ValueOf(a.text()).Convert(typ)
	case reflect.Pointer:
		if e := typ.Elem(); e == uuidType() || e.Kind() == reflect.String {
			p := reflect.New(e)
			p.Elem().Set(makeValue(e, name, a))
			return p
		}
	case reflect.Int, reflect.Int32, reflect.Int64:
		return reflect.ValueOf(100).Convert(typ)
	case reflect.Float32, reflect.Float64:
		return reflect.ValueOf(1.0).Convert(typ)
	case reflect.Slice:
		return makeSlice(typ, a)
	case reflect.Struct:
		v := reflect.New(typ).Elem()
		for i := range typ.NumField() {
			if f := typ.Field(i); f.IsExported() {
				v.Field(i).Set(makeValue(f.Type, f.Name, a))
			}
		}
		return v
	}
	return reflect.Zero(typ)
}

func makeSlice(typ reflect.Type, a argSource) reflect.Value {
	switch typ.Elem() {
	case uuidType():
		out := reflect.MakeSlice(typ, 0, len(a.ids))
		for _, s := range a.ids {
			out = reflect.Append(out, reflect.ValueOf(uuid.MustParse(s)))
		}
		return out
	}
	if typ.Elem().Kind() == reflect.String {
		out := reflect.MakeSlice(typ, 0, len(a.texts))
		for _, s := range a.texts {
			out = reflect.Append(out, reflect.ValueOf(s).Convert(typ.Elem()))
		}
		return out
	}
	return reflect.Zero(typ)
}

// walk calls visit with every text and id inside a value, and stops when visit returns true.
func walk(v reflect.Value, visit func(string) bool) bool {
	switch {
	case !v.IsValid():
		return false
	case v.Type() == uuidType():
		id, ok := v.Interface().(uuid.UUID)
		return ok && visit(id.String())
	}
	switch v.Kind() {
	case reflect.String:
		return visit(v.String())
	case reflect.Pointer, reflect.Interface:
		return !v.IsNil() && walk(v.Elem(), visit)
	case reflect.Slice, reflect.Array:
		return walkList(v, visit)
	case reflect.Map:
		for _, key := range v.MapKeys() {
			if walk(v.MapIndex(key), visit) {
				return true
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() && walk(v.Field(i), visit) {
				return true
			}
		}
	}
	return false
}

// walkList is walk for a slice or an array: bytes are one text, anything else is its elements.
func walkList(v reflect.Value, visit func(string) bool) bool {
	if v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8 {
		return visit(string(v.Bytes()))
	}
	for i := range v.Len() {
		if walk(v.Index(i), visit) {
			return true
		}
	}
	return false
}

// scan looks through a returned value for one of the secret values and returns the first it finds, or "".
func scan(v reflect.Value, secret []string) string {
	found := ""
	walk(v, func(s string) bool {
		found = matchSecret(s, secret)
		return found != ""
	})
	return found
}

// echoed are the texts and ids the call was given: a query that hands back a value it was given has not leaked it.
func echoed(in []reflect.Value) []string {
	var out []string
	for _, v := range in[1:] {
		walk(v, func(s string) bool {
			out = append(out, s)
			return false
		})
	}
	return out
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

// asError is the error a reflected value holds, or nil.
func asError(v reflect.Value) error {
	if err, ok := v.Interface().(error); ok {
		return err
	}
	return nil
}
