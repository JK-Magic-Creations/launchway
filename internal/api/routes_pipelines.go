package api

import "net/http"

// GET /api/v1/projects/{name}/pipelines: every pipeline file of a repository
// at the tip of a branch, for pickers and for the CLI and MCP.

// pipelineListRoutes is the route that lists a repository's pipelines.
func (s *Server) pipelineListRoutes() []route {
	return []route{{"GET /api/v1/projects/{name}/pipelines", projectRead, "", s.listPipelines}}
}

// listPipelines lists the pipeline files at the tip of ?ref= (default: the
// default branch): key, path, name, the kinds of trigger and the problem of a
// file that cannot be used. The default pipeline comes first.
func (s *Server) listPipelines(w http.ResponseWriter, r *http.Request) {
	if s.Projects == nil {
		writeErr(w, http.StatusNotFound, "no {projects} are configured")
		return
	}
	list, err := s.Projects.ListPipelines(r.Context(), r.PathValue("name"), r.URL.Query().Get("ref"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}
