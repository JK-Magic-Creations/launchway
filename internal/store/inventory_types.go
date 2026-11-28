package store

// The inventory of Squadrons: the records, shaped after the service-management data model (docs/guide/projects.md).
// A Squadron is an application service. A component is what is built and run for it. Every record belongs to one Base.

// Where a record came from. A built-in record is made and kept by Launchway from what it already knows; a manual one
// was written by a person; a cmdb one was read from the connected CMDB.
const (
	SourceBuiltin = "builtin"
	SourceManual  = "manual"
	SourceCMDB    = "cmdb"
)

// The kinds of component.
const (
	ComponentRepository = "repository"
	ComponentPipeline   = "pipeline"
	ComponentImage      = "image"
)

// BusinessApp is the level above a Squadron: what the business calls it, and who owns it for the business.
type BusinessApp struct {
	Name          string `json:"name"`
	DisplayName   string `json:"display_name,omitempty"`
	BusinessOwner string `json:"business_owner,omitempty"`
	CMDBID        string `json:"cmdb_id,omitempty"`
	Source        string `json:"source"`
	UpdatedAt     int64  `json:"updated_at"`
}

// Service is the application-service side of a Squadron: who is accountable, who supports it, where it sits in the
// business, its CMDB id and whether it is in the scope of card-data rules.
type Service struct {
	Project             string `json:"project"`
	Owner               string `json:"owner,omitempty"`
	SupportGroup        string `json:"support_group,omitempty"`
	BusinessApplication string `json:"business_application,omitempty"`
	CMDBID              string `json:"cmdb_id,omitempty"`
	PCIScope            bool   `json:"pci_scope"`
	Organization        string `json:"organization,omitempty"`
	Source              string `json:"source"`
	UpdatedAt           int64  `json:"updated_at"`
}

// Component is a repository, a pipeline file or an image repository that belongs to one or more Squadrons.
type Component struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Ref         string `json:"ref"`              // the Flight name, "flight/file-key" or the image repository
	Flight      string `json:"flight,omitempty"` // the Flight (repository with pipelines) it comes from
	HomeProject string `json:"home_project,omitempty"`
	CMDBID      string `json:"cmdb_id,omitempty"`
	Source      string `json:"source"`
	SeenAt      int64  `json:"seen_at"`
	UpdatedAt   int64  `json:"updated_at"`
	// Squadrons are the Squadrons it belongs to (filled by the list calls).
	Projects []string `json:"projects"`
	// Allowed are the environments it may deploy to; empty means no limit.
	Allowed []string `json:"allowed_environments"`
}

// Rule puts a component under a Squadron: by CMDB id, by repository topic or by a name pattern.
type Rule struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"` // cmdb, topic or name
	Pattern   string `json:"pattern"`
	Project   string `json:"project"`
	CreatedBy string `json:"created_by,omitempty"`
	CreatedAt int64  `json:"created_at"`
}

// Connection is the one CMDB connection of a Base: which provider is in charge.
type Connection struct {
	Provider     string `json:"provider"` // builtin, servicenow, rest or code
	Config       string `json:"-"`        // JSON, no credential
	ConfigSealed string `json:"-"`        // JSON credentials under the root key
	LastSyncedAt int64  `json:"last_synced_at"`
	LastStatus   string `json:"last_status,omitempty"`
	LastError    string `json:"last_error,omitempty"`
	LastCounts   string `json:"-"`
	UpdatedAt    int64  `json:"updated_at"`
	UpdatedBy    string `json:"updated_by,omitempty"`
}

// Conflict is a difference a sync found and left alone.
type Conflict struct {
	ID         string `json:"id"`
	Entity     string `json:"entity"` // service, component or business_application
	Key        string `json:"key"`
	Field      string `json:"field"`
	Ours       string `json:"ours"`
	Theirs     string `json:"theirs"`
	FoundAt    int64  `json:"found_at"`
	ResolvedAt int64  `json:"resolved_at,omitempty"`
}

// ChangeLink is a change record tied to a Squadron, a component and a Launch.
type ChangeLink struct {
	ID           string `json:"id"`
	ExternalID   string `json:"external_id,omitempty"`
	Project      string `json:"project"`
	ComponentID  string `json:"component_id,omitempty"`
	DeploymentID string `json:"deployment_id,omitempty"`
	RunID        string `json:"run_id,omitempty"`
	Summary      string `json:"summary,omitempty"`
	State        string `json:"state,omitempty"`
	ApprovedBy   string `json:"approved_by,omitempty"`
	Source       string `json:"source"`
	CreatedBy    string `json:"created_by,omitempty"`
	CreatedAt    int64  `json:"created_at"`
}

// Incident is an incident tied to a Squadron and a component, and to the change it was likely caused by.
type Incident struct {
	ID          string `json:"id"`
	ExternalID  string `json:"external_id,omitempty"`
	Title       string `json:"title"`
	Severity    string `json:"severity,omitempty"`
	State       string `json:"state"`
	Project     string `json:"project"`
	ComponentID string `json:"component_id,omitempty"`
	CausedBy    string `json:"caused_by,omitempty"`
	Source      string `json:"source"`
	OpenedAt    int64  `json:"opened_at"`
	ClosedAt    int64  `json:"closed_at,omitempty"`
	CreatedBy   string `json:"created_by,omitempty"`
}
