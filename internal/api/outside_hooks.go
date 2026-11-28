package api

// The webhooks Launchway makes on outside Git hosts (docs/guide/outside-host-webhooks.md): their status for a
// connection and for a Flight, and the one action a person may ask for, to make a Flight's webhook again or to change
// its secret now. Making, proving, changing and removing a webhook is otherwise automatic (internal/forge/hosts).

import (
	"context"
	"net/http"
	"time"

	"github.com/jk-magic-creations/launchway/internal/forge"
	"github.com/jk-magic-creations/launchway/internal/forge/hosts"
)

func (s *Server) listOutsideHooks(w http.ResponseWriter, r *http.Request) {
	if !s.hostsOn(w) {
		return
	}
	hs, err := s.Hosts.Hooks(r.Context(), r.PathValue("name"))
	if err != nil {
		s.failHosts(w, err)
		return
	}
	writeJSON(w, http.StatusOK, forge.Page[hosts.HookStatus]{Items: hs})
}

func (s *Server) setupOutsideHook(w http.ResponseWriter, r *http.Request) {
	if !s.hostsOn(w) {
		return
	}
	var in struct {
		Rekey bool `json:"rekey"`
	}
	if !decode(w, r, &in) {
		return
	}
	name := r.PathValue("name")
	setAudit(r, name, "")
	st, err := s.Hosts.SetupFlightHook(r.Context(), name, in.Rekey)
	if err != nil {
		s.failHosts(w, err)
		return
	}
	what := "made again"
	if in.Rekey {
		what = "secret changed"
	}
	setAudit(r, name, what+": "+st.State+" ("+st.Mode+")")
	writeJSON(w, http.StatusOK, st)
}

// outsideHookEvery is how often the watcher looks after the hooks: makes the missing, changes the old, removes the
// unused.
const outsideHookEvery = time.Hour

// StartOutsideHooks runs the care of webhooks until ctx ends.
func (s *Server) StartOutsideHooks(ctx context.Context) {
	if s.Hosts == nil {
		return
	}
	s.Hosts.SetHookSealer(outsideHookBox{s})
	go func() {
		t := time.NewTicker(outsideHookEvery)
		defer t.Stop()
		first := time.After(30 * time.Second) // a connection made before webhooks were made is looked after soon after the start
		for {
			select {
			case <-ctx.Done():
				return
			case <-first:
			case <-t.C:
			}
			if n, err := s.Hosts.ReconcileHooks(ctx, 0); err != nil {
				s.Log.Warn("looking after the webhooks on outside hosts", "err", err)
			} else if n > 0 {
				s.Log.Info("webhooks on outside hosts looked after", "changed", n)
			}
		}
	}()
}

// outsideHookBox seals the secrets of the webhooks through the server's secret store, which is opened when first
// needed and may have no root key (then no hook is made, and the status says so).
type outsideHookBox struct{ s *Server }

func (b outsideHookBox) Enabled() bool {
	svc, err := b.s.secretStore()
	return err == nil && svc.OutsideHooks().Enabled()
}

func (b outsideHookBox) Seal(ctx context.Context, row string, plain []byte) (string, error) {
	svc, err := b.s.secretStore()
	if err != nil {
		return "", err
	}
	return svc.OutsideHooks().Seal(ctx, row, plain)
}

func (b outsideHookBox) Open(ctx context.Context, row, stored string) ([]byte, error) {
	svc, err := b.s.secretStore()
	if err != nil {
		return nil, err
	}
	return svc.OutsideHooks().Open(ctx, row, stored)
}
