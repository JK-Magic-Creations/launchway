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

// The types of a custom field.
const (
	TypeText   = "text"
	TypeChoice = "choice"
	TypeNumber = "number"
	TypeDate   = "date"
	TypePerson = "person"
	TypeGroup  = "group"
	TypeYesNo  = "yes_no"
	TypeLink   = "link"
)

// The ways a custom field is edited: by anyone who may manage the inventory, or by the owner of the record only.
const (
	EditManager = "manager"
	EditOwner   = "owner"
)

// FieldDef is a custom field an Organization defines for the records of a level.
type FieldDef struct {
	ID         uuid.UUID
	Level      string
	Key        string
	Label      string
	Type       string
	Choices    []string
	Required   bool
	EditableBy string
	Retired    bool
	Version    int64
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// NewField is what a custom field is defined with. An empty EditableBy is EditManager.
type NewField struct {
	Level      string
	Key        string
	Label      string
	Type       string
	Choices    []string
	Required   bool
	EditableBy string
}

func fieldOf(r inventorydb.InventoryFieldDefinition) FieldDef {
	return FieldDef{ID: r.ID, Level: r.Level, Key: r.Key, Label: r.Label, Type: r.Type, Choices: r.Choices, Required: r.IsRequired, EditableBy: r.EditableBy,
		Retired: r.RetiredAt != nil, Version: r.Version, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}
}

func checkFieldDef(in NewField) error {
	switch {
	case !slices.Contains(recordLevels(), in.Level):
		return refuse(ErrInvalid, "the levels are product and project")
	case !keyPattern.MatchString(in.Key):
		return refuse(ErrInvalid, "the key is lower-case letters, digits and underscores, starting with a letter, at most 40")
	case !slices.Contains([]string{TypeText, TypeChoice, TypeNumber, TypeDate, TypePerson, TypeGroup, TypeYesNo, TypeLink}, in.Type):
		return refuse(ErrInvalid, "the type is text, choice, number, date, person, group, yes_no or link")
	case in.EditableBy != EditManager && in.EditableBy != EditOwner:
		return refuse(ErrInvalid, "the field is edited by the manager or by the owner")
	case (in.Type == TypeChoice) != (len(in.Choices) > 0):
		return refuse(ErrInvalid, "a choice field names its choices and no other field does")
	case len(in.Choices) > choiceCount:
		return refuse(ErrInvalid, "a choice field has at most %d choices", choiceCount)
	}
	if err := checkName("label", in.Label); err != nil {
		return err
	}
	for i, c := range in.Choices {
		if c == "" || c != strings.TrimSpace(c) || slices.Contains(in.Choices[:i], c) {
			return refuse(ErrInvalid, "each choice is not empty, has no space at either end and is named once")
		}
		if err := checkLength("choice", c, choiceBound); err != nil {
			return err
		}
	}
	return nil
}

// DefineField defines a custom field of the unit's Organization and records it.
func (r *Records) DefineField(ctx context.Context, u *work.Unit, in NewField) (FieldDef, error) {
	if in.EditableBy == "" {
		in.EditableBy = EditManager
	}
	if err := checkFieldDef(in); err != nil {
		return FieldDef{}, err
	}
	most, err := r.settings.Int(ctx, u, SettingMaxFields)
	if err != nil {
		return FieldDef{}, err
	}
	q, org := inventorydb.New(u.Tx()), u.Organization()
	held, err := q.CountFieldDefinitions(ctx, inventorydb.CountFieldDefinitionsParams{OrgID: org, Bound: bound32(most)})
	if err != nil {
		return FieldDef{}, err
	}
	if held >= most {
		return FieldDef{}, refuse(ErrLimit, "this Organization holds its limit of %d custom fields", most)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return FieldDef{}, err
	}
	row, err := q.InsertFieldDefinition(ctx, inventorydb.InsertFieldDefinitionParams{OrgID: org, ID: id, Level: in.Level, Key: in.Key, Label: in.Label, Type: in.Type,
		Choices: nonNilText(in.Choices), IsRequired: in.Required, EditableBy: in.EditableBy})
	if tenancy.IsDuplicate(err) {
		return FieldDef{}, refuse(ErrTaken, "another custom field of this level has the key %q", in.Key)
	}
	if err != nil {
		return FieldDef{}, err
	}
	err = u.Record(ctx, entry.Entry{Kind: KindFieldDefined, Target: fieldTarget(id), Facts: map[string]any{"level": in.Level, "key": in.Key, "type": in.Type}})
	return fieldOf(row), err
}

// ListFields reads a page of the custom fields in the order of their level and key, after the position given. Level is empty for
// every level, state is empty for every field, "active" or "retired" for those.
func (*Records) ListFields(ctx context.Context, u *work.Unit, level, state, afterLevel, afterKey string, size int32) ([]FieldDef, error) {
	if state != "" && state != "active" && state != "retired" {
		return nil, refuse(ErrInvalid, "the state is active or retired")
	}
	rows, err := inventorydb.New(u.Tx()).ListFieldDefinitions(ctx, inventorydb.ListFieldDefinitionsParams{OrgID: u.Organization(), AfterLevel: afterLevel, AfterKey: afterKey,
		Level: level, State: state, PageSize: size})
	return mapRows(rows, fieldOf), err
}

// Field finds a custom field of the unit's Organization by its level and key.
func (*Records) Field(ctx context.Context, u *work.Unit, level, key string) (FieldDef, error) {
	row, err := inventorydb.New(u.Tx()).GetFieldDefinition(ctx, inventorydb.GetFieldDefinitionParams{OrgID: u.Organization(), Level: level, Key: key})
	if err != nil {
		return FieldDef{}, notFound(err)
	}
	return fieldOf(row), nil
}

// RetireField retires a custom field at the version that was read: the values stay, and no new value is given. A field that is
// retired already stays so and nothing is recorded.
func (*Records) RetireField(ctx context.Context, u *work.Unit, level, key string, version int64) (FieldDef, error) {
	q, org := inventorydb.New(u.Tx()), u.Organization()
	cur, err := q.LockFieldDefinition(ctx, inventorydb.LockFieldDefinitionParams{OrgID: org, Level: level, Key: key})
	if err != nil {
		return FieldDef{}, notFound(err)
	}
	if cur.Version != version {
		return FieldDef{}, ErrVersion
	}
	if cur.RetiredAt != nil {
		return fieldOf(cur), nil
	}
	row, err := q.RetireFieldDefinition(ctx, inventorydb.RetireFieldDefinitionParams{OrgID: org, ID: cur.ID, Version: version})
	if err != nil {
		return FieldDef{}, notFoundAsVersion(err)
	}
	return fieldOf(row), u.Record(ctx, entry.Entry{Kind: KindFieldRetired, Target: fieldTarget(cur.ID), Facts: map[string]any{"level": level, "key": key}})
}

// FieldValue is the value of a custom field on a record: the key of the field and the value as text. A number is written as digits, a
// yes or no as true or false, a date as year-month-day and a person as the id of a member; an empty value takes the value off.
type FieldValue struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// canonical is the value a text stands for in a field of the definition's type, as the canonical text the table keeps.
func canonical(d FieldDef, s string) (string, error) {
	switch d.Type {
	case TypeYesNo:
		if s != "true" && s != "false" {
			return "", refuse(ErrInvalid, "the field %q takes true or false", d.Key)
		}
		return s, nil
	case TypeNumber:
		return canonicalNumber(d, s)
	}
	return canonicalText(d, s)
}

// numberPattern is a decimal a double holds exactly: at most fifteen digits in all, with no exponent.
var numberPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]{0,14})(\.[0-9]{1,14})?$`)

// canonicalNumber is a number as the decimal text it was written in, with no zeros at the end of its fraction. A number of more than
// fifteen digits, or in a form of an exponent, is refused: a double could not hold it as it is written.
func canonicalNumber(d FieldDef, s string) (string, error) {
	if !numberPattern.MatchString(s) || len(strings.NewReplacer("-", "", ".", "").Replace(s)) > 15 {
		return "", refuse(ErrInvalid, "the field %q takes a number of at most fifteen digits, such as 12.5", d.Key)
	}
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "-0" || s == "" {
		return "0", nil
	}
	return s, nil
}

// canonicalText holds a text to the field's type.
func canonicalText(d FieldDef, s string) (string, error) {
	if s == "" || s != strings.TrimSpace(s) {
		return "", refuse(ErrInvalid, "the value of %q is not empty and has no space at either end", d.Key)
	}
	var err error
	switch d.Type {
	case TypeChoice:
		if !slices.Contains(d.Choices, s) {
			return "", refuse(ErrInvalid, "the value of %q is one of its choices", d.Key)
		}
	case TypeDate:
		if _, perr := time.Parse(time.DateOnly, s); perr != nil {
			return "", refuse(ErrInvalid, "the value of %q is a date, year-month-day", d.Key)
		}
	case TypePerson, TypeGroup:
		// SEAM: when the kernel gives a lookup of the members and the groups of an Organization (Manifest.Lookups), check the value
		// against it here and keep it; until then an id that cannot be checked is not kept.
		return "", refuse(ErrNotAvailable, "a field of the type %s cannot take a value yet: the members and groups of the Organization cannot be looked up", d.Type)
	case TypeLink:
		err = checkURL("link", s)
	default:
		err = checkLength("text", s, fieldTextBound)
	}
	return s, err
}

// fieldsOf reads the custom values of the records named, by record, in the order of their keys.
func fieldsOf(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, level string, ids []uuid.UUID) (map[uuid.UUID][]FieldValue, error) {
	rows, err := q.FieldValuesOf(ctx, inventorydb.FieldValuesOfParams{OrgID: org, Level: level, Ids: ids})
	return bySubject(rows, valueSubject, valueRow), err
}

func valueSubject(r inventorydb.FieldValuesOfRow) uuid.UUID { return r.SubjectID }

func valueRow(r inventorydb.FieldValuesOfRow) FieldValue {
	return FieldValue{Key: r.Key, Value: r.Value}
}

// setFields makes the changes to the custom values of a record: a key with a value sets it, a key with an empty value clears it. Each field is
// defined for the level and in use, the value fits its type, a field only its owner may edit is changed only by the owner, and a
// required field keeps a value; for a new record every required field is given one. It returns the keys that changed.
func (*Records) setFields(ctx context.Context, u *work.Unit, level string, subject uuid.UUID, path string, owner uuid.UUID, list []FieldValue, isNew bool) ([]string, error) {
	q, org := inventorydb.New(u.Tx()), u.Organization()
	rows, err := q.FieldDefinitionsOf(ctx, inventorydb.FieldDefinitionsOfParams{OrgID: org, Level: level})
	if err != nil {
		return nil, err
	}
	defs := map[string]FieldDef{}
	for _, row := range rows {
		defs[row.Key] = fieldOf(row)
	}
	have, err := fieldValuesNow(ctx, q, org, level, subject)
	if err != nil {
		return nil, err
	}
	set := make(map[string]string, len(list))
	for _, fv := range list {
		if _, twice := set[fv.Key]; twice {
			return nil, refuse(ErrInvalid, "the field %q is given twice", fv.Key)
		}
		set[fv.Key] = fv.Value
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var changed []string
	for _, k := range keys {
		did, derr := setField(ctx, u, q, level, subject, path, owner, defs[k], k, set[k], have[k])
		if derr != nil {
			return nil, derr
		}
		if did {
			changed = append(changed, k)
		}
	}
	if isNew {
		for _, d := range defs {
			if _, given := set[d.Key]; d.Required && !d.Retired && !given {
				return nil, refuse(ErrInvalid, "the field %q must have a value", d.Key)
			}
		}
	}
	return changed, nil
}

// setField checks one change against its definition, who makes it and who owns the record, and makes it.
func setField(ctx context.Context, u *work.Unit, q *inventorydb.Queries, level string, subject uuid.UUID, path string, owner uuid.UUID, d FieldDef, key, value, had string) (bool, error) {
	if d.ID == uuid.Nil || d.Retired {
		return false, refuse(ErrInvalid, "there is no custom field %q in use for this level", key)
	}
	if d.EditableBy == EditOwner && !actorIs(u, owner) {
		return false, refuse(ErrNotYours, "the field %q is changed by the owner of the record only", key)
	}
	return writeField(ctx, q, u.Organization(), level, subject, path, d, value, had)
}

// writeField sets or clears one value, and says whether it changed.
func writeField(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, level string, subject uuid.UUID, path string, d FieldDef, value, had string) (bool, error) {
	if value == "" {
		if d.Required {
			return false, refuse(ErrInvalid, "the field %q is required and keeps a value", d.Key)
		}
		n, err := q.ClearFieldValue(ctx, inventorydb.ClearFieldValueParams{OrgID: org, SubjectID: subject, DefinitionID: d.ID})
		return n > 0, err
	}
	v, err := canonical(d, value)
	if err != nil || v == had {
		return false, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return false, err
	}
	n, err := q.SetFieldValue(ctx, inventorydb.SetFieldValueParams{OrgID: org, ID: id, DefinitionID: d.ID, Level: level, SubjectID: subject, Path: []byte(path), Value: v})
	return n > 0, err
}

// fieldValuesNow are the canonical values a record holds, by key.
func fieldValuesNow(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, level string, subject uuid.UUID) (map[string]string, error) {
	rows, err := q.FieldValuesOf(ctx, inventorydb.FieldValuesOfParams{OrgID: org, Level: level, Ids: []uuid.UUID{subject}})
	out := map[string]string{}
	for _, row := range rows {
		out[row.Key] = row.Value
	}
	return out, err
}

// actorIs says whether the actor of the unit is the member given.
func actorIs(u *work.Unit, member uuid.UUID) bool {
	a := u.Actor()
	return member != uuid.Nil && a.Kind == entry.ActorPerson && a.Ref == member
}

// joinKeys is the keys that changed as one text for the entry, held to what an entry takes.
func joinKeys(keys []string) string {
	s := strings.Join(keys, ",")
	if len(s) > keysBound {
		return s[:keysBound-3] + "..."
	}
	return s
}
