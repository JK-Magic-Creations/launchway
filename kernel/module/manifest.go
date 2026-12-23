package module

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Module is a part of the product: it declares what it brings (Manifest) and binds the handlers of it when the server starts
// (Start).
type Module interface {
	// Manifest says what the module brings. It is plain data, read before the module starts, and the same on every call.
	Manifest() Manifest
	// Start binds the module's handlers through the kit: one for every operation of its contract, every kind of job and every
	// health check it declares, and nothing else. It does no work for an Organization, and returns within StartBudget.
	Start(ctx context.Context, kit *Kit) error
}

// Manifest is what a module declares. Every name it declares starts with the module's name: a kind of entry or job with the name
// and a dot ("notes.added"), a kind of stored object with the name and a dash ("notes-attachment"), a table of bookkeeping is
// one of the module's own schema, which has the module's name.
type Manifest struct {
	// Name is the module's name: lower-case letters and digits, starting with a letter, 2 to 31 of them. It is the name of its
	// migration source and of the one database schema it owns, and the prefix of every kind it declares. The names of the
	// kernel's own parts are reserved.
	Name string
	// Explain is one sentence that says what the module is for.
	Explain string
	// Needs names the modules this one needs: they start before it and are erased after it. The needs of all modules form no
	// cycle. A module still never imports another (the import rules refuse it); it needs what another declares, such as a kind
	// of job it enqueues on the other's behalf through its contract.
	Needs []string
	// Migrations are the module's tables. Nil when it has none.
	Migrations *Migrations
	// Contract is the module's part of the API contract (OpenAPI, YAML). Its operations must each get a handler bound by this
	// module. Empty when it has none.
	Contract []byte
	// Records are the kinds of entry of the ledger the module records.
	Records []entry.Spec
	// Jobs are the kinds of job the module runs.
	Jobs []JobKind
	// Signals are the kinds of signal the module sends to the modules that subscribed (Kit.Signals).
	Signals []SignalKind
	// Lookups are the kinds of thing the module can say exist, by id, to a module that needs it (Kit.Lookup).
	Lookups []LookupKind
	// Reports are the kinds of report the module takes from the modules that need it (Kit.Report).
	Reports []ReportKind
	// Subscriptions are the signals of other modules the module handles, each with the job that handles it.
	Subscriptions []Subscription
	// Items are the kinds of work the module queues for the Stations of an Organization (stations.Units). The module finishes and
	// cancels them itself, and records its own entries.
	Items []ItemKind
	// Blobs are the kinds of stored object the module keeps.
	Blobs []blob.KindDecl
	// Resources are the kinds of resource the module places in Projects (a repository, a pipeline): each lives in one Project,
	// and is placed, moved and removed with Kit.Projects in the module's unit of work.
	Resources []projects.KindDecl
	// PlaceJob, when set, is the job of the module (one of Jobs) that gives a place to the resources it holds that have none: what
	// was made before the module placed them, or by a build from before. The server queues it for each Organization after a change
	// of build. It must change nothing when there is nothing to place.
	PlaceJob string
	// Graph are the kinds of node and of edge the module owns in the software graph (Kit.Graph): each named with the module's name and
	// a dot. Every kind of resource the module declares is also a kind of node of the same name. An edge kind may join the module's
	// kinds and those of the modules it needs, and a kernel part's; GraphAnyResource as an end stands for every kind of resource of
	// the module and its needs. The module writes and retires only these kinds, in its unit of work.
	Graph GraphDecl
	// GraphReads are the shared kinds of the kernel's parts the module reads besides its own and its needs' ("projects.project" and
	// "projects.holds": which Project holds one of its resources, and the Project's name and path). A name that no kernel part shares
	// stops the server at start. A module sees a shared kind's shared properties only, and a shared edge only when the node at its
	// other end is a kind the module reads.
	GraphReads []string
	// ProjectHooks, when set, is told in the kernel's own transaction when a Project is made, when the paths of Projects change and
	// when Projects are deleted (projects.Hooks), so the module can keep what it holds by Project in step. The hooks of the modules
	// run in the order of the modules' names; an error from one fails the change.
	ProjectHooks projects.Hooks
	// Sealed are the columns of the module's own schema that hold sealed values (Kit.Sealer): a secret the module must use again, such
	// as the key a webhook is signed with, is kept sealed, not hashed. The migration check holds each to the classification: a column
	// of enc=sealed in a class that may be sealed (secret, personal or customer-content).
	Sealed []SealedColumn
	// Blind are the columns of the module's own schema that hold blind indexes (Kit.Sealer's BlindIn): a keyed index of a sealed value, which
	// finds a row by equality without the database holding the value. The migration check holds each to the classification: a column of
	// enc=blind that says which sealed column it indexes (blind_of), and a column that is one and no manifest declares is refused.
	Blind []BlindColumn
	// Settings are the settings an Organization may give the module.
	Settings []Setting
	// Bookkeeping are the tables of the module's own schema whose rows change as a side effect of work and record nothing (see
	// work.Bookkeeping). This is the only place a module declares one.
	Bookkeeping []work.Bookkeeping
	// Participant is the module's part in the deletion of an Organization. Required when the module has migrations or kinds of
	// stored object: what it keeps of an Organization must go when the Organization does.
	Participant work.Participant
	// Decisions are the permissions of the module's own contract whose use is a decision whichever operation comes to it. A module that asks
	// for one inside other work (Kit.Authorize, Kit.AuthorizeFor) is told no for a caller driven by an agent, as the door refuses an agent
	// the operations that are decisions. Every operation that names one is marked decision, or the modules do not load.
	Decisions []string
	// Asks are the permissions the module asks for inside its work (Kit.Authorize, Kit.AuthorizeFor), its own and other modules': it is
	// answered about no other. One that guards an operation marked decision must be in Decisions, or the modules do not load: else a tool
	// would come to the decision by way of the question. A permission that guards both, and is asked for what is no decision, is two.
	Asks []string
	// Health names the module's health checks, each bound with Kit.Health.
	Health []string
}

// JobKind is a kind of job a module declares.
type JobKind struct {
	// Kind is the kind's name: the module's name, a dot and lower-case letters, digits, '_' and '-'.
	Kind string
	// Explain says what a job of the kind does.
	Explain string
	// Long says the kind is of the long form (Kit.JobLong) and not a short one (Kit.Job).
	Long bool
}

// ItemKind is a kind of work a module queues for Stations: its name is the module's name, a dot and a code (stations.Units.EnqueueIn
// takes it). A Station reports the work to the module's own route, which finishes the item.
type ItemKind struct {
	// Kind is the kind's name, as the queue's kinds are (a lower-case code, at most 64 characters, starting with the module's name).
	Kind string
	// Explain says what a Station does with an item of the kind.
	Explain string
	// OnLost names a kind of job the module declares in Jobs, which the kernel queues for an item of the kind that a claim failed as
	// lost (its lease ended after the last attempt). The job is given a LostPayload-shaped payload (see docs/architecture/modules).
	// Empty when the module does not hear of a loss; the item is then lost with no word to the module.
	OnLost string
	// Writes are the named objects a Station holding an item of the kind may write: nothing else is stored from a Station. The module
	// reads what was written under the item's current fence with Kit.Blobs.
	Writes []Write
}

// Write is an object a Station may write for an item of a kind: a log that grows in parts, or an object sent whole (an artifact).
type Write struct {
	// Name is the object's name, a lower-case code that is unique among the kind's writes (1 to 64 characters of a-z, 0-9, '_' and '-').
	Name string
	// BlobKind is a kind of stored object the module declares in Blobs.
	BlobKind string
	// Growing says the object grows by parts appended at an offset (a log), and is committed when the Station says it is complete.
	// Otherwise it is sent whole, in parts of a session, and committed once.
	Growing bool
	// MaxBytesSetting names a setting of the module (an integer, in bytes) that bounds the object: the most it may hold. A limit of a
	// module is a setting, never a constant.
	MaxBytesSetting string
}

// Setting is a setting of a module: a value of one type, with a default, that the module reads at run time (Kit.Settings). The
// operator gives the cell its value in the server's configuration, which takes a restart; where the declaration allows, the
// operator gives one Organization its own value at run time (the tenancy part's SetModuleSetting), recorded in the
// installation's trail, and the next unit of work reads it. A limit of a module is a setting, never a constant in its code.
type Setting struct {
	// Name is the setting's name: lower-case letters, digits and '_', starting with a letter.
	Name string
	// Explain says what the setting changes.
	Explain string
	// Class says how sensitive a value is. A value is kept and shown in the clear, so only blob.ClassOperational and
	// blob.ClassPublic are taken.
	Class blob.Class
	// Type is the type of the value: SettingInt, SettingBool or SettingText.
	Type SettingType
	// Default is the value until the operator gives another, written as the operator writes one (see SettingType).
	Default string
	// Min and Max bound the value of an int setting, and the length in characters of a text one (Max at most MaxSettingText);
	// a bool has none.
	Min, Max int64
	// Organization says the operator may give one Organization its own value, which replaces the cell's for it.
	Organization bool
}
