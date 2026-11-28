package inventory

import "context"

// AppService is an application service as a CMDB describes it.
type AppService struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Owner               string `json:"owner,omitempty"`
	SupportGroup        string `json:"support_group,omitempty"`
	BusinessApplication string `json:"business_application,omitempty"`
	BusinessOwner       string `json:"business_owner,omitempty"`
	Organization        string `json:"organization,omitempty"`
	PCIScope            bool   `json:"pci_scope"`
}

// Comp is a component as a CMDB describes it.
type Comp struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind,omitempty"` // repository, pipeline or image; empty when the CMDB does not say
	ServiceID string `json:"service_id,omitempty"`
}

// ChangeRequest is a change record Launchway files for a Launch.
type ChangeRequest struct {
	ServiceID   string `json:"service_id"`
	ComponentID string `json:"component_id,omitempty"`
	Summary     string `json:"summary"`
	Environment string `json:"environment,omitempty"`
	Version     string `json:"version,omitempty"`
	RunID       string `json:"run_id,omitempty"`
	State       string `json:"state,omitempty"`
}

// IncidentRequest is an incident Launchway files.
type IncidentRequest struct {
	ServiceID   string `json:"service_id"`
	ComponentID string `json:"component_id,omitempty"`
	Title       string `json:"title"`
	Severity    string `json:"severity,omitempty"`
	CausedBy    string `json:"caused_by,omitempty"`
}

// Provider is the one CMDB connection of a Base: the built-in inventory has none, an installation names one provider
// (ServiceNow, a generic REST service, or a step that runs code). Whatever it holds, its methods never change a
// record they did not create: Launchway reads, adds what is missing and reports a difference.
type Provider interface {
	// Name is the provider's kind: servicenow, rest or code.
	Name() string
	ListApplicationServices(ctx context.Context) ([]AppService, error)
	GetApplicationService(ctx context.Context, id string) (*AppService, error)
	ListComponents(ctx context.Context, serviceID string) ([]Comp, error)
	// UpsertComponent makes a component that has no id yet and returns it with the id the CMDB gave. A component
	// that has one is returned as the CMDB holds it, unchanged.
	UpsertComponent(ctx context.Context, c Comp) (Comp, error)
	// Link relates a component to an application service (a no-op when it already is).
	Link(ctx context.Context, serviceID, componentID string) error
	// FileChange opens a change record and returns its number.
	FileChange(ctx context.Context, c ChangeRequest) (string, error)
	// FileIncident opens an incident and returns its number.
	FileIncident(ctx context.Context, i IncidentRequest) (string, error)
}
