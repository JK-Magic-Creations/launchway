package entry_test

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

var (
	orgID  = uuid.MustParse("0192a3b4-0000-7000-8000-000000000001")
	person = uuid.MustParse("0192a3b4-3333-7000-8000-000000000004")
	thing  = uuid.MustParse("0192a3b4-4444-7000-8000-000000000005")
	start  = time.Date(2026, 12, 12, 1, 2, 3, 4000, time.UTC)
)

// vector is one line of testdata/sum_vectors.json: the fields of an entry as text and the sum an independent program made of them.
type vector struct {
	Name, Kind, Outcome, ActorKind, Via, Operation, Request, TargetKind, Facts, Sum string
	Org, ID, ActorRef, OnBehalf, Token, TargetID, Delegation                        string
	At                                                                              int64
}

func (v vector) row(t *testing.T) entry.Row {
	t.Helper()
	id := func(s string) uuid.UUID {
		if s == "" {
			return uuid.Nil
		}
		return uuid.MustParse(s)
	}
	return entry.Row{
		OrgID: id(v.Org), ID: id(v.ID), At: time.UnixMicro(v.At).UTC(), Kind: entry.Kind(v.Kind), Outcome: entry.Outcome(v.Outcome),
		Actor:     entry.Actor{Kind: entry.ActorKind(v.ActorKind), Ref: id(v.ActorRef), OnBehalfOf: id(v.OnBehalf), Via: v.Via, TokenRef: id(v.Token), Delegation: id(v.Delegation)},
		Operation: v.Operation, Request: v.Request, Target: entry.Ref{Kind: v.TargetKind, ID: id(v.TargetID)}, Facts: []byte(v.Facts),
	}
}

func TestTheSumOfAnEntryMatchesTheGoldenVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/sum_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Name       string `json:"name"`
		Org        string `json:"org"`
		ID         string `json:"id"`
		At         int64  `json:"at"`
		Kind       string `json:"kind"`
		Outcome    string `json:"outcome"`
		ActorKind  string `json:"actor_kind"`
		ActorRef   string `json:"actor_ref"`
		OnBehalf   string `json:"on_behalf"`
		Via        string `json:"via"`
		Token      string `json:"token"`
		Operation  string `json:"operation"`
		Request    string `json:"request"`
		TargetKind string `json:"target_kind"`
		TargetID   string `json:"target_id"`
		Facts      string `json:"facts"`
		Delegation string `json:"delegation"`
		Sum        string `json:"sum"`
	}
	if err = json.Unmarshal(raw, &vectors); err != nil || len(vectors) < 3 {
		t.Fatalf("the vectors: %d, %v", len(vectors), err)
	}
	for _, v := range vectors {
		row := vector{Name: v.Name, Kind: v.Kind, Outcome: v.Outcome, ActorKind: v.ActorKind, Via: v.Via, Operation: v.Operation, Request: v.Request,
			TargetKind: v.TargetKind, Facts: v.Facts, Org: v.Org, ID: v.ID, ActorRef: v.ActorRef, OnBehalf: v.OnBehalf, Token: v.Token, TargetID: v.TargetID, Delegation: v.Delegation, At: v.At}.row(t)
		sum, serr := row.ComputeSum()
		if serr != nil || hex.EncodeToString(sum) != v.Sum {
			t.Errorf("%s: sum %x, %v; the vector says %s", v.Name, sum, serr, v.Sum)
		}
	}
}

func TestEveryFieldOfAnEntryChangesItsSum(t *testing.T) {
	base := vector{Org: orgID.String(), ID: thing.String(), At: 5, Kind: "api.call", Outcome: "succeeded", ActorKind: "person", ActorRef: person.String(), Via: "session",
		Operation: "op", Request: "rq", TargetKind: "organization", TargetID: orgID.String(), Facts: "{}"}.row(t)
	want, err := base.ComputeSum()
	if err != nil {
		t.Fatal(err)
	}
	other := uuid.MustParse("0192a3b4-9999-7000-8000-0000000000ff")
	for name, change := range map[string]func(r *entry.Row){
		"org":       func(r *entry.Row) { r.OrgID = other },
		"id":        func(r *entry.Row) { r.ID = other },
		"at":        func(r *entry.Row) { r.At = r.At.Add(time.Microsecond) },
		"kind":      func(r *entry.Row) { r.Kind = "api.other" },
		"outcome":   func(r *entry.Row) { r.Outcome = entry.Denied },
		"actorKind": func(r *entry.Row) { r.Actor.Kind = entry.ActorService },
		"actorRef":  func(r *entry.Row) { r.Actor.Ref = other },
		"onBehalf":  func(r *entry.Row) { r.Actor.OnBehalfOf = other },
		"via":       func(r *entry.Row) { r.Actor.Via = entry.ViaToken },
		"token":     func(r *entry.Row) { r.Actor.TokenRef = other },
		"operation": func(r *entry.Row) { r.Operation = "op2" },
		"request":   func(r *entry.Row) { r.Request = "rq2" },
		"tgtKind":   func(r *entry.Row) { r.Target.Kind = "organization.x" },
		"tgtID":     func(r *entry.Row) { r.Target.ID = other },
		"facts":     func(r *entry.Row) { r.Facts = []byte(`{"a":1}`) },
	} {
		r := base
		change(&r)
		got, serr := r.ComputeSum()
		if serr != nil || string(got) == string(want) {
			t.Errorf("changing %s left the sum the same (%v)", name, serr)
		}
	}
	// A delegation added, changed and dropped again: the one field that is in the form only when there is one.
	delegated := base
	delegated.Actor.Delegation = other
	with, derr := delegated.ComputeSum()
	delegated.Actor.Delegation = thing
	changed, cerr := delegated.ComputeSum()
	delegated.Actor.Delegation = uuid.Nil
	dropped, xerr := delegated.ComputeSum()
	if derr != nil || cerr != nil || xerr != nil || string(with) == string(want) || string(changed) == string(with) || string(changed) == string(want) || string(dropped) != string(want) {
		t.Errorf("the delegation in the sum: %v %v %v", derr, cerr, xerr)
	}
	// An absent operation and an empty one are the same thing, and the one place a field moving to its neighbour could hide.
	a, b := base, base
	a.Operation, a.Request = "ab", ""
	b.Operation, b.Request = "a", "b"
	sa, aerr := a.ComputeSum()
	sb, berr := b.ComputeSum()
	if aerr != nil || berr != nil {
		t.Fatal(aerr, berr)
	}
	if string(sa) == string(sb) {
		t.Error("two fields that share their letters have the same sum")
	}
}

func declared(t *testing.T) *entry.Registry {
	t.Helper()
	reg := entry.NewRegistry()
	err := reg.Declare("blob", entry.Spec{Kind: "blob.object.tombstoned", Explain: "An object was marked for removal.", Fields: []entry.Field{
		{Name: "store", Type: entry.FieldString, Max: 16}, {Name: "bytes", Type: entry.FieldInt}, {Name: "held", Type: entry.FieldBool},
		{Name: "session", Type: entry.FieldUUID}, {Name: "until", Type: entry.FieldTime},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func maker(reg *entry.Registry) entry.Maker {
	n := 0
	return entry.Maker{Registry: reg, Clock: clock.NewFake(start), NewID: func() (uuid.UUID, error) {
		n++
		return uuid.UUID{15: byte(n & 0xff)}, nil
	}}
}

func actorCtx() context.Context {
	return entry.WithCall(entry.WithActor(context.Background(), entry.Actor{Kind: entry.ActorPerson, Ref: person, Via: entry.ViaSession}), entry.Call{Operation: "blob.object.delete", Method: "DELETE", Request: "r-1"})
}

func tombstone(facts map[string]any) entry.Entry {
	return entry.Entry{Kind: "blob.object.tombstoned", Target: entry.Ref{Kind: "blob.object", ID: thing}, Facts: facts}
}

func TestARowIsMadeFromTheEntryTheContextAndTheClock(t *testing.T) {
	m := maker(declared(t))
	row, err := m.Row(actorCtx(), orgID, tombstone(map[string]any{"store": "main", "bytes": int64(7), "held": true, "until": time.Date(2027, 1, 2, 3, 4, 5, 6000, time.FixedZone("x", 3600))}))
	if err != nil {
		t.Fatal(err)
	}
	if row.OrgID != orgID || row.ID != (uuid.UUID{15: 1}) || !row.At.Equal(start.Truncate(time.Microsecond)) || row.At.Location() != time.UTC {
		t.Errorf("the row is %+v", row)
	}
	if row.Actor.Ref != person || row.Actor.Via != entry.ViaSession || row.Operation != "blob.object.delete" || row.Request != "r-1" || row.Outcome != entry.Succeeded {
		t.Errorf("the actor and the call are not the context's: %+v", row)
	}
	const want = `{"bytes":7,"held":true,"store":"main","until":"2027-01-02T02:04:05.000006Z"}`
	if string(row.Facts) != want {
		t.Errorf("facts %s, want %s", row.Facts, want)
	}
	if sum, serr := row.ComputeSum(); serr != nil || string(sum) != string(row.Sum) || len(row.Sum) != 32 {
		t.Errorf("the sum is not the sum of the row: %v", serr)
	}
}

func TestWhatTheKindDoesNotDeclareIsRefused(t *testing.T) {
	m := maker(declared(t))
	ctx := actorCtx()
	tooLong := strings.Repeat("x", 17)
	for name, c := range map[string]struct {
		e    entry.Entry
		want error
	}{
		"an undeclared kind":        {entry.Entry{Kind: "blob.nothing", Target: entry.Ref{Kind: "x", ID: thing}}, entry.ErrUndeclared},
		"an undeclared fact":        {tombstone(map[string]any{"colour": "red"}), entry.ErrNotAllowedField},
		"a fact named for a column": {tombstone(map[string]any{"actor_ref": person}), entry.ErrNotAllowedField},
		"the wrong type":            {tombstone(map[string]any{"bytes": "7"}), entry.ErrNotAllowedField},
		"an int that is not int64":  {tombstone(map[string]any{"bytes": 7}), entry.ErrNotAllowedField},
		"beyond 2^53":               {tombstone(map[string]any{"bytes": int64(1) << 54}), entry.ErrNotAllowedField},
		"a long string":             {tombstone(map[string]any{"store": tooLong}), entry.ErrNotAllowedField},
		"a zero byte":               {tombstone(map[string]any{"store": "a\x00b"}), entry.ErrNotAllowedField},
		"bad UTF-8":                 {tombstone(map[string]any{"store": "a\xffb"}), entry.ErrNotAllowedField},
		"a zero uuid":               {tombstone(map[string]any{"session": uuid.Nil}), entry.ErrNotAllowedField},
		"a zero time":               {tombstone(map[string]any{"until": time.Time{}}), entry.ErrNotAllowedField},
		"a uuid as text":            {tombstone(map[string]any{"session": thing.String()}), entry.ErrNotAllowedField},
		"private fields":            {entry.Entry{Kind: "blob.object.tombstoned", Target: entry.Ref{Kind: "x", ID: thing}, Private: map[string]any{"a": "b"}}, entry.ErrPrivateNotAvailable},
		"a subject":                 {entry.Entry{Kind: "blob.object.tombstoned", Target: entry.Ref{Kind: "x", ID: thing}, Subject: person}, entry.ErrPrivateNotAvailable},
		"a change":                  {entry.Entry{Kind: "blob.object.tombstoned", Target: entry.Ref{Kind: "x", ID: thing}, Change: person}, entry.ErrControlledNotAvailable},
		"a decision":                {entry.Entry{Kind: "blob.object.tombstoned", Target: entry.Ref{Kind: "x", ID: thing}, Decision: person}, entry.ErrControlledNotAvailable},
		"no target":                 {entry.Entry{Kind: "blob.object.tombstoned"}, entry.ErrBadEntry},
		"a target kind in capitals": {entry.Entry{Kind: "blob.object.tombstoned", Target: entry.Ref{Kind: "Blob", ID: thing}}, entry.ErrBadEntry},
		"an outcome nobody has":     {entry.Entry{Kind: "blob.object.tombstoned", Target: entry.Ref{Kind: "x", ID: thing}, Outcome: "maybe"}, entry.ErrBadEntry},
	} {
		if row, err := m.Row(ctx, orgID, c.e); !errors.Is(err, c.want) {
			t.Errorf("%s: got %+v, %v; want %v", name, row, err, c.want)
		}
	}
	huge := map[string]any{}
	reg := entry.NewRegistry()
	var fields []entry.Field
	for i := 0; i < 16; i++ {
		name := "f" + string(rune('a'+i))
		fields = append(fields, entry.Field{Name: name, Type: entry.FieldString, Max: 256})
		huge[name] = strings.Repeat("y", 200)
	}
	if err := reg.Declare("big", entry.Spec{Kind: "big.thing", Explain: "A big thing.", Fields: fields}); err != nil {
		t.Fatal(err)
	}
	if _, err := maker(reg).Row(ctx, orgID, entry.Entry{Kind: "big.thing", Target: entry.Ref{Kind: "x", ID: thing}, Facts: huge}); !errors.Is(err, entry.ErrTooLarge) {
		t.Errorf("facts of 3 KB: %v", err)
	}
}

func TestACallerCannotNameTheActorTheCallTheTimeOrTheOrganization(t *testing.T) {
	// Entry is the only thing a part passes: it has no field for any of them.
	typ := reflect.TypeOf(entry.Entry{})
	allowed := map[string]bool{"Kind": true, "Target": true, "Outcome": true, "Facts": true, "Private": true, "Subject": true, "Change": true, "Decision": true}
	for i := range typ.NumField() {
		if name := typ.Field(i).Name; !allowed[name] {
			t.Errorf("Entry has a field %s: an entry would say something the context, the clock or the transaction must", name)
		}
	}
	// And a fact cannot stand in for one: a name the kind does not declare, or that belongs to the entry, is refused.
	m := maker(declared(t))
	for _, name := range []string{"actor", "actor_ref", "operation", "request", "org_id", "at", "id", "via", "token_ref"} {
		if _, err := m.Row(actorCtx(), orgID, tombstone(map[string]any{name: "x"})); !errors.Is(err, entry.ErrNotAllowedField) {
			t.Errorf("a fact named %s: %v", name, err)
		}
	}
	// What the row says is the context's, whatever the entry holds.
	other := entry.WithActor(context.Background(), entry.Actor{Kind: entry.ActorService, Ref: thing, Via: entry.ViaToken, TokenRef: person})
	row, err := m.Row(other, orgID, tombstone(nil))
	if err != nil || row.Actor.Kind != entry.ActorService || row.Actor.Ref != thing || row.Actor.TokenRef != person || row.Operation != "" {
		t.Errorf("%+v, %v", row, err)
	}
}

func TestTheActorMustBeOneTheLedgerCanHold(t *testing.T) {
	m := maker(declared(t))
	for name, ctx := range map[string]context.Context{
		"none":                context.Background(),
		"an unknown kind":     entry.WithActor(context.Background(), entry.Actor{Kind: "ghost", Ref: person, Via: entry.ViaJob}),
		"an unknown way in":   entry.WithActor(context.Background(), entry.Actor{Kind: entry.ActorPerson, Ref: person, Via: "telepathy"}),
		"a person with no id": entry.WithActor(context.Background(), entry.Actor{Kind: entry.ActorPerson, Via: entry.ViaSession}),
	} {
		if _, err := m.Row(ctx, orgID, tombstone(nil)); !errors.Is(err, entry.ErrNoActor) {
			t.Errorf("%s: %v", name, err)
		}
	}
	system := entry.WithActor(context.Background(), entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob})
	if row, err := m.Row(system, orgID, tombstone(nil)); err != nil || row.Actor.Ref != uuid.Nil {
		t.Errorf("the system has no principal: %+v, %v", row, err)
	}
	long := entry.WithCall(actorCtx(), entry.Call{Operation: strings.Repeat("o", 201)})
	if _, err := m.Row(long, orgID, tombstone(nil)); !errors.Is(err, entry.ErrBadEntry) {
		t.Errorf("an operation of 201 bytes: %v", err)
	}
}

func TestADeclarationIsHeldToTheRules(t *testing.T) {
	ok := entry.Spec{Kind: "blob.a.b", Explain: "Something happened."}
	for name, c := range map[string]struct {
		part string
		spec entry.Spec
	}{
		"another part's kind":    {"api", ok},
		"no explanation":         {"blob", entry.Spec{Kind: "blob.a.b"}},
		"a two-line explanation": {"blob", entry.Spec{Kind: "blob.a.b", Explain: "One.\nTwo."}},
		"a long explanation":     {"blob", entry.Spec{Kind: "blob.a.b", Explain: strings.Repeat("e", 241)}},
		"a bad kind":             {"blob", entry.Spec{Kind: "blob", Explain: "x."}},
		"capitals":               {"blob", entry.Spec{Kind: "blob.Thing", Explain: "x."}},
		"a bad part":             {"Blob", ok},
		"a fact of no type":      {"blob", entry.Spec{Kind: "blob.a.b", Explain: "x.", Fields: []entry.Field{{Name: "a", Type: "float"}}}},
		"a twice-named fact":     {"blob", entry.Spec{Kind: "blob.a.b", Explain: "x.", Fields: []entry.Field{{Name: "a", Type: entry.FieldBool}, {Name: "a", Type: entry.FieldBool}}}},
		"a reserved fact":        {"blob", entry.Spec{Kind: "blob.a.b", Explain: "x.", Fields: []entry.Field{{Name: "actor_ref", Type: entry.FieldUUID}}}},
		"a string too long":      {"blob", entry.Spec{Kind: "blob.a.b", Explain: "x.", Fields: []entry.Field{{Name: "a", Type: entry.FieldString, Max: 257}}}},
		"a length on a bool":     {"blob", entry.Spec{Kind: "blob.a.b", Explain: "x.", Fields: []entry.Field{{Name: "a", Type: entry.FieldBool, Max: 3}}}},
		"the call kind again":    {"api", entry.Spec{Kind: entry.CallKind, Explain: "x."}},
	} {
		if err := entry.NewRegistry().Declare(c.part, c.spec); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	reg := entry.NewRegistry()
	if err := reg.Declare("blob", ok); err != nil {
		t.Fatal(err)
	}
	if err := reg.Declare("blob", ok); !errors.Is(err, entry.ErrDuplicateKind) {
		t.Errorf("a kind twice: %v", err)
	}
	if err := reg.Declare("blob", entry.Spec{Kind: "blob.c.d", Explain: "x."}, entry.Spec{Kind: "blob.c.d", Explain: "x."}); !errors.Is(err, entry.ErrDuplicateKind) {
		t.Errorf("a kind twice in one call: %v", err)
	}
	if _, found := reg.Lookup("blob.c.d"); found {
		t.Error("a refused call left a kind behind")
	}
	reg.Freeze()
	if err := reg.Declare("blob", entry.Spec{Kind: "blob.e.f", Explain: "x."}); !errors.Is(err, entry.ErrFrozen) {
		t.Errorf("after the freeze: %v", err)
	}
}

func TestTheFirstEntryFreezesTheRegistry(t *testing.T) {
	reg := declared(t)
	if reg.Frozen() {
		t.Fatal("frozen before use")
	}
	if _, err := maker(reg).Row(actorCtx(), orgID, tombstone(nil)); err != nil {
		t.Fatal(err)
	}
	if !reg.Frozen() {
		t.Error("an entry was made and the registry is still open")
	}
	kinds := reg.Kinds()
	if len(kinds) != 2 || kinds[0].Kind != "api.call" || kinds[1].Kind != "blob.object.tombstoned" {
		t.Errorf("the catalogue is %+v", kinds)
	}
}

func TestAKindUnderChangeControlIsRefusedForNow(t *testing.T) {
	reg := entry.NewRegistry()
	if err := reg.Declare("hold", entry.Spec{Kind: "hold.placed", Explain: "A hold was placed.", Controlled: true}); err != nil {
		t.Fatal(err)
	}
	_, err := maker(reg).Row(actorCtx(), orgID, entry.Entry{Kind: "hold.placed", Target: entry.Ref{Kind: "x", ID: thing}})
	if !errors.Is(err, entry.ErrControlledNotAvailable) {
		t.Errorf("got %v", err)
	}
}

func TestOutcomeAndActorWordsAreClosed(t *testing.T) {
	if entry.Outcome("").Resolved() != entry.Succeeded || !entry.Outcome("").Valid() || entry.Outcome("x").Valid() {
		t.Error("the zero outcome is succeeded and no other word is one")
	}
	if len(entry.Actors()) != 10 || len(entry.Vias()) != 9 {
		t.Errorf("%d actor kinds and %d ways in", len(entry.Actors()), len(entry.Vias()))
	}
}

// Only a person who is signed in does a thing in person; every other way in, and every other kind of actor in a session, is not one.
func TestOnlyASignedInPersonActsInPerson(t *testing.T) {
	for _, kind := range entry.Actors() {
		for _, via := range entry.Vias() {
			want := kind == entry.ActorPerson && via == entry.ViaSession
			if got := (entry.Actor{Kind: kind, Ref: person, Via: via}).InPerson(); got != want {
				t.Errorf("%s by %s acts in person: %v, want %v", kind, via, got, want)
			}
		}
	}
}
