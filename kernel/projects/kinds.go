package projects

import "github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"

// part is the name the part declares its kinds of entry under.
const part = "projects"

// The kinds of entry of the part.
const (
	KindProjectCreated    entry.Kind = "projects.project.created"
	KindProjectRenamed    entry.Kind = "projects.project.renamed"
	KindProjectMoved      entry.Kind = "projects.project.moved"
	KindProjectArchived   entry.Kind = "projects.project.archived"
	KindProjectRestored   entry.Kind = "projects.project.restored"
	KindProjectDeleted    entry.Kind = "projects.project.deleted"
	KindSettingsChanged   entry.Kind = "projects.settings.changed"
	KindResourcePlaced    entry.Kind = "projects.resource.placed"
	KindResourceMoved     entry.Kind = "projects.resource.moved"
	KindResourceRemoved   entry.Kind = "projects.resource.removed"
	KindVisibilityChanged entry.Kind = "projects.resource.visibility_changed"
	// KindPublicCarried is the upgrade turning public resources on for an Organization that had public repositories already.
	KindPublicCarried    entry.Kind = "projects.settings.public_carried"
	KindGraphBackfilled  entry.Kind = "projects.graph.backfilled"
	KindHooksCaughtUp    entry.Kind = "projects.hooks.caught_up"
	KindVariableSet      entry.Kind = "projects.variable.set"
	KindVariableDeleted  entry.Kind = "projects.variable.deleted"
	KindVariableLocked   entry.Kind = "projects.variable.locked"
	KindVariableUnlocked entry.Kind = "projects.variable.unlocked"
)

// fields are the facts the part's entries may carry.
func fields() []entry.Field {
	return []entry.Field{
		{Name: "name", Type: entry.FieldString, Max: 63},
		{Name: "from_name", Type: entry.FieldString, Max: 63},
		{Name: "parent_id", Type: entry.FieldUUID},
		{Name: "from_parent_id", Type: entry.FieldUUID},
		{Name: "is_default", Type: entry.FieldBool},
		{Name: "is_recursive", Type: entry.FieldBool},
		{Name: "root_id", Type: entry.FieldUUID},
		{Name: "moved_below", Type: entry.FieldInt},
		{Name: "aliases_dropped", Type: entry.FieldInt},
		{Name: "max_depth", Type: entry.FieldInt},
		{Name: "from_max_depth", Type: entry.FieldInt},
		{Name: "allow_public", Type: entry.FieldBool},
		{Name: "project_id", Type: entry.FieldUUID},
		{Name: "from_project_id", Type: entry.FieldUUID},
		{Name: "visibility", Type: entry.FieldString, Max: 16},
		{Name: "from_visibility", Type: entry.FieldString, Max: 16},
	}
}

// Kinds are the declarations of the part's kinds of entry.
func Kinds() []entry.Spec {
	explain := []struct {
		kind entry.Kind
		text string
	}{
		{KindProjectCreated, "A Project was made: a folder of the Organization, at the top or below another."},
		{KindProjectRenamed, "A Project was given another name; its old path still leads to it until another Project takes that path."},
		{KindProjectMoved, "A Project was moved below another, or to the top, with everything below it; its old path still leads to it."},
		{KindProjectArchived, "A Project was archived: it and everything below it are frozen and can be read, not changed."},
		{KindProjectRestored, "An archived Project was made active again."},
		{KindProjectDeleted, "An empty Project was deleted, alone or with the empty Projects below it."},
		{KindSettingsChanged, "The Organization changed how deep its Projects may nest or whether its resources may be public."},
		{KindResourcePlaced, "A module placed one of its resources in a Project."},
		{KindResourceMoved, "A resource was moved to another Project."},
		{KindResourceRemoved, "A module removed one of its resources from the register."},
		{KindVisibilityChanged, "Who may read a resource beyond its grants was changed."},
		{KindPublicCarried, "The upgrade allowed public resources for an Organization that had public repositories already."},
		{KindGraphBackfilled, "A page of the Projects that were there before the software graph, or changed while an older build served, was written into it, or the nodes of Projects deleted meanwhile were ended."},
		{KindHooksCaughtUp, "A module whose hooks on Projects are new to the server was told of a page of the Projects that were already there, or made while it was being told."},
		{KindVariableSet, "A variable of the Organization or of a Project was given a value: the earlier ones are in its history."},
		{KindVariableDeleted, "A variable was deleted at one level and environment."},
		{KindVariableLocked, "A variable of the Organization was locked: no Project replaces it and no run is given another value."},
		{KindVariableUnlocked, "A variable of the Organization was unlocked."},
	}
	out := make([]entry.Spec, 0, len(explain))
	for _, e := range explain {
		fs := fields()
		switch e.kind {
		case KindGraphBackfilled:
			fs = []entry.Field{{Name: "projects", Type: entry.FieldInt}, {Name: "removed", Type: entry.FieldInt}}
		case KindPublicCarried:
			fs = []entry.Field{{Name: "public_resources", Type: entry.FieldInt}}
		case KindHooksCaughtUp:
			fs = []entry.Field{{Name: "module", Type: entry.FieldString, Max: 40}, {Name: "projects", Type: entry.FieldInt}}
		case KindVariableSet, KindVariableDeleted, KindVariableLocked, KindVariableUnlocked:
			fs = []entry.Field{{Name: "name", Type: entry.FieldString, Max: 64}, {Name: "environment", Type: entry.FieldString, Max: 63},
				{Name: "version", Type: entry.FieldInt}, {Name: "project_id", Type: entry.FieldUUID}}
		}
		out = append(out, entry.Spec{Kind: e.kind, Explain: e.text, Fields: fs})
	}
	return out
}

// DeclareKinds declares the part's kinds of entry in the registry.
func DeclareKinds(r *entry.Registry) error { return r.Declare(part, Kinds()...) }
