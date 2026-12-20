package inventory

import (
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The kinds of entry the module records, and the kind of target of each.
const (
	KindProductCreated        entry.Kind = "inventory.product_created"
	KindProductChanged        entry.Kind = "inventory.product_changed"
	KindProductArchived       entry.Kind = "inventory.product_archived"
	KindProductUnarchived     entry.Kind = "inventory.product_unarchived"
	KindProjectUpdated        entry.Kind = "inventory.project_updated"
	KindProductWordsRewritten entry.Kind = "inventory.product_words_rewritten"
	KindProductWordsRequeued  entry.Kind = "inventory.product_words_requeued"
	KindOwnerCleared          entry.Kind = "inventory.owner_cleared"
	KindOwnerTaken            entry.Kind = "inventory.owner_taken"
	KindSchemeDefined                    = "inventory.scheme_defined"
	KindSchemeRetired                    = "inventory.scheme_retired"
	KindFieldDefined                     = "inventory.field_defined"
	KindFieldRetired                     = "inventory.field_retired"
	KindLevelNamesChanged                = "inventory.level_names_changed"
	TargetProduct                        = "inventory.product"
	TargetProject                        = "inventory.project"
	TargetScheme                         = "inventory.scheme"
	TargetField                          = "inventory.field"
	TargetLevels                         = "inventory.levels"
)

// The settings of the module.
const (
	// SettingMaxProducts is how many Products an Organization may hold, archived ones included.
	SettingMaxProducts = "max_products"
	// SettingMaxStars is how many Projects one member may star.
	SettingMaxStars = "max_stars_per_person"
	// SettingMaxTags is how many tags a Project may have.
	SettingMaxTags = "max_tags_per_project"
	// SettingMaxLinks is how many links a Project may have.
	SettingMaxLinks = "max_links_per_project"
	// SettingMaxSchemes is how many identifier schemes an Organization may define, retired ones included.
	SettingMaxSchemes = "max_identifier_schemes"
	// SettingMaxIdentifiers is how many identifiers one Product or Project may carry.
	SettingMaxIdentifiers = "max_identifiers_per_record"
	// SettingMaxFields is how many custom fields an Organization may define, retired ones included.
	SettingMaxFields = "max_custom_fields"
	// SettingMaxScan is how many entries of an index one call of a list of Projects looks at, whatever they match.
	SettingMaxScan = "max_entries_scanned_per_list"
)

// The sources of a fact.
const (
	// SourceManual marks what a person wrote.
	SourceManual = "manual"
	// SourceDefault marks what the platform filled in on its own.
	SourceDefault = "default"
)

// DefaultProjectTitle is how the default Project is shown: the place where what nothing has a Project for is kept.
const DefaultProjectTitle = "No project yet"

func kinds() []entry.Spec {
	str := func(name string, most int) entry.Field {
		return entry.Field{Name: name, Type: entry.FieldString, Max: most}
	}
	return []entry.Spec{
		{Kind: KindProductCreated, Explain: "A Product was made.", Fields: []entry.Field{str("name", nameBound), str("slug", slugBound)}},
		{Kind: KindProductChanged, Explain: "Fields of a Product were changed; the entry names the fields and the keys of its custom fields, never their values.", Fields: []entry.Field{str("fields", factsBound), str("keys", keysBound)}},
		{Kind: KindProductArchived, Explain: "A Product was archived: it keeps its record and its Projects, and takes no more."},
		{Kind: KindProductUnarchived, Explain: "A Product was taken out of the archive."},
		{Kind: KindProjectUpdated, Explain: "Facts of a Project were changed; the entry names the fields and the keys of its custom fields, never their values.", Fields: []entry.Field{str("fields", factsBound), str("keys", keysBound)}},
		{Kind: KindProductWordsRewritten, Explain: "A batch of the Projects of a renamed Product had the words of its name rewritten; the entry says how many and whether it was the last.", Fields: []entry.Field{{Name: "projects", Type: entry.FieldInt}, {Name: "done", Type: entry.FieldBool}}},
		{Kind: KindProductWordsRequeued, Explain: "The sweep found the job that rewrites the words of a renamed Product stopped, with no progress for a quarter of an hour, and queued it again from the first Project."},
		{Kind: KindOwnerCleared, Explain: "A holder of the permission to configure the inventory emptied the owner of a Product or a Project whose owner had left; the entry names the level, the reason and the owner there was.", Fields: []entry.Field{str("level", 20), str("reason", ownerReasonBound), str("previous", 36)}},
		{Kind: KindOwnerTaken, Explain: "A holder of the permission to configure the inventory took the ownership of a Product or a Project; the entry names the level, the reason and the owner there was.", Fields: []entry.Field{str("level", 20), str("reason", ownerReasonBound), str("previous", 36)}},
		{Kind: KindSchemeDefined, Explain: "An identifier scheme was defined.", Fields: []entry.Field{str("key", 40), {Name: "unique", Type: entry.FieldBool}}},
		{Kind: KindSchemeRetired, Explain: "An identifier scheme was retired: its identifiers stay and no new value is given.", Fields: []entry.Field{str("key", 40)}},
		{Kind: KindFieldDefined, Explain: "A custom field was defined.", Fields: []entry.Field{str("level", 20), str("key", 40), str("type", 20)}},
		{Kind: KindFieldRetired, Explain: "A custom field was retired: its values stay and no new value is given.", Fields: []entry.Field{str("level", 20), str("key", 40)}},
		{Kind: KindLevelNamesChanged, Explain: "The names an Organization gives its levels were changed; the entry names the levels, never the words.", Fields: []entry.Field{str("levels", 100)}},
	}
}

// Records is the module's work, held to the module's settings and to the kernel's register of Projects.
type Records struct {
	settings *module.Settings
	places   *projects.Units
	jobs     enqueuer
	// stale is how long the words job of a Product may make no progress before the sweep queues it again.
	stale time.Duration
}

// New makes the module's work with its settings and the register of Projects, which the module's Start has from the kernel.
func New(s *module.Settings, places *projects.Units) *Records {
	return &Records{settings: s, places: places, stale: wordsStale}
}

func productTarget(id uuid.UUID) entry.Ref { return entry.Ref{Kind: TargetProduct, ID: id} }
func projectTarget(id uuid.UUID) entry.Ref { return entry.Ref{Kind: TargetProject, ID: id} }
func schemeTarget(id uuid.UUID) entry.Ref  { return entry.Ref{Kind: TargetScheme, ID: id} }
func fieldTarget(id uuid.UUID) entry.Ref   { return entry.Ref{Kind: TargetField, ID: id} }
func levelTarget(org uuid.UUID) entry.Ref  { return entry.Ref{Kind: TargetLevels, ID: org} }

// person is the member who acts, or ErrPerson when the actor is not a person.
func person(u *work.Unit) (uuid.UUID, error) {
	a := u.Actor()
	if a.Kind != entry.ActorPerson || a.Ref == uuid.Nil {
		return uuid.Nil, ErrPerson
	}
	return a.Ref, nil
}

func ref(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func idOf(p *uuid.UUID) uuid.UUID {
	if p == nil {
		return uuid.Nil
	}
	return *p
}
