package inventory

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory/inventorydb"
)

// Identifier is one external identifier of a record: a value of a scheme the Organization defined.
type Identifier struct {
	Scheme string `json:"scheme"`
	Value  string `json:"value"`
}

// Scheme is a kind of identifier an Organization defines: what it is called, which records may or must carry it, what a value looks
// like and whether a value belongs to one record only.
type Scheme struct {
	ID        uuid.UUID
	Key       string
	Label     string
	Pattern   string
	Unique    bool
	Levels    []string
	Required  []string
	Retired   bool
	Version   int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NewScheme is what a scheme is defined with.
type NewScheme struct {
	Key      string
	Label    string
	Pattern  string
	Unique   bool
	Levels   []string
	Required []string
}

var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

func schemeOf(r inventorydb.InventoryIdentifierScheme) Scheme {
	return Scheme{ID: r.ID, Key: r.Key, Label: r.Label, Pattern: text(r.Pattern), Unique: r.IsUnique, Levels: r.Levels, Required: r.RequiredLevels,
		Retired: r.RetiredAt != nil, Version: r.Version, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}
}

// recordLevels are the levels whose records can carry identifiers and fields today.
func recordLevels() []string { return []string{LevelProduct, LevelProject} }

// DefineScheme defines an identifier scheme of the unit's Organization and records it.
func (r *Records) DefineScheme(ctx context.Context, u *work.Unit, in NewScheme) (Scheme, error) {
	if !keyPattern.MatchString(in.Key) {
		return Scheme{}, refuse(ErrInvalid, "the key is lower-case letters, digits and underscores, starting with a letter, at most 40")
	}
	if err := checkName("label", in.Label); err != nil {
		return Scheme{}, err
	}
	if err := checkPattern(in.Pattern); err != nil {
		return Scheme{}, err
	}
	if err := checkSchemeLevels(in.Levels, in.Required); err != nil {
		return Scheme{}, err
	}
	most, err := r.settings.Int(ctx, u, SettingMaxSchemes)
	if err != nil {
		return Scheme{}, err
	}
	q, org := inventorydb.New(u.Tx()), u.Organization()
	held, err := q.CountSchemes(ctx, inventorydb.CountSchemesParams{OrgID: org, Bound: bound32(most)})
	if err != nil {
		return Scheme{}, err
	}
	if held >= most {
		return Scheme{}, refuse(ErrLimit, "this Organization holds its limit of %d identifier schemes", most)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Scheme{}, err
	}
	row, err := q.InsertScheme(ctx, inventorydb.InsertSchemeParams{OrgID: org, ID: id, Key: in.Key, Label: in.Label, Pattern: nullable(in.Pattern), IsUnique: in.Unique,
		Levels: in.Levels, RequiredLevels: nonNilText(in.Required)})
	if tenancy.IsDuplicate(err) {
		return Scheme{}, refuse(ErrTaken, "another identifier scheme has the key %q", in.Key)
	}
	if err != nil {
		return Scheme{}, err
	}
	err = u.Record(ctx, entry.Entry{Kind: KindSchemeDefined, Target: schemeTarget(id), Facts: map[string]any{"key": in.Key, "unique": in.Unique}})
	return schemeOf(row), err
}

func nonNilText(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// checkPattern holds a pattern to the grammar the engine takes: a regular expression that matches a whole value.
func checkPattern(p string) error {
	if p == "" {
		return nil
	}
	if len(p) > patternBound {
		return refuse(ErrInvalid, "the pattern has at most %d bytes", patternBound)
	}
	if _, err := regexp.Compile(wholeValue(p)); err != nil {
		return refuse(ErrInvalid, "the pattern is not a regular expression")
	}
	return nil
}

// wholeValue makes a pattern match a whole value and not a part of it.
func wholeValue(p string) string { return "^(?:" + p + ")$" }

func checkSchemeLevels(levels, required []string) error {
	if len(levels) == 0 {
		return refuse(ErrInvalid, "name the levels whose records may carry the identifier")
	}
	for _, l := range levels {
		if !slices.Contains(recordLevels(), l) {
			return refuse(ErrInvalid, "the levels are product and project")
		}
	}
	for _, l := range required {
		if !slices.Contains(levels, l) {
			return refuse(ErrInvalid, "a level that must carry the identifier is one that may")
		}
	}
	return nil
}

// ListSchemes reads a page of the schemes in the order of their keys, after the key given. State is empty for every scheme, "active"
// or "retired" for those.
func (*Records) ListSchemes(ctx context.Context, u *work.Unit, state, after string, size int32) ([]Scheme, error) {
	if state != "" && state != "active" && state != "retired" {
		return nil, refuse(ErrInvalid, "the state is active or retired")
	}
	rows, err := inventorydb.New(u.Tx()).ListSchemes(ctx, inventorydb.ListSchemesParams{OrgID: u.Organization(), After: after, State: state, PageSize: size})
	return mapRows(rows, schemeOf), err
}

// Scheme finds a scheme of the unit's Organization by its key.
func (*Records) Scheme(ctx context.Context, u *work.Unit, key string) (Scheme, error) {
	row, err := inventorydb.New(u.Tx()).GetSchemeByKey(ctx, inventorydb.GetSchemeByKeyParams{OrgID: u.Organization(), Key: key})
	if err != nil {
		return Scheme{}, notFound(err)
	}
	return schemeOf(row), nil
}

// RetireScheme retires a scheme at the version that was read: the identifiers it holds stay, and no new value is given. A scheme
// that is retired already stays so and nothing is recorded.
func (*Records) RetireScheme(ctx context.Context, u *work.Unit, key string, version int64) (Scheme, error) {
	q, org := inventorydb.New(u.Tx()), u.Organization()
	cur, err := q.LockSchemeByKey(ctx, inventorydb.LockSchemeByKeyParams{OrgID: org, Key: key})
	if err != nil {
		return Scheme{}, notFound(err)
	}
	if cur.Version != version {
		return Scheme{}, ErrVersion
	}
	if cur.RetiredAt != nil {
		return schemeOf(cur), nil
	}
	row, err := q.RetireScheme(ctx, inventorydb.RetireSchemeParams{OrgID: org, ID: cur.ID, Version: version})
	if err != nil {
		return Scheme{}, notFoundAsVersion(err)
	}
	return schemeOf(row), u.Record(ctx, entry.Entry{Kind: KindSchemeRetired, Target: schemeTarget(cur.ID), Facts: map[string]any{"key": key}})
}

// identifiersOf reads the identifiers of the records named, by record.
func identifiersOf(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, level string, ids []uuid.UUID) (map[uuid.UUID][]Identifier, error) {
	rows, err := q.IdentifiersOf(ctx, inventorydb.IdentifiersOfParams{OrgID: org, Level: level, Ids: ids})
	return bySubject(rows, identifierSubject, identifierRow), err
}

func identifierSubject(r inventorydb.IdentifiersOfRow) uuid.UUID { return r.SubjectID }

func identifierRow(r inventorydb.IdentifiersOfRow) Identifier {
	return Identifier{Scheme: r.Scheme, Value: r.Value}
}

// setIdentifiers makes the identifiers of a record the ones given, held to the schemes: each scheme is known and in use, takes the
// level, matches its pattern and, where it asks, is held by one record only. A pair that is there already stays, even of a retired
// scheme. A scheme that records of the level must carry keeps at least one value; for a new record every such scheme is given one. It
// says whether anything changed.
func (r *Records) setIdentifiers(ctx context.Context, u *work.Unit, level string, subject uuid.UUID, path string, want []Identifier, isNew bool) (bool, error) {
	most, err := r.settings.Int(ctx, u, SettingMaxIdentifiers)
	if err != nil {
		return false, err
	}
	if int64(len(want)) > most {
		return false, refuse(ErrInvalid, "a record has at most %d identifiers", most)
	}
	q, org := inventorydb.New(u.Tx()), u.Organization()
	have, err := identifiersOf(ctx, q, org, level, []uuid.UUID{subject})
	if err != nil {
		return false, err
	}
	cur := have[subject]
	schemes, err := schemesNamed(ctx, q, org, want, cur)
	if err != nil {
		return false, err
	}
	add, drop := difference(want, cur), difference(cur, want)
	for _, id := range add {
		if err = checkIdentifier(schemes[id.Scheme], level, id); err != nil {
			return false, err
		}
	}
	for _, id := range drop {
		if _, err = q.DeleteIdentifier(ctx, inventorydb.DeleteIdentifierParams{OrgID: org, SubjectID: subject, SchemeID: schemes[id.Scheme].ID, Value: id.Value}); err != nil {
			return false, err
		}
	}
	for _, id := range add {
		if err = insertIdentifier(ctx, q, org, level, subject, path, schemes[id.Scheme], id); err != nil {
			return false, err
		}
	}
	if err = r.requireIdentifiers(ctx, q, org, level, want, drop, isNew); err != nil {
		return false, err
	}
	return len(add)+len(drop) > 0, nil
}

// difference are the pairs of a that are not in b.
func difference(a, b []Identifier) []Identifier {
	var out []Identifier
	for _, x := range a {
		if !slices.Contains(b, x) && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// schemesNamed reads the schemes the two lists name, by key; a key that is no scheme of the Organization is refused.
func schemesNamed(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, lists ...[]Identifier) (map[string]inventorydb.InventoryIdentifierScheme, error) {
	out := map[string]inventorydb.InventoryIdentifierScheme{}
	for _, list := range lists {
		for _, id := range list {
			if _, ok := out[id.Scheme]; ok {
				continue
			}
			row, err := q.GetSchemeByKey(ctx, inventorydb.GetSchemeByKeyParams{OrgID: org, Key: id.Scheme})
			if tenancy.IsNoRows(err) {
				return nil, refuse(ErrInvalid, "there is no identifier scheme %q", id.Scheme)
			}
			if err != nil {
				return nil, err
			}
			out[id.Scheme] = row
		}
	}
	return out, nil
}

// checkIdentifier holds a value that is being added to what its scheme says.
func checkIdentifier(s inventorydb.InventoryIdentifierScheme, level string, id Identifier) error {
	switch {
	case s.RetiredAt != nil:
		return refuse(ErrInvalid, "the identifier scheme %q is retired and takes no new value", s.Key)
	case !slices.Contains(s.Levels, level):
		return refuse(ErrInvalid, "the identifier scheme %q is not for records of this level", s.Key)
	case id.Value == "" || id.Value != strings.TrimSpace(id.Value):
		return refuse(ErrInvalid, "an identifier is not empty and has no space at either end")
	}
	if err := checkLength("identifier", id.Value, identifierBound); err != nil {
		return err
	}
	if s.Pattern != nil {
		re, err := regexp.Compile(wholeValue(*s.Pattern))
		if err != nil || !re.MatchString(id.Value) {
			return refuse(ErrInvalid, "the value is not one the scheme %q takes", s.Key)
		}
	}
	return nil
}

func insertIdentifier(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, level string, subject uuid.UUID, path string, s inventorydb.InventoryIdentifierScheme, id Identifier) error {
	row, err := uuid.NewV7()
	if err != nil {
		return err
	}
	err = q.InsertIdentifier(ctx, inventorydb.InsertIdentifierParams{OrgID: org, ID: row, Level: level, SubjectID: subject, SchemeID: s.ID, Path: []byte(path), Value: id.Value, IsUnique: s.IsUnique})
	if tenancy.IsDuplicate(err) {
		return refuse(ErrTaken, "another record already has that value in %q", s.Key)
	}
	return err
}

// requireIdentifiers refuses a record that would lack a value of a scheme its level must carry: every such scheme for a new record,
// and each one a value was taken off of for a record that was there.
func (*Records) requireIdentifiers(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, level string, want, drop []Identifier, isNew bool) error {
	rows, err := q.RequiredSchemes(ctx, inventorydb.RequiredSchemesParams{OrgID: org, Level: level})
	if err != nil {
		return err
	}
	for _, s := range rows {
		touched := isNew || slices.ContainsFunc(drop, func(id Identifier) bool { return id.Scheme == s.Key })
		if touched && !slices.ContainsFunc(want, func(id Identifier) bool { return id.Scheme == s.Key }) {
			return refuse(ErrInvalid, "a record of this level must have an identifier of the scheme %q", s.Key)
		}
	}
	return nil
}
