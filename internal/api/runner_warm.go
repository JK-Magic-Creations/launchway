package api

import (
	"net/http"

	"github.com/jk-magic-creations/launchway/internal/engine"
)

// maxWarmImages is the most images one answer lists, whatever the Station asks.
const maxWarmImages = 100

func (s *Server) warmRoutes() []route {
	return []route{{"POST /api/runner/v1/warm", runnerOnly, "", s.warm}}
}

// warm answers a Station that keeps images ready (docs/guide/fast-start.md) with the images worth keeping:
// those the steps that wait need, and the ones its pool uses most. It changes nothing and names no credentials.
func (s *Server) warm(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Runner engine.RunnerInfo `json:"runner"`
		Limit  int               `json:"limit"`
	}
	if !decode(w, r, &in) || s.refusePools(w, r) {
		return
	}
	info := s.callerInfo(r, in.Runner)
	list, err := s.Engine.WarmImages(info, min(max(in.Limit, 0), maxWarmImages))
	if err != nil {
		s.fail(w, err)
		return
	}
	if list == nil {
		list = []engine.WarmImage{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"images": list})
}
