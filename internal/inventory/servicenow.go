package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// ServiceNowConfig is the connection's settings (no credential in it). The tables are the classes of the common
// service data model: application services (cmdb_ci_service_discovered), business applications
// (cmdb_ci_business_app), their components and the relations between them (cmdb_rel_ci), changes and incidents.
type ServiceNowConfig struct {
	Instance string `json:"instance"` // https://yourcompany.service-now.com
	Tables   struct {
		Service     string `json:"service,omitempty"`
		BusinessApp string `json:"business_app,omitempty"`
		Component   string `json:"component,omitempty"`
		Relation    string `json:"relation,omitempty"`
		Change      string `json:"change,omitempty"`
		Incident    string `json:"incident,omitempty"`
	} `json:"tables"`
	// Query narrows the application services read, in the CMDB's own encoded-query form (operational_status=1).
	Query string `json:"query,omitempty"`
	// RelationType is the id of the relation type that ties a component to its service ("Depends on::Used by"); empty
	// leaves the type out, which the instance fills in with its default.
	RelationType string  `json:"relation_type,omitempty"`
	PageSize     int     `json:"page_size,omitempty"`
	Service      Mapping `json:"service_mapping"`
	Component    Mapping `json:"component_mapping"`
}

// ServiceNowSecret is the connection's credentials: a user name and password, or a token.
type ServiceNowSecret struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Token    string `json:"token,omitempty"`
}

// ServiceNow is the provider for a ServiceNow instance, through its Table API.
type ServiceNow struct {
	cfg ServiceNowConfig
	c   *httpJSON
}

// NewServiceNow checks the settings and makes the provider; client is the egress guard's client.
func NewServiceNow(cfg ServiceNowConfig, sec ServiceNowSecret, client *http.Client) (*ServiceNow, error) {
	base, err := checkBase(cfg.Instance)
	if err != nil {
		return nil, err
	}
	cfg.Instance = base
	t := &cfg.Tables
	for p, d := range map[*string]string{&t.Service: "cmdb_ci_service_discovered", &t.BusinessApp: "cmdb_ci_business_app", &t.Component: "cmdb_ci_appl",
		&t.Relation: "cmdb_rel_ci", &t.Change: "change_request", &t.Incident: "incident"} {
		if *p == "" {
			*p = d
		}
		if !tableName(*p) {
			return nil, fmt.Errorf("%q is not a table name", *p)
		}
	}
	if cfg.PageSize <= 0 || cfg.PageSize > 500 {
		cfg.PageSize = 200
	}
	if err := cfg.Service.Validate("service"); err != nil {
		return nil, err
	}
	if err := cfg.Component.Validate("component"); err != nil {
		return nil, err
	}
	c := &httpJSON{Client: client, Base: base, Headers: map[string]string{}}
	switch {
	case sec.Token != "":
		c.Headers["Authorization"] = "Bearer " + sec.Token
	case sec.Username != "":
		c.User, c.Pass = sec.Username, sec.Password
	default:
		return nil, errors.New("the connection needs a token, or a user name and password")
	}
	return &ServiceNow{cfg: cfg, c: c}, nil
}

func tableName(s string) bool {
	if s == "" || len(s) > 80 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

// Name implements Provider.
func (s *ServiceNow) Name() string { return "servicenow" }

// record is one row of the Table API with every field flattened to text: a reference or choice field comes as
// {"value", "display_value"}, and the display text is used when there is one. record[field+".value"] keeps the raw value.
type record map[string]string

func flatten(raw map[string]json.RawMessage) record {
	r := record{}
	for k, v := range raw {
		var plain string
		if json.Unmarshal(v, &plain) == nil {
			r[k], r[k+".value"] = plain, plain
			continue
		}
		var pair struct {
			Value   string `json:"value"`
			Display string `json:"display_value"`
		}
		if json.Unmarshal(v, &pair) == nil {
			r[k], r[k+".value"] = pair.Display, pair.Value
			if pair.Display == "" {
				r[k] = pair.Value
			}
			continue
		}
		var n json.Number
		if json.Unmarshal(v, &n) == nil {
			r[k], r[k+".value"] = n.String(), n.String()
		}
	}
	return r
}

func (s *ServiceNow) table(ctx context.Context, table string, query string, fields []string) ([]record, error) {
	var all []record
	for offset := 0; offset < 10000; offset += s.cfg.PageSize {
		q := url.Values{"sysparm_limit": {strconv.Itoa(s.cfg.PageSize)}, "sysparm_offset": {strconv.Itoa(offset)},
			"sysparm_display_value": {"all"}, "sysparm_exclude_reference_link": {"true"}}
		if query != "" {
			q.Set("sysparm_query", query)
		}
		if len(fields) > 0 {
			q.Set("sysparm_fields", strings.Join(fields, ","))
		}
		var out struct {
			Result []map[string]json.RawMessage `json:"result"`
		}
		if err := s.c.do(ctx, http.MethodGet, "/api/now/table/"+table, q, nil, &out); err != nil {
			return nil, err
		}
		for _, r := range out.Result {
			all = append(all, flatten(r))
		}
		if len(out.Result) < s.cfg.PageSize {
			return all, nil
		}
	}
	return all, errors.New("the CMDB holds more than 10000 rows of one table; narrow the query in the connection")
}

func (s *ServiceNow) service(ctx context.Context, r record) (AppService, error) {
	m := s.cfg.Service
	a := AppService{ID: r["sys_id.value"]}
	for _, f := range []struct {
		to  *string
		key string
		def string
	}{{&a.Name, "name", "name"}, {&a.Owner, "owner", "owned_by"}, {&a.SupportGroup, "support_group", "support_group"},
		{&a.BusinessApplication, "business_application", "business_application"}, {&a.BusinessOwner, "business_owner", "business_owner"},
		{&a.Organization, "organization", "company"}} {
		v, err := m.field(ctx, f.key, f.def, r)
		if err != nil {
			return a, err
		}
		*f.to = v
	}
	pci, err := m.field(ctx, "pci_scope", "u_pci_scope", r)
	if err != nil {
		return a, err
	}
	a.PCIScope = truthy(pci)
	if a.ID == "" {
		a.ID = r["sys_id"]
	}
	return a, nil
}

// ListApplicationServices implements Provider.
func (s *ServiceNow) ListApplicationServices(ctx context.Context) ([]AppService, error) {
	rows, err := s.table(ctx, s.cfg.Tables.Service, s.cfg.Query, nil)
	if err != nil {
		return nil, err
	}
	out := make([]AppService, 0, len(rows))
	for _, r := range rows {
		a, err := s.service(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// GetApplicationService implements Provider.
func (s *ServiceNow) GetApplicationService(ctx context.Context, id string) (*AppService, error) {
	rows, err := s.table(ctx, s.cfg.Tables.Service, "sys_id="+encodeQ(id), nil)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	a, err := s.service(ctx, rows[0])
	return &a, err
}

func (s *ServiceNow) comp(ctx context.Context, r record, serviceID string) (Comp, error) {
	c := Comp{ID: r["sys_id.value"], ServiceID: serviceID}
	var err error
	if c.Name, err = s.cfg.Component.field(ctx, "name", "name", r); err != nil {
		return c, err
	}
	if c.Kind, err = s.cfg.Component.field(ctx, "kind", "u_launchway_kind", r); err != nil {
		return c, err
	}
	return c, nil
}

// ListComponents implements Provider: the children of the service in the relation table.
func (s *ServiceNow) ListComponents(ctx context.Context, serviceID string) ([]Comp, error) {
	q := "parent=" + encodeQ(serviceID)
	if s.cfg.RelationType != "" {
		q += "^type=" + encodeQ(s.cfg.RelationType)
	}
	rels, err := s.table(ctx, s.cfg.Tables.Relation, q, []string{"child"})
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, r := range rels {
		if v := r["child.value"]; v != "" {
			ids = append(ids, v)
		}
	}
	out := []Comp{}
	for len(ids) > 0 {
		n := min(len(ids), 50)
		rows, err := s.table(ctx, s.cfg.Tables.Component, "sys_idIN"+strings.Join(ids[:n], ","), nil)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			c, err := s.comp(ctx, r, serviceID)
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		ids = ids[n:]
	}
	return out, nil
}

// UpsertComponent implements Provider. A component with an id is read back, never written.
func (s *ServiceNow) UpsertComponent(ctx context.Context, c Comp) (Comp, error) {
	if c.ID != "" {
		rows, err := s.table(ctx, s.cfg.Tables.Component, "sys_id="+encodeQ(c.ID), nil)
		if err != nil {
			return c, err
		}
		if len(rows) == 0 {
			return c, fmt.Errorf("the CMDB has no component %s", c.ID)
		}
		return s.comp(ctx, rows[0], c.ServiceID)
	}
	body := map[string]string{"name": c.Name}
	if f, ok := s.cfg.Component.Fields["name"]; ok {
		body = map[string]string{f: c.Name}
	}
	var out struct {
		Result map[string]json.RawMessage `json:"result"`
	}
	q := url.Values{"sysparm_display_value": {"all"}, "sysparm_exclude_reference_link": {"true"}}
	if err := s.c.do(ctx, http.MethodPost, "/api/now/table/"+s.cfg.Tables.Component, q, body, &out); err != nil {
		return c, err
	}
	made, err := s.comp(ctx, flatten(out.Result), c.ServiceID)
	if err == nil && made.ID == "" {
		err = errors.New("the CMDB made the component but did not say its id")
	}
	if made.Name == "" {
		made.Name = c.Name
	}
	return made, err
}

// Link implements Provider.
func (s *ServiceNow) Link(ctx context.Context, serviceID, componentID string) error {
	rows, err := s.table(ctx, s.cfg.Tables.Relation, "parent="+encodeQ(serviceID)+"^child="+encodeQ(componentID), []string{"sys_id"})
	if err != nil || len(rows) > 0 {
		return err
	}
	body := map[string]string{"parent": serviceID, "child": componentID}
	if s.cfg.RelationType != "" {
		body["type"] = s.cfg.RelationType
	}
	return s.c.do(ctx, http.MethodPost, "/api/now/table/"+s.cfg.Tables.Relation, nil, body, nil)
}

func (s *ServiceNow) file(ctx context.Context, table string, body map[string]string) (string, error) {
	var out struct {
		Result map[string]json.RawMessage `json:"result"`
	}
	if err := s.c.do(ctx, http.MethodPost, "/api/now/table/"+table, url.Values{"sysparm_exclude_reference_link": {"true"}}, body, &out); err != nil {
		return "", err
	}
	r := flatten(out.Result)
	if r["number"] != "" {
		return r["number"], nil
	}
	return r["sys_id.value"], nil
}

// FileChange implements Provider.
func (s *ServiceNow) FileChange(ctx context.Context, c ChangeRequest) (string, error) {
	ci := c.ComponentID
	if ci == "" {
		ci = c.ServiceID
	}
	desc := strings.TrimSpace(fmt.Sprintf("Launched by Launchway. Environment: %s. Version: %s. Sortie: %s.", c.Environment, c.Version, c.RunID))
	return s.file(ctx, s.cfg.Tables.Change, map[string]string{"short_description": clip(c.Summary, 160), "description": desc, "cmdb_ci": ci, "type": "standard"})
}

// FileIncident implements Provider.
func (s *ServiceNow) FileIncident(ctx context.Context, i IncidentRequest) (string, error) {
	ci := i.ComponentID
	if ci == "" {
		ci = i.ServiceID
	}
	body := map[string]string{"short_description": clip(i.Title, 160), "cmdb_ci": ci}
	if i.Severity != "" {
		body["severity"] = i.Severity
	}
	if i.CausedBy != "" {
		body["caused_by"] = i.CausedBy
	}
	return s.file(ctx, s.cfg.Tables.Incident, body)
}

// encodeQ makes a value safe inside an encoded query: the characters that separate terms are not allowed in an id.
func encodeQ(v string) string {
	return strings.NewReplacer("^", "", "=", "", "\n", "", "\r", "").Replace(v)
}
