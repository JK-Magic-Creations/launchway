package delivery_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery/deliverydb"
)

func (w *world) protect(t *testing.T, scope tenancy.Scope, id uuid.UUID, version int64, c delivery.ProtectionChange) (delivery.Environment, error) {
	t.Helper()
	var e delivery.Environment
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		e, err = w.r.Protect(ctx, u, id, version, c)
		return err
	})
	return e, err
}

// protections lists the protection entries recorded so far as field, from, to and whether it weakens.
func (w *world) protections(t *testing.T) [][4]any {
	t.Helper()
	var out [][4]any
	for _, r := range w.rec.Entries() {
		if r.Kind != delivery.KindProtectionChanged {
			continue
		}
		var f struct {
			Field, From, To string
			Weaker          bool
		}
		if err := json.Unmarshal(r.Facts, &f); err != nil {
			t.Fatal(err)
		}
		out = append(out, [4]any{f.Field, f.From, f.To, f.Weaker})
	}
	return out
}

func TestProtectionChangesAreRecordedWithWhatTheyWeaken(t *testing.T) {
	w := newWorld(t)
	e := w.mustCreate(t, w.a, "prod")
	steps := []struct {
		c      delivery.ProtectionChange
		field  string
		from   string
		to     string
		weaker bool
	}{
		{delivery.ProtectionChange{MinApprovals: ptr(2)}, "approvals", "1", "2", false},
		{delivery.ProtectionChange{MinApprovals: ptr(1)}, "approvals", "2", "1", true},
		{delivery.ProtectionChange{SelfApproval: ptr(delivery.Allow)}, "self_approval", "inherit", "allow", true},
		{delivery.ProtectionChange{SelfApproval: ptr(delivery.Deny)}, "self_approval", "allow", "deny", false},
		{delivery.ProtectionChange{EmergencyRollback: ptr(delivery.Allow)}, "emergency_rollback", "inherit", "allow", false},
		{delivery.ProtectionChange{EmergencyRollback: ptr(delivery.RequireApproval)}, "emergency_rollback", "allow", "require_approval", false},
		{delivery.ProtectionChange{ChangeMode: ptr(delivery.ModeNone)}, "change", "tier", "none", true},
		{delivery.ProtectionChange{ChangeMode: ptr(delivery.ModeRecord)}, "change", "none", "record", false},
		{delivery.ProtectionChange{ChangeMode: ptr(delivery.ModeRequired)}, "change", "record", "required", false},
		{delivery.ProtectionChange{ChangeMode: ptr(delivery.FollowStage)}, "change", "required", "tier", true},
		{delivery.ProtectionChange{Protection: ptr(delivery.Open)}, "protection", "tier", "open", true},
		{delivery.ProtectionChange{Protection: ptr(delivery.Protected)}, "protection", "open", "protected", false},
		{delivery.ProtectionChange{Protection: ptr(delivery.FollowStage)}, "protection", "protected", "tier", false},
		{delivery.ProtectionChange{Stage: ptr("staging")}, "tier", "production", "staging", true},
		{delivery.ProtectionChange{Stage: ptr("production")}, "tier", "staging", "production", false},
		{delivery.ProtectionChange{Window: ptr(&delivery.Window{From: "09:00", To: "16:00"})}, "window", "none", `{"from":"09:00","to":"16:00"}`, false},
		{delivery.ProtectionChange{Window: ptr(&delivery.Window{From: "08:00", To: "17:00"})}, "window", `{"from":"09:00","to":"16:00"}`, `{"from":"08:00","to":"17:00"}`, true},
		{delivery.ProtectionChange{Window: ptr((*delivery.Window)(nil))}, "window", `{"from":"08:00","to":"17:00"}`, "none", true},
		// Inherit resolves to the Organization's default in production: deny for self-approval and allow for an emergency rollback until
		// it says otherwise, so deny to inherit keeps what applies, and require_approval to inherit loosens it.
		{delivery.ProtectionChange{SelfApproval: ptr(delivery.Inherit)}, "self_approval", "deny", "inherit", false},
		{delivery.ProtectionChange{SelfApproval: ptr(delivery.Allow)}, "self_approval", "inherit", "allow", true},
		{delivery.ProtectionChange{SelfApproval: ptr(delivery.Deny)}, "self_approval", "allow", "deny", false},
		{delivery.ProtectionChange{SelfApproval: ptr(delivery.Allow)}, "self_approval", "deny", "allow", true},
		{delivery.ProtectionChange{EmergencyRollback: ptr(delivery.Inherit)}, "emergency_rollback", "require_approval", "inherit", true},
		{delivery.ProtectionChange{Window: ptr(&delivery.Window{From: "09:00", To: "16:00", Outside: "refuse"})}, "window", "none", `{"from":"09:00","to":"16:00","outside":"refuse"}`, false},
		{delivery.ProtectionChange{Window: ptr(&delivery.Window{From: "09:00", To: "16:00"})}, "window", `{"from":"09:00","to":"16:00","outside":"refuse"}`, `{"from":"09:00","to":"16:00"}`, true},
		{delivery.ProtectionChange{Window: ptr(&delivery.Window{From: "10:00", To: "15:00"})}, "window", `{"from":"09:00","to":"16:00"}`, `{"from":"10:00","to":"15:00"}`, false},
	}
	version := e.Version
	for i, s := range steps {
		got, err := w.protect(t, w.a, e.ID, version, s.c)
		if err != nil {
			t.Fatalf("step %d (%s): %v", i, s.field, err)
		}
		version = got.Version
		rec := w.protections(t)
		last := rec[len(rec)-1]
		if len(rec) != i+1 || last != [4]any{s.field, s.from, s.to, s.weaker} {
			t.Errorf("step %d: recorded %v, want %v", i, last, [4]any{s.field, s.from, s.to, s.weaker})
		}
	}
}

func TestProtectionRefusesWhatCannotWorkAndChangesNothingForANoOp(t *testing.T) {
	w := newWorld(t)
	e := w.mustCreateIn(t, w.a, "prod", "production")
	for name, c := range map[string]delivery.ProtectionChange{
		"a tier that is not defined": {Stage: ptr("uat")},
		"a bad tier key":             {Stage: ptr("Not A Key")},
		"a bad change setting":       {ChangeMode: ptr("always")},
		"a bad protection":           {Protection: ptr("maybe")},
		"approvals past the limit":   {MinApprovals: ptr(11)},
		"approvals of zero":          {MinApprovals: ptr(0)},
		"a bad self-approval":        {SelfApproval: ptr("maybe")},
		"a bad emergency rollback":   {EmergencyRollback: ptr("never")},
		"a bad window":               {Window: ptr(&delivery.Window{Zone: "Mars/Base"})},
	} {
		if _, err := w.protect(t, w.a, e.ID, e.Version, c); !errors.Is(err, delivery.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.protect(t, w.a, e.ID, e.Version+5, delivery.ProtectionChange{MinApprovals: ptr(2)}); !errors.Is(err, delivery.ErrVersion) {
		t.Errorf("a stale version: %v", err)
	}
	if _, err := w.protect(t, w.a, uuid.New(), 1, delivery.ProtectionChange{MinApprovals: ptr(2)}); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("an unknown id: %v", err)
	}
	same, err := w.protect(t, w.a, e.ID, e.Version, delivery.ProtectionChange{MinApprovals: ptr(1), SelfApproval: ptr(delivery.Inherit), Stage: ptr("production")})
	if err != nil || same.Version != e.Version || len(w.protections(t)) != 0 {
		t.Errorf("a change to what it already is: %+v %v %v", same, err, w.protections(t))
	}
	if _, err = w.protect(t, w.b, e.ID, e.Version, delivery.ProtectionChange{MinApprovals: ptr(2)}); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("another Organization's environment: %v", err)
	}
	if len(w.protections(t)) != 0 {
		t.Errorf("a refused change was recorded: %v", w.protections(t))
	}
}

func TestAStageMeaningIsWhatRulesKeyOn(t *testing.T) {
	w := newWorld(t)
	prod := w.mustCreate(t, w.a, "prod")
	meaning := func(e delivery.Environment) bool {
		var pl bool
		if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
			pl, err = w.r.Meaning(ctx, u, e)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return pl
	}
	if !meaning(prod) {
		t.Error("the built-in production tier is production-like")
	}
	if meaning(w.mustCreate(t, w.a, "dev")) {
		t.Error("the built-in dev tier is not")
	}
	// The Organization's own tier of a built-in key replaces the meaning, and an environment follows it; production is the exception.
	stg := w.mustCreate(t, w.a, "stg")
	if meaning(stg) {
		t.Error("the built-in staging tier is not production-like")
	}
	w.mustStage(t, w.a, "staging", true)
	if !meaning(stg) {
		t.Error("the Organization's staging tier says it is production-like")
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.CreateStage(ctx, u, "production", "Production", false)
		return err
	}); !errors.Is(err, delivery.ErrInvalid) || !meaning(prod) {
		t.Errorf("the Organization's tier of the key production is refused, and production stays production-like: %v", err)
	}
	// A tier of the key production that is stored anyway (by a restore, say) is not read as a loosening: production is production-like.
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		if _, serr := deliverydb.New(u.Tx()).CreateStage(ctx, deliverydb.CreateStageParams{OrgID: u.Organization(), ID: uuid.New(), Key: "production", Label: "Prod"}); serr != nil {
			return serr
		}
		return u.Record(ctx, entry.Entry{Kind: delivery.KindStageCreated, Target: entry.Ref{Kind: delivery.TargetStage, ID: uuid.New()}, Facts: map[string]any{"key": "production", "production_like": false}})
	}); err != nil {
		t.Fatal(err)
	}
	if !meaning(prod) {
		t.Error("a stored tier of the key production made production not production-like")
	}
	// The same key in another Organization keeps the built-in meaning.
	other := w.mustCreate(t, w.b, "prod")
	if err := w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) error {
		pl, err := w.r.Meaning(ctx, u, other)
		if !pl {
			t.Error("the other Organization's production tier follows another Organization's definition")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
