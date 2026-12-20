package inventory

import (
	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The kinds of entry the module records, and the kind of target of each.
const (
	KindProductCreated    entry.Kind = "inventory.product_created"
	KindProductChanged    entry.Kind = "inventory.product_changed"
	KindProductArchived   entry.Kind = "inventory.product_archived"
	KindProductUnarchived entry.Kind = "inventory.product_unarchived"
	KindProjectUpdated    entry.Kind = "inventory.project_updated"
	KindProjectStarred    entry.Kind = "inventory.project_starred"
	KindProjectUnstarred  entry.Kind = "inventory.project_unstarred"
	TargetProduct                    = "inventory.product"
	TargetProject                    = "inventory.project"
)

// The settings of the module.
const (
	// SettingMaxProducts is how many Products an Organization may hold, archived ones included.
	SettingMaxProducts = "max_products"
	// SettingMaxStars is how many Projects one member may star.
	SettingMaxStars = "max_stars_per_person"
	// SettingMatchLimit is the most Projects a filter or a search of the list may select before the list is cut to a page.
	SettingMatchLimit = "max_list_matches"
	// SettingMaxTags is how many tags a Project may have.
	SettingMaxTags = "max_tags_per_project"
	// SettingMaxLinks is how many links a Project may have.
	SettingMaxLinks = "max_links_per_project"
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
		{Kind: KindProductChanged, Explain: "Fields of a Product were changed; the entry names the fields, never their values.", Fields: []entry.Field{str("fields", factsBound)}},
		{Kind: KindProductArchived, Explain: "A Product was archived: it keeps its record and its Projects, and takes no more."},
		{Kind: KindProductUnarchived, Explain: "A Product was taken out of the archive."},
		{Kind: KindProjectUpdated, Explain: "Facts of a Project were changed; the entry names the fields, never their values.", Fields: []entry.Field{str("fields", factsBound)}},
		{Kind: KindProjectStarred, Explain: "A member starred a Project."},
		{Kind: KindProjectUnstarred, Explain: "A member took a star off a Project."},
	}
}

// Records is the module's work, held to the module's settings and to the kernel's register of Projects.
type Records struct {
	settings *module.Settings
	places   *projects.Units
}

// New makes the module's work with its settings and the register of Projects, which the module's Start has from the kernel.
func New(s *module.Settings, places *projects.Units) *Records {
	return &Records{settings: s, places: places}
}

func productTarget(id uuid.UUID) entry.Ref { return entry.Ref{Kind: TargetProduct, ID: id} }
func projectTarget(id uuid.UUID) entry.Ref { return entry.Ref{Kind: TargetProject, ID: id} }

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
