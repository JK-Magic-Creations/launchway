package api

import (
	"context"
	"net/http"
	"time"
)

// info is public. With sign-in on it says only what is needed to sign in.
// The schema versions (this build's, and the database's) are included, so
// that an upgrade or its rollback can be checked; the database's is left
// out if it cannot be read.
func (s *Server) info(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"version": s.Version}
	if s.baseScope(r) != s.Engine.LiveScope() {
		// The installation's own details (its schema, which servers are connected, who administers it) are not an
		// Organization's to see.
		writeJSON(w, http.StatusOK, out)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if schema, err := s.Engine.Schema(ctx); err == nil {
		out["schema"] = schema
	} else {
		out["schema"] = map[string]int{"code": schema.Code}
	}
	if why := s.Engine.PipelineModeBlockers(); len(why) > 0 {
		// Several pipelines in one repository are off: say which connections of the database role keep them off.
		out["several_pipelines"] = map[string]any{"on": false, "blocked_by": why}
	}
	if s.Auth != nil {
		s.localInfo(out)
	} else {
		out["auth_mode"], out["actor"], out["projects"] = "none", s.Actor, len(s.projects())
		s.addSignInOff(out)
	}
	writeJSON(w, http.StatusOK, out)
}
