package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// The operations of the generic contract. A CMDB that is not ServiceNow, or that needs its own logic, is reached by a
// service that answers these (over HTTP), or by a step that runs code on a Runner and prints the answer as JSON. Both
// get {"op": ..., "payload": {...}} and answer with the JSON shown beside each operation.
const (
	OpListServices   = "list_services"    // payload {} -> {"services": [AppService]}
	OpGetService     = "get_service"      // payload {"id"} -> {"service": AppService}
	OpListComponents = "list_components"  // payload {"service_id"} -> {"components": [Comp]}
	OpUpsertComp     = "upsert_component" // payload {"component": Comp} -> {"component": Comp}
	OpLink           = "link"             // payload {"service_id", "component_id"} -> {}
	OpFileChange     = "file_change"      // payload ChangeRequest -> {"id"}
	OpFileIncident   = "file_incident"    // payload IncidentRequest -> {"id"}
)

// opProvider speaks the contract through any transport.
type opProvider struct {
	kind string
	call func(ctx context.Context, op string, payload any) (json.RawMessage, error)
}

func (p *opProvider) Name() string { return p.kind }

func (p *opProvider) do(ctx context.Context, op string, payload, out any) error {
	raw, err := p.call(ctx, op, payload)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("the answer to %s is not the JSON expected: %v", op, err)
	}
	return nil
}

func (p *opProvider) ListApplicationServices(ctx context.Context) ([]AppService, error) {
	var out struct {
		Services []AppService `json:"services"`
	}
	err := p.do(ctx, OpListServices, map[string]any{}, &out)
	return out.Services, err
}

func (p *opProvider) GetApplicationService(ctx context.Context, id string) (*AppService, error) {
	var out struct {
		Service *AppService `json:"service"`
	}
	err := p.do(ctx, OpGetService, map[string]string{"id": id}, &out)
	return out.Service, err
}

func (p *opProvider) ListComponents(ctx context.Context, serviceID string) ([]Comp, error) {
	var out struct {
		Components []Comp `json:"components"`
	}
	err := p.do(ctx, OpListComponents, map[string]string{"service_id": serviceID}, &out)
	return out.Components, err
}

func (p *opProvider) UpsertComponent(ctx context.Context, c Comp) (Comp, error) {
	var out struct {
		Component Comp `json:"component"`
	}
	if err := p.do(ctx, OpUpsertComp, map[string]Comp{"component": c}, &out); err != nil {
		return c, err
	}
	if out.Component.ID == "" {
		return c, errors.New("the answer to upsert_component has no component id")
	}
	return out.Component, nil
}

func (p *opProvider) Link(ctx context.Context, serviceID, componentID string) error {
	return p.do(ctx, OpLink, map[string]string{"service_id": serviceID, "component_id": componentID}, nil)
}

func (p *opProvider) fileID(ctx context.Context, op string, payload any) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := p.do(ctx, op, payload, &out)
	return out.ID, err
}

func (p *opProvider) FileChange(ctx context.Context, c ChangeRequest) (string, error) {
	return p.fileID(ctx, OpFileChange, c)
}

func (p *opProvider) FileIncident(ctx context.Context, i IncidentRequest) (string, error) {
	return p.fileID(ctx, OpFileIncident, i)
}

// RESTConfig is the settings of the generic connection.
type RESTConfig struct {
	URL string `json:"url"`
}

// RESTSecret is its credentials: a token (sent as a bearer token, or under Header when that is set) or a user name and
// password.
type RESTSecret struct {
	Token    string `json:"token,omitempty"`
	Header   string `json:"header,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// NewREST makes the provider for a service that answers the contract over HTTP.
func NewREST(cfg RESTConfig, sec RESTSecret, client *http.Client) (Provider, error) {
	base, err := checkBase(cfg.URL)
	if err != nil {
		return nil, err
	}
	c := &httpJSON{Client: client, Base: base, Headers: map[string]string{}}
	switch {
	case sec.Token != "" && sec.Header != "":
		c.Headers[sec.Header] = sec.Token
	case sec.Token != "":
		c.Headers["Authorization"] = "Bearer " + sec.Token
	case sec.Username != "":
		c.User, c.Pass = sec.Username, sec.Password
	}
	return &opProvider{kind: "rest", call: func(ctx context.Context, op string, payload any) (json.RawMessage, error) {
		var out json.RawMessage
		err := c.do(ctx, http.MethodPost, "", nil, map[string]any{"op": op, "payload": payload}, &out)
		return out, err
	}}, nil
}

// CodeConfig names the step that answers the contract.
type CodeConfig struct {
	Flight string `json:"flight"` // the Repository whose pipeline holds the step
	File   string `json:"file,omitempty"`
	Step   string `json:"step"`
}

// NewCode makes the provider for a step on a Runner: run answers one operation by starting the step with the
// operation and its payload and returning what the step printed as JSON.
func NewCode(run func(ctx context.Context, op string, payload json.RawMessage) (json.RawMessage, error)) Provider {
	return &opProvider{kind: "code", call: func(ctx context.Context, op string, payload any) (json.RawMessage, error) {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		return run(ctx, op, b)
	}}
}
