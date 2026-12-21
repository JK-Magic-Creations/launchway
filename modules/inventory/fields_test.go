package inventory_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
)

func (w *world) defineField(t *testing.T, scope tenancy.Scope, in inventory.NewField) (inventory.FieldDef, error) {
	t.Helper()
	var d inventory.FieldDef
	err := w.as(t, alice, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		d, err = w.r.DefineField(ctx, u, in)
		return err
	})
	return d, err
}

func (w *world) mustField(t *testing.T, scope tenancy.Scope, in inventory.NewField) inventory.FieldDef {
	t.Helper()
	d, err := w.defineField(t, scope, in)
	if err != nil {
		t.Fatalf("define %s: %v", in.Key, err)
	}
	return d
}

// vals is the custom values of a change, from pairs of a key and a value; an empty value takes the value off.
func vals(pairs ...string) []inventory.FieldValue {
	out := []inventory.FieldValue{}
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, inventory.FieldValue{Key: pairs[i], Value: pairs[i+1]})
	}
	return out
}

// valueOf is the value of a key among the values of a record, empty when it has none.
func valueOf(list []inventory.FieldValue, key string) string {
	for _, fv := range list {
		if fv.Key == key {
			return fv.Value
		}
	}
	return ""
}

// Each type holds the values of its kind and refuses the others; the answer shows each value as its type.
func TestEachTypeOfFieldHoldsItsKindOfValue(t *testing.T) {
	w := newWorld(t)
	for _, in := range []inventory.NewField{
		{Level: "project", Key: "note", Label: "Note", Type: "text"},
		{Level: "project", Key: "tier", Label: "Tier", Type: "choice", Choices: []string{"gold", "silver"}},
		{Level: "project", Key: "cost", Label: "Cost", Type: "number"},
		{Level: "project", Key: "go_live", Label: "Go live", Type: "date"},
		{Level: "project", Key: "pci", Label: "In scope", Type: "yes_no"},
		{Level: "project", Key: "docs", Label: "Docs", Type: "link"},
	} {
		w.mustField(t, w.a, in)
	}
	p := w.project(t, w.a, uuid.Nil, "checkout")
	good := vals("note", "hello", "tier", "gold", "cost", "12.50", "go_live", "2027-03-01", "pci", "true", "docs", "https://docs.example.com/x")
	got, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Fields: good})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"note": "hello", "tier": "gold", "cost": "12.5", "go_live": "2027-03-01", "pci": "true", "docs": "https://docs.example.com/x"}
	for k, v := range want {
		if got := valueOf(got.Fields, k); got != v {
			t.Errorf("field %s is %q, want %q", k, got, v)
		}
	}
	for name, bad := range map[string][]inventory.FieldValue{
		"a choice outside":        vals("tier", "bronze"),
		"a word for a number":     vals("cost", "cheap"),
		"a date that is none":     vals("go_live", "2027-13-40"),
		"a word for yes_no":       vals("pci", "yes"),
		"a link that is a script": vals("docs", "javascript:alert(1)"),
		"a field not defined":     vals("nothing", "x"),
	} {
		if _, err = w.updateProject(t, w.a, p.ID, got.Facts.Version, inventory.FactsChange{Fields: bad}); !errors.Is(err, inventory.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	cleared, err := w.updateProject(t, w.a, p.ID, got.Facts.Version, inventory.FactsChange{Fields: vals("note", "")})
	if err != nil || valueOf(cleared.Fields, "note") != "" || len(cleared.Fields) != len(want)-1 {
		t.Errorf("a field cleared: %+v %v", cleared.Fields, err)
	}
}

// A field is defined once for a level and a key; its choices go with a choice and with no other type; another Organization's fields
// are out of reach.
func TestAFieldIsDefinedOncePerLevelAndKey(t *testing.T) {
	w := newWorld(t)
	w.mustField(t, w.a, inventory.NewField{Level: "project", Key: "tier", Label: "Tier", Type: "choice", Choices: []string{"gold"}})
	for name, in := range map[string]inventory.NewField{
		"the key again":        {Level: "project", Key: "tier", Label: "Tier", Type: "text"},
		"a choice with none":   {Level: "project", Key: "other", Label: "x", Type: "choice"},
		"choices on a text":    {Level: "project", Key: "other", Label: "x", Type: "text", Choices: []string{"a"}},
		"a choice twice":       {Level: "project", Key: "other", Label: "x", Type: "choice", Choices: []string{"a", "a"}},
		"a type that is none":  {Level: "project", Key: "other", Label: "x", Type: "tensor"},
		"a level that is none": {Level: "galaxy", Key: "other", Label: "x", Type: "text"},
		"a key in upper case":  {Level: "project", Key: "Other", Label: "x", Type: "text"},
		"who edits it":         {Level: "project", Key: "other", Label: "x", Type: "text", EditableBy: "anyone"},
	} {
		if _, err := w.defineField(t, w.a, in); err == nil || (!errors.Is(err, inventory.ErrInvalid) && !errors.Is(err, inventory.ErrTaken)) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.mustField(t, w.a, inventory.NewField{Level: "product", Key: "tier", Label: "Tier", Type: "text"})
	w.mustField(t, w.b, inventory.NewField{Level: "project", Key: "tier", Label: "Tier", Type: "text"})
	var got []inventory.FieldDef
	if err := w.as(t, alice, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		got, err = w.r.ListFields(ctx, u, "", "", "", "", 10)
		return err
	}); err != nil || len(got) != 2 || got[0].Level != "product" {
		t.Errorf("the list: %+v %v", got, err)
	}
	if err := w.cellSetting(t, w.a, inventory.SettingMaxFields, "2"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.defineField(t, w.a, inventory.NewField{Level: "project", Key: "third", Label: "x", Type: "text"}); !errors.Is(err, inventory.ErrLimit) {
		t.Errorf("a third field past the limit: %v", err)
	}
}

// A required field is given to every new Product and keeps a value; a field only the owner may edit is refused to anyone else.
func TestRequiredAndOwnerOnlyFieldsAreHeld(t *testing.T) {
	w := newWorld(t)
	w.mustField(t, w.a, inventory.NewField{Level: "product", Key: "cost_center", Label: "Cost center", Type: "text", Required: true})
	w.mustField(t, w.a, inventory.NewField{Level: "product", Key: "budget", Label: "Budget", Type: "number", EditableBy: "owner"})
	if _, err := w.newProduct(t, w.a, inventory.NewProduct{Name: "Payments"}); !errors.Is(err, inventory.ErrInvalid) {
		t.Fatalf("a Product with no value of a required field: %v", err)
	}
	p, err := w.newProduct(t, w.a, inventory.NewProduct{Name: "Payments", Owner: alice, Fields: vals("cost_center", "CC-1", "budget", "1000")})
	if err != nil || valueOf(p.Fields, "cost_center") != "CC-1" || valueOf(p.Fields, "budget") != "1000" {
		t.Fatalf("a Product with the values: %+v %v", p.Fields, err)
	}
	if _, err = w.changeProduct(t, w.a, p, inventory.ProductChange{Fields: vals("cost_center", "")}); !errors.Is(err, inventory.ErrInvalid) {
		t.Errorf("a required field cleared: %v", err)
	}
	var theirs inventory.Product
	err = w.as(t, bob, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		theirs, err = w.r.UpdateProduct(ctx, u, p.ID, p.Version, inventory.ProductChange{Fields: vals("budget", "5")})
		return err
	})
	if !errors.Is(err, inventory.ErrNotYours) {
		t.Errorf("a field of the owner, set by another person: %+v %v", theirs.Fields, err)
	}
	mine, err := w.changeProduct(t, w.a, p, inventory.ProductChange{Fields: vals("budget", "2000")})
	if err != nil || valueOf(mine.Fields, "budget") != "2000" {
		t.Errorf("the owner changes it: %+v %v", mine.Fields, err)
	}
}

// A retired field keeps its values, takes no new one, and a value of a field of another level is not a value of this one.
func TestARetiredFieldKeepsItsValuesAndTakesNoNew(t *testing.T) {
	w := newWorld(t)
	d := w.mustField(t, w.a, inventory.NewField{Level: "project", Key: "note", Label: "Note", Type: "text"})
	p := w.project(t, w.a, uuid.Nil, "checkout")
	first, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Fields: vals("note", "a")})
	if err != nil {
		t.Fatal(err)
	}
	retire := func(scope tenancy.Scope, version int64) (inventory.FieldDef, error) {
		var out inventory.FieldDef
		rerr := w.as(t, alice, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
			out, err = w.r.RetireField(ctx, u, "project", "note", version)
			return err
		})
		return out, rerr
	}
	if _, err = retire(w.b, d.Version); !errors.Is(err, inventory.ErrNotFound) {
		t.Errorf("a field of another Organization: %v", err)
	}
	if _, err = retire(w.a, d.Version+3); !errors.Is(err, inventory.ErrVersion) {
		t.Errorf("a stale version: %v", err)
	}
	done, err := retire(w.a, d.Version)
	if err != nil || !done.Retired {
		t.Fatalf("retire: %+v %v", done, err)
	}
	if _, err = w.updateProject(t, w.a, p.ID, first.Facts.Version, inventory.FactsChange{Fields: vals("note", "b")}); !errors.Is(err, inventory.ErrInvalid) {
		t.Errorf("a new value of a retired field: %v", err)
	}
	if got := w.mustRead(t, alice, p.ID); valueOf(got.Fields, "note") != "a" {
		t.Errorf("the value it holds stays: %+v", got.Fields)
	}
	if got := w.kinds(); !slices.Contains(got, "inventory.field_retired") || !slices.Contains(got, "inventory.field_defined") {
		t.Errorf("entries: %v", got)
	}
}

// The list filters by an identifier and by a custom field, together with the other filters, and pages stay stable.
func TestTheListFiltersByIdentifierAndByField(t *testing.T) {
	w := newWorld(t)
	w.mustScheme(t, w.a, inventory.NewScheme{Key: "asset_id", Label: "Asset id", Levels: []string{"project"}})
	w.mustField(t, w.a, inventory.NewField{Level: "project", Key: "pci", Label: "PCI", Type: "yes_no"})
	w.mustField(t, w.a, inventory.NewField{Level: "project", Key: "tier", Label: "Tier", Type: "choice", Choices: []string{"gold", "silver"}})
	w.mustField(t, w.a, inventory.NewField{Level: "project", Key: "cost", Label: "Cost", Type: "number"})
	for _, row := range []struct {
		name string
		c    inventory.FactsChange
	}{
		{"checkout", inventory.FactsChange{Identifiers: ids("asset_id", "AS-1"), Tags: &[]string{"web"}, Fields: vals("pci", "true", "tier", "gold", "cost", "10")}},
		{"ledger", inventory.FactsChange{Identifiers: ids("asset_id", "AS-2"), Fields: vals("pci", "true", "tier", "silver", "cost", "10.0")}},
		{"catalog", inventory.FactsChange{Fields: vals("pci", "false")}},
	} {
		if _, err := w.updateProject(t, w.a, w.project(t, w.a, uuid.Nil, row.name).ID, 0, row.c); err != nil {
			t.Fatalf("%s: %v", row.name, err)
		}
	}
	for name, c := range map[string]struct {
		q    inventory.ProjectQuery
		want []string
	}{
		"an identifier":      {inventory.ProjectQuery{Identifier: &inventory.Identifier{Scheme: "asset_id", Value: "AS-2"}}, []string{"ledger"}},
		"an identifier none": {inventory.ProjectQuery{Identifier: &inventory.Identifier{Scheme: "asset_id", Value: "AS-9"}}, []string{}},
		"a yes":              {inventory.ProjectQuery{FieldKey: "pci", FieldValue: "true"}, []string{"checkout", "ledger"}},
		"a no":               {inventory.ProjectQuery{FieldKey: "pci", FieldValue: "false"}, []string{"catalog"}},
		"a choice":           {inventory.ProjectQuery{FieldKey: "tier", FieldValue: "gold"}, []string{"checkout"}},
		"a number":           {inventory.ProjectQuery{FieldKey: "cost", FieldValue: "10"}, []string{"checkout", "ledger"}},
		"a field and a tag":  {inventory.ProjectQuery{FieldKey: "pci", FieldValue: "true", Tag: "web"}, []string{"checkout"}},
		"all three":          {inventory.ProjectQuery{FieldKey: "pci", FieldValue: "true", Identifier: &inventory.Identifier{Scheme: "asset_id", Value: "AS-1"}, Tag: "web"}, []string{"checkout"}},
		"two that disagree":  {inventory.ProjectQuery{FieldKey: "tier", FieldValue: "silver", Identifier: &inventory.Identifier{Scheme: "asset_id", Value: "AS-1"}}, []string{}},
	} {
		got, err := w.list(t, alice, w.a, c.q)
		if err != nil || !slices.Equal(paths(got), c.want) {
			t.Errorf("%s: %v %v, want %v", name, paths(got), err, c.want)
		}
	}
	for name, q := range map[string]inventory.ProjectQuery{
		"a scheme that is none":     {Identifier: &inventory.Identifier{Scheme: "nothing", Value: "1"}},
		"a field that is none":      {FieldKey: "nothing", FieldValue: "1"},
		"a value of the wrong type": {FieldKey: "tier", FieldValue: "bronze"},
		"a field with no value":     {FieldKey: "tier"},
	} {
		if _, err := w.list(t, alice, w.a, q); !errors.Is(err, inventory.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if other, err := w.list(t, alice, w.b, inventory.ProjectQuery{FieldKey: "pci", FieldValue: "true"}); !errors.Is(err, inventory.ErrInvalid) || len(other) != 0 {
		t.Errorf("a filter by another Organization's field: %v %v", paths(other), err)
	}
}

// A field of the type person or group takes no value yet, because the members and groups of the Organization cannot be looked up;
// an id that cannot be checked is not kept.
func TestPersonAndGroupFieldsTakeNoValueYet(t *testing.T) {
	w := newWorld(t)
	w.mustField(t, w.a, inventory.NewField{Level: "project", Key: "lead", Label: "Lead", Type: "person"})
	w.mustField(t, w.a, inventory.NewField{Level: "project", Key: "team", Label: "Team", Type: "group"})
	p := w.project(t, w.a, uuid.Nil, "checkout")
	for _, c := range [][]inventory.FieldValue{vals("lead", uuid.NewString()), vals("lead", alice.String()), vals("team", "ad-payments")} {
		if _, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Fields: c}); !errors.Is(err, inventory.ErrNotAvailable) {
			t.Errorf("%v: %v", c, err)
		}
	}
}

// A number is kept as the decimal it was written in, and a number a double could not hold exactly is refused.
func TestNumbersAreKeptAsWrittenAndRefusedWhenTooLong(t *testing.T) {
	w := newWorld(t)
	w.mustField(t, w.a, inventory.NewField{Level: "project", Key: "cost", Label: "Cost", Type: "number"})
	n := 0
	try := func(in string) (inventory.ProjectView, error) {
		n++
		return w.updateProject(t, w.a, w.project(t, w.a, uuid.Nil, fmt.Sprintf("p%d", n)).ID, 0, inventory.FactsChange{Fields: vals("cost", in)})
	}
	for in, want := range map[string]string{"12.50": "12.5", "-0": "0", "100": "100", "0.000001": "0.000001", "123456789012345": "123456789012345", "-7.25": "-7.25"} {
		if got, err := try(in); err != nil || valueOf(got.Fields, "cost") != want {
			t.Errorf("%s is kept as %q: %v", in, valueOf(got.Fields, "cost"), err)
		}
	}
	for _, bad := range []string{"0012", "1234567890123456", "1e3", "0.1234567890123456", "1,5", "NaN", "+1", ".5"} {
		if _, err := try(bad); !errors.Is(err, inventory.ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// A manager cannot take an unowned record and change a field only the owner may change in the same call.
func TestTakingARecordDoesNotLetYouChangeTheFieldsOfItsOwner(t *testing.T) {
	w := newWorld(t)
	w.mustField(t, w.a, inventory.NewField{Level: "project", Key: "budget", Label: "Budget", Type: "number", EditableBy: "owner"})
	p := w.project(t, w.a, uuid.Nil, "checkout")
	if _, err := w.updateProjectAs(t, bob, w.a, p.ID, 0, inventory.FactsChange{Owner: &bob, Fields: vals("budget", "5")}); !errors.Is(err, inventory.ErrNotYours) {
		t.Errorf("take and change in one call: %v", err)
	}
	took, err := w.updateProjectAs(t, bob, w.a, p.ID, 0, inventory.FactsChange{Owner: &bob})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.updateProjectAs(t, bob, w.a, p.ID, took.Facts.Version, inventory.FactsChange{Fields: vals("budget", "5")}); err != nil {
		t.Errorf("the owner changes it in a call of their own: %v", err)
	}
}
