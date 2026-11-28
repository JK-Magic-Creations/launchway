package api

// The connection to a CMDB over HTTP: which provider is in charge and how it is reached, a sync on demand, the
// application services the CMDB holds, importing one as a Project, and the differences a sync found and left alone.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/jk-magic-creations/launchway/internal/inventory"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// GET /api/v1/inventory/connection: the provider in charge, its settings (never its credentials) and the last sync.
func (s *Server) inventoryConnection(w http.ResponseWriter, r *http.Request) {
	m := s.inventoryManager(r)
	c, err := m.Store.Connection(m.Scope)
	if err != nil {
		s.fail(w, err)
		return
	}
	v := connectionView(c)
	v["config"] = json.RawMessage(nzs(c.Config, "{}"))
	v["kinds"] = inventory.Kinds
	if c.LastCounts != "" {
		v["last_counts"] = json.RawMessage(c.LastCounts)
	}
	writeJSON(w, http.StatusOK, v)
}

type connectionIn struct {
	Provider string          `json:"provider"`
	Config   json.RawMessage `json:"config"`
	Secret   json.RawMessage `json:"secret"`
}

// PUT /api/v1/inventory/connection {provider, config, secret}: put one provider in charge. The credentials are
// sealed under the root key and never shown again; leave secret out to keep the ones saved. builtin turns the
// connection off and keeps everything that was read.
func (s *Server) inventoryConnectionSet(w http.ResponseWriter, r *http.Request) {
	var in connectionIn
	if !decode(w, r, &in) {
		return
	}
	setAudit(r, "inventory/connection", in.Provider)
	m := s.inventoryManager(r)
	cur, err := m.Store.Connection(m.Scope)
	if err != nil {
		s.fail(w, err)
		return
	}
	if in.Provider == inventory.KindBuiltin {
		in.Config, in.Secret = nil, nil
	}
	secret := []byte(in.Secret)
	if len(secret) == 0 && cur.Provider == in.Provider && cur.ConfigSealed != "" {
		// Keep the credentials saved: check the settings against them.
		if svc, err := s.secretStore(); err == nil {
			secret, _ = m.Store.ConnectionSecret(r.Context(), m.Scope, cur, svc.CMDBConnection())
		}
	}
	if err := inventory.CheckConnection(in.Provider, in.Config, secret); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.Provider == inventory.KindServiceNow || in.Provider == inventory.KindREST {
		if s.AdaptersOff || s.AdapterGuard == nil {
			writeErr(w, http.StatusBadRequest, "This server has outbound connections turned off (several Organizations, or no allow-list), so it cannot reach a CMDB. A code connection runs on a runner instead.")
			return
		}
		if addr := connectionAddress(in); addr != "" {
			if err := s.AdapterGuard.Check(r.Context(), addr); err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
		}
	}
	box, err := s.secretStore()
	if err != nil {
		s.fail(w, err)
		return
	}
	if len(in.Secret) > 0 && !box.CMDBConnection().Enabled() {
		writeNoRootKey(w, "The CMDB credentials")
		return
	}
	next := store.Connection{Provider: in.Provider, Config: string(in.Config), UpdatedAt: s.Now().UnixMilli(), UpdatedBy: identityFrom(r).User}
	if in.Provider == inventory.KindBuiltin {
		// Switching to the built-in inventory also drops the credentials: nothing keeps them without a use.
		next.ConfigSealed = ""
	}
	if err := m.Store.SaveConnection(r.Context(), m.Scope, next, []byte(in.Secret), box.CMDBConnection()); err != nil {
		s.fail(w, err)
		return
	}
	got, _ := m.Store.Connection(m.Scope)
	writeJSON(w, http.StatusOK, connectionView(got))
}

// connectionAddress is the address a connection reaches, for the egress check when it is saved.
func connectionAddress(in connectionIn) string {
	var c struct {
		Instance string `json:"instance"`
		URL      string `json:"url"`
	}
	_ = json.Unmarshal(in.Config, &c)
	return nzs(c.Instance, c.URL)
}

const syncBudget = 10 * time.Minute

// POST /api/v1/inventory/sync: refresh the built-in inventory and, with a CMDB in charge, read it and add what it lacks.
func (s *Server) inventorySync(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), syncBudget)
	defer cancel()
	res, err := s.inventoryManager(r).Sync(ctx)
	lastRefreshes.Store(s.Engine, time.Now())
	if err != nil {
		setAudit(r, "inventory/sync", "failed")
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "The sync did not finish: " + err.Error(), "result": res})
		return
	}
	setAudit(r, "inventory/sync", fmt.Sprintf("%d services, %d components, %d differences", res.Services, res.Components, res.Conflicts))
	writeJSON(w, http.StatusOK, res)
}

// GET /api/v1/inventory/services: the application services the CMDB holds, and which Project each is bound to.
func (s *Server) inventoryServices(w http.ResponseWriter, r *http.Request) {
	m := s.inventoryManager(r)
	conn, err := m.Store.Connection(m.Scope)
	if err != nil {
		s.fail(w, err)
		return
	}
	if conn.Provider == inventory.KindBuiltin || conn.Provider == "" {
		writeJSON(w, http.StatusOK, map[string]any{"services": []any{}, "provider": "builtin"})
		return
	}
	p, err := s.cmdbProvider(r.Context(), conn)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	list, err := p.ListApplicationServices(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	bound := map[string]string{}
	local, _ := m.Store.Services(m.Scope)
	for _, v := range local {
		if v.CMDBID != "" {
			bound[v.CMDBID] = v.Project
		}
	}
	type row struct {
		inventory.AppService
		Project string `json:"project,omitempty"`
	}
	out := make([]row, 0, len(list))
	for _, v := range list {
		out = append(out, row{v, bound[v.ID]})
	}
	writeJSON(w, http.StatusOK, map[string]any{"services": out, "provider": conn.Provider})
}

// POST /api/v1/inventory/import {cmdb_id, name}: make a Project from an application service in the CMDB.
func (s *Server) inventoryImport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CMDBID string `json:"cmdb_id"`
		Name   string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	setAudit(r, "inventory/service/"+in.CMDBID, "")
	if in.CMDBID == "" {
		writeErr(w, http.StatusBadRequest, "Say which application service (its id in the CMDB).")
		return
	}
	name, err := s.inventoryManager(r).ImportService(r.Context(), in.CMDBID, in.Name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"project": name})
}

// GET /api/v1/inventory/conflicts?all=1: the differences between Launchway and the CMDB that a sync left alone.
func (s *Server) inventoryConflicts(w http.ResponseWriter, r *http.Request) {
	m := s.inventoryManager(r)
	list, err := m.Store.Conflicts(m.Scope, r.URL.Query().Get("all") == "")
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conflicts": list})
}

// POST /api/v1/inventory/conflicts/{id}/resolve: the difference was dealt with (the value was changed in whichever
// system was wrong); the next sync reports it again if it is still there.
func (s *Server) inventoryConflictResolve(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	setAudit(r, "inventory/difference/"+id, "")
	m := s.inventoryManager(r)
	if err := m.Store.ResolveConflict(m.Scope, id, s.Now().UnixMilli()); err != nil {
		s.invFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
