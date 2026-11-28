package api

// The live channel of Home: small change notices over the same server-sent events the run page uses
// (GET /api/v1/stream?notices=1). A notice says only that something changed, never the thing itself: the open page
// fetches again the one widget the notice concerns, with the person's own rights. Notices are filtered by what the
// person may read, and the number of open channels is bounded for each person and for the server.

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/hub"
)

// The most notice channels one person, and the whole server, may hold open. A browser that asks for more is told to
// wait and falls back to reading now and then.
const (
	noticesPerPerson = 6
	noticesPerServer = 2000
)

// Notice is one change notice. Topic is run (a Flight started, moved or finished), clearance (a Clearance began or
// stopped waiting) or launch (a Launch changed state).
type Notice struct {
	Topic   string `json:"topic"`
	RunID   string `json:"run_id"`
	Project string `json:"project"`
	// State is the Flight's status, or the Launch's phase.
	State string `json:"state,omitempty"`
	// Waiting is how many Clearances the Flight waits for, for run and clearance notices.
	Waiting int `json:"waiting,omitempty"`
}

type noticeCounts struct {
	mu     sync.Mutex
	person map[string]int
	total  int
}

var noticeStates sync.Map // *Server → *noticeCounts

func (s *Server) notices() *noticeCounts {
	v, _ := noticeStates.LoadOrStore(s, &noticeCounts{person: map[string]int{}})
	return v.(*noticeCounts)
}

// take reserves a place for one more channel of a person; the caller calls the returned function when it closes.
func (n *noticeCounts) take(user string, perPerson, perServer int) (release func(), ok bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.person[user] >= perPerson || n.total >= perServer {
		return nil, false
	}
	n.person[user]++
	n.total++
	var once sync.Once
	return func() {
		once.Do(func() {
			n.mu.Lock()
			defer n.mu.Unlock()
			if n.person[user]--; n.person[user] <= 0 {
				delete(n.person, user)
			}
			n.total--
		})
	}, true
}

// noticeOf turns a hub message into a notice, and says whether the person may have it. last remembers, for each
// Flight, whether it waited for a Clearance, so a clearance notice is sent when that changes.
func (s *Server) noticeOf(id *identity, m hub.Message, last map[string]int) []Notice {
	switch d := m.Data.(type) {
	case *engine.RunSummary:
		if !s.authorize(id, auth.Read, d.Project) {
			return nil
		}
		out := []Notice{{Topic: "run", RunID: d.ID, Project: d.Project, State: string(d.Status), Waiting: len(d.Waiting)}}
		if prev, was := last[d.ID]; len(d.Waiting) != prev || (!was && len(d.Waiting) > 0) {
			out = append(out, Notice{Topic: "clearance", RunID: d.ID, Project: d.Project, Waiting: len(d.Waiting)})
		}
		if d.Status.Terminal() {
			delete(last, d.ID)
		} else {
			if len(last) > 4096 {
				clear(last)
			}
			last[d.ID] = len(d.Waiting)
		}
		return out
	case engine.DeploymentView:
		if !s.authorize(id, auth.Read, d.Project) {
			return nil
		}
		return []Notice{{Topic: "launch", RunID: d.RunID, Project: d.Project, State: d.Phase}}
	}
	return nil
}

// noticeStream serves ?notices=1 of the live stream.
func (s *Server) noticeStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming is not supported")
		return
	}
	id := identityFrom(r)
	who := id.User
	if who == "" { // sign-in is off: everyone is the same user, so the limit is for the address
		who, _, _ = net.SplitHostPort(r.RemoteAddr)
		who = "addr:" + who
	}
	release, ok := s.notices().take(who, noticesPerPerson, noticesPerServer)
	if !ok {
		w.Header().Set("Retry-After", "30")
		writeErr(w, http.StatusTooManyRequests, "too many live channels are open; the page reads again now and then instead")
		return
	}
	defer release()
	ctx, cancel := s.longLived(r)
	defer cancel()
	ch, stop := s.Engine.Hub().Subscribe(func(m hub.Message) bool { return m.Type == "run" || m.Type == "deployment" })
	defer stop()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	fmt.Fprint(w, "retry: 2000\n: connected\n\n")
	flusher.Flush()
	ping := time.NewTicker(s.StreamPing)
	defer ping.Stop()
	last := map[string]int{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
			if s.Auth != nil {
				again, err := s.identify(r, false) // an open page is not activity
				if err != nil || again == nil {
					return
				}
				id = again
			}
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case m, ok := <-ch:
			if !ok {
				return // fell behind; the page reconnects and reads again
			}
			for _, n := range s.noticeOf(id, m, last) {
				data, err := json.Marshal(n)
				if err != nil {
					continue
				}
				fmt.Fprintf(w, "event: notice\ndata: %s\n\n", data)
			}
			flusher.Flush()
		}
	}
}
