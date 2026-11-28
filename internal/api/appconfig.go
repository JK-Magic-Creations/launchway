package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/jk-magic-creations/launchway/internal/appconfig"
	"github.com/jk-magic-creations/launchway/internal/configstore"
)

// Application configuration (schema 81; internal/appconfig and
// internal/configstore): typed settings of one application in each
// environment, kept under the same safeguards as feature toggles. An
// application is one service of a Repository, so every route names both.
//
//	read             a viewer of the Repository
//	define, import   an operator of the Repository
//	change a value   an operator in the environment (the role on the
//	                 environment), an advance in a protected environment waits
//	                 for approvals; a retreat is never held
//	approve          an operator in the environment, not the person who asked
//	keys, delivery   an operator of the Repository
//
// What applications and runners call (OFREP, flagd and the runner protocol) is
// in openfeature.go.

// configParts is what the Server holds for application configuration, kept apart from api.go.
type configParts struct {
	Config *configstore.Service // application configuration (schema 81); nil: off
}

func (s *Server) appConfigRoutes() []route {
	const base = "/api/v1/projects/{name}/applications/{service}/config"
	return []route{
		{"GET " + base, projectRead, "", s.configList},
		{"PUT " + base + "/settings/{setting}", projectOperate, "config.define", s.configDefine},
		{"DELETE " + base + "/settings/{setting}", projectOperate, "config.undefine", s.configUndefine},
		{"PUT " + base + "/values/{setting}", projectOperate, "config.set", s.configSet},
		{"POST " + base + "/retreat/{setting}", projectOperate, "config.retreat", s.configRetreat},
		{"GET " + base + "/explain/{setting}", projectRead, "", s.configExplain},
		{"GET " + base + "/compare", projectRead, "", s.configCompare},
		{"GET " + base + "/history", projectRead, "", s.appConfigHistory},
		{"POST " + base + "/import", projectOperate, "config.import", s.configImport},
		{"GET " + base + "/render", projectRead, "", s.configRender},
		{"GET " + base + "/delivery", projectRead, "", s.configDeliveries},
		{"PUT " + base + "/delivery", projectOperate, "config.delivery_set", s.configConfigure},
		{"GET " + base + "/keys", projectOperate, "", s.configKeys},
		{"POST " + base + "/keys", projectOperate, "config.key_create", s.configKeyCreate},
		{"POST " + base + "/keys/{id}/rotate", projectOperate, "config.key_rotate", s.configKeyRotate},
		{"DELETE " + base + "/keys/{id}", projectOperate, "config.key_revoke", s.configKeyRevoke},
		{"GET /api/v1/projects/{name}/config-changes", projectRead, "", s.configWaiting},
		{"POST /api/v1/projects/{name}/config-changes/{id}/approve", projectOperate, "config.approve", s.configDecide("approve")},
		{"POST /api/v1/projects/{name}/config-changes/{id}/reject", projectOperate, "config.reject", s.configDecide("reject")},
		{"POST /api/v1/projects/{name}/config-changes/{id}/withdraw", projectOperate, "config.withdraw", s.configDecide("withdraw")},
		{"POST /api/v1/projects/{name}/config-changes/{id}/revert", projectOperate, "config.revert", s.configDecide("revert")},
	}
}

// configService is the service for the Organization the request is for.
func (s *Server) configService(w http.ResponseWriter, r *http.Request) *configstore.Service {
	if s.Config == nil || !s.Engine.HasAppConfig() {
		writeErr(w, http.StatusServiceUnavailable, "application configuration needs schema 81; this server's database does not have it")
		return nil
	}
	return s.configFor(r)
}

func (s *Server) configFor(r *http.Request) *configstore.Service {
	sc := s.baseScope(r)
	svc := s.Config.In(sc)
	if sc != s.Engine.LiveScope() {
		return svc.WithoutToggles() // toggles are not kept per Organization yet
	}
	return svc
}

func (s *Server) configActor(r *http.Request) configstore.Actor {
	a := s.toggleActor(r)
	return configstore.Actor{User: a.User, Groups: a.Groups, Via: a.Via}
}

func configPlace(r *http.Request) configstore.Place {
	q := r.URL.Query()
	return configstore.Place{Project: r.PathValue("name"), Service: r.PathValue("service"), Environment: q.Get("environment"), Zone: q.Get("zone")}
}

// envOK checks the caller's role on an environment; an empty one is the
// Repository, which the route's guard already checked.
func (s *Server) envOK(w http.ResponseWriter, r *http.Request, project, env string) bool {
	if msg := s.envRefusal(identityFrom(r), project, env); msg != "" {
		writeErr(w, http.StatusForbidden, msg)
		return false
	}
	return true
}

func (s *Server) configList(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	p := configPlace(r)
	settings, err := svc.Settings(r.Context(), p)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := map[string]any{"project": p.Project, "service": p.Service, "settings": settings}
	if p.Environment != "" {
		vals, err := svc.Effective(r.Context(), p)
		if err != nil {
			s.fail(w, err)
			return
		}
		out["environment"], out["values"] = p.Environment, vals
	}
	waiting, err := svc.Waiting(r.Context(), p.Project)
	if err != nil {
		s.fail(w, err)
		return
	}
	out["waiting"] = waiting
	writeJSON(w, http.StatusOK, out)
}

type defineBody struct {
	Type        appconfig.Type  `json:"type"`
	Mode        appconfig.Mode  `json:"mode"`
	Description string          `json:"description"`
	Rules       appconfig.Rules `json:"rules"`
	Safe        any             `json:"safe"`
	Reason      string          `json:"reason"`
}

func (s *Server) configDefine(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	var in defineBody
	if !decode(w, r, &in) {
		return
	}
	p := configPlace(r)
	name := r.PathValue("setting")
	setAudit(r, p.Project+"/"+p.Service+"/"+name, clip(in.Reason, 300))
	out, err := svc.Define(r.Context(), s.configActor(r), p, appconfig.Def{Name: name, Type: in.Type, Mode: in.Mode, Description: in.Description, Rules: in.Rules, Safe: in.Safe}, in.Reason)
	if err != nil {
		s.fail(w, err)
		return
	}
	code := http.StatusOK
	if out.Waiting {
		code = http.StatusAccepted
	}
	writeJSON(w, code, out)
}

func (s *Server) configUndefine(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	p := configPlace(r)
	name := r.PathValue("setting")
	setAudit(r, p.Project+"/"+p.Service+"/"+name, clip(r.URL.Query().Get("reason"), 300))
	if err := svc.Undefine(r.Context(), s.configActor(r), p, name, r.URL.Query().Get("reason")); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

type setBody struct {
	Environment string `json:"environment"`
	Zone        string `json:"zone"`
	Owner       string `json:"owner"`
	Value       any    `json:"value"`
	Unset       bool   `json:"unset"`
	Reason      string `json:"reason"`
	Retreat     bool   `json:"retreat"`
}

func (s *Server) configSet(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	var in setBody
	if !decode(w, r, &in) {
		return
	}
	p := configPlace(r)
	p.Environment, p.Zone = in.Environment, in.Zone
	if !s.envOK(w, r, p.Project, p.Environment) {
		return
	}
	name := r.PathValue("setting")
	setAudit(r, p.Project+"/"+p.Service+"/"+name+"/"+placeLabel(p.Environment, p.Zone), clip(in.Reason, 300))
	out, err := svc.Set(r.Context(), s.configActor(r), configstore.SetInput{Place: p, Owner: in.Owner, Name: name, Value: in.Value, Unset: in.Unset, Reason: in.Reason, Retreat: in.Retreat})
	if err != nil {
		s.fail(w, err)
		return
	}
	code := http.StatusOK
	if out.Waiting {
		code = http.StatusAccepted
	}
	writeJSON(w, code, out)
}

func placeLabel(env, zone string) string {
	if zone != "" {
		return env + "/" + zone
	}
	if env == "" {
		return "all"
	}
	return env
}

func (s *Server) configRetreat(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	var in setBody
	if !decode(w, r, &in) {
		return
	}
	p := configPlace(r)
	p.Environment, p.Zone = in.Environment, in.Zone
	if !s.envOK(w, r, p.Project, p.Environment) {
		return
	}
	name := r.PathValue("setting")
	setAudit(r, p.Project+"/"+p.Service+"/"+name+"/"+placeLabel(p.Environment, p.Zone), "retreat: "+clip(in.Reason, 300))
	out, err := svc.Retreat(r.Context(), s.configActor(r), configstore.RetreatInput{Place: p, Owner: in.Owner, Name: name, Reason: in.Reason})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) configExplain(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	v, err := svc.Explain(r.Context(), configPlace(r), r.PathValue("setting"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) configCompare(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	q := r.URL.Query()
	out, err := svc.Compare(r.Context(), configPlace(r), q.Get("from"), q.Get("to"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) appConfigHistory(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	out, err := svc.History(r.Context(), configPlace(r), q.Get("setting"), limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changes": out})
}

type importBody struct {
	Environment string `json:"environment"`
	Zone        string `json:"zone"`
	Format      string `json:"format"`
	Text        string `json:"text"`
	Apply       bool   `json:"apply"`
	Live        bool   `json:"live"`
	Reason      string `json:"reason"`
}

func (s *Server) configImport(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	var in importBody
	if !decodeLarge(w, r, &in) {
		return
	}
	p := configPlace(r)
	p.Environment, p.Zone = in.Environment, in.Zone
	if in.Apply && !s.envOK(w, r, p.Project, p.Environment) {
		return
	}
	setAudit(r, p.Project+"/"+p.Service+"/"+p.Environment, "import "+in.Format+" apply="+strconv.FormatBool(in.Apply))
	items, err := svc.Import(r.Context(), s.configActor(r), configstore.ImportInput{Place: p, Format: in.Format, Text: in.Text, Apply: in.Apply, Reason: in.Reason, Live: in.Live})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "applied": in.Apply})
}

// decodeLarge is decode for a body that carries a file (an import).
func decodeLarge(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	return decode(w, r, v)
}

func (s *Server) configRender(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	p := configPlace(r)
	out, err := svc.Render(r.Context(), p, r.URL.Query().Get("format"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if r.URL.Query().Get("raw") == "1" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("ETag", `"`+out.Hash+`"`)
		_, _ = w.Write([]byte(out.Body))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) configDeliveries(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	p := configPlace(r)
	list, err := svc.Deliveries(r.Context(), p.Project, p.Service)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deliveries": list})
}

type deliveryBody struct {
	Environment string                   `json:"environment"`
	Zone        string                   `json:"zone"`
	Spec        configstore.DeliverySpec `json:"spec"`
}

func (s *Server) configConfigure(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	var in deliveryBody
	if !decode(w, r, &in) {
		return
	}
	p := configPlace(r)
	p.Environment, p.Zone = in.Environment, in.Zone
	if !s.envOK(w, r, p.Project, p.Environment) {
		return
	}
	setAudit(r, p.Project+"/"+p.Service+"/"+p.Environment, "delivery "+in.Spec.Runtime)
	out, err := svc.Configure(r.Context(), s.configActor(r), p, in.Spec)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) configKeys(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	out, err := svc.Keys(r.Context(), configPlace(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": out})
}

func (s *Server) configKeyCreate(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	var in struct {
		Environment string `json:"environment"`
		Name        string `json:"name"`
		Kind        string `json:"kind"`
	}
	if !decode(w, r, &in) {
		return
	}
	p := configPlace(r)
	p.Environment = in.Environment
	setAudit(r, p.Project+"/"+p.Service+"/"+p.Environment, "key "+clip(in.Name, 100))
	full, info, err := svc.NewKey(r.Context(), s.configActor(r), p, in.Name, in.Kind)
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{"key": full, "info": info, "note": "this is the only time the key is shown: it is kept as a hash"})
}

func (s *Server) configKeyRotate(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	var in struct {
		OverlapHours int `json:"overlap_hours"`
	}
	if !decode(w, r, &in) {
		return
	}
	p := configPlace(r)
	setAudit(r, p.Project+"/"+p.Service+"/"+r.PathValue("id"), "rotate")
	full, info, err := svc.RotateKey(r.Context(), s.configActor(r), p, r.PathValue("id"), time.Duration(in.OverlapHours)*time.Hour)
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{"key": full, "info": info, "note": "the old key keeps working for the overlap"})
}

func (s *Server) configKeyRevoke(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	p := configPlace(r)
	setAudit(r, p.Project+"/"+p.Service+"/"+r.PathValue("id"), "revoke")
	if err := svc.RevokeKey(r.Context(), s.configActor(r), p, r.PathValue("id")); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"revoked": true})
}

func (s *Server) configWaiting(w http.ResponseWriter, r *http.Request) {
	svc := s.configService(w, r)
	if svc == nil {
		return
	}
	out, err := svc.Waiting(r.Context(), r.PathValue("name"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changes": out})
}

func (s *Server) configDecide(what string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		svc := s.configService(w, r)
		if svc == nil {
			return
		}
		project := r.PathValue("name")
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "the change number is a number")
			return
		}
		ch, err := svc.Change(r.Context(), project, id)
		if err != nil {
			s.fail(w, err)
			return
		}
		if !s.envOK(w, r, project, ch.Environment) {
			return
		}
		var in struct {
			Comment string `json:"comment"`
		}
		if !decode(w, r, &in) {
			return
		}
		setAudit(r, project+"/"+ch.Service+"/"+ch.Name+" change "+strconv.FormatInt(id, 10), what+": "+clip(in.Comment, 300))
		who := s.configActor(r)
		var out any
		switch what {
		case "approve":
			out, err = svc.Approve(r.Context(), who, project, id, in.Comment)
		case "reject":
			out, err = svc.Reject(r.Context(), who, project, id, in.Comment)
		case "withdraw":
			out, err = svc.Withdraw(r.Context(), who, project, id)
		default:
			out, err = svc.Revert(r.Context(), who, project, id, in.Comment)
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}
