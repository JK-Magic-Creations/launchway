package argocd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/deploy"
	"github.com/jk-magic-creations/launchway/internal/engine"
)

// A MIXED RENDER is a sync whose GitOps source is at a revision that holds THIS
// deployment's values commit while another source (the chart) was synced at
// something other than the revision the deployment intended: the new values
// rendered by the wrong chart. A sync whose GitOps revision does not hold the
// values commit finished before the values existed, so it cannot have rendered
// them: it is an earlier, consistent state, and the application has simply not
// synced this deployment yet. It is never called mixed.

// mixedSources lists the pinned sources the application's last recorded sync
// rendered at something other than the intended revision, and the revisions a
// corrective sync must ask for. It judges only a sync that includes commit (the
// deployment's values commit). A sync known not to include it is not judged; one
// that cannot be compared (the revision is unknown to Git) is judged, since it
// cannot be shown to be earlier.
func (a *Agent) mixedSources(ctx context.Context, job *engine.Job, app map[string]any, pins []pinned, commit string) (wrong []string, revisions []any) {
	d := job.Deploy
	revs, _ := mapOf(mapOf(app, "status"), "sync")["revisions"].([]any)
	revisions = make([]any, len(liveSources(app)))
	for i := range revisions {
		revisions[i] = ""
	}
	for _, p := range pins {
		// Only a pinned source can be compared with what was synced: a chart
		// version, or a commit. A branch name resolves to a commit by itself.
		if p.Revision == "" || p.Index >= len(revs) || (p.Chart == "" && !isSHA(p.Revision)) {
			continue
		}
		if got, _ := revs[p.Index].(string); got != "" && got != p.Revision && !strings.HasPrefix(p.Revision, got) {
			wrong = append(wrong, fmt.Sprintf("source %d was synced at %s, the deployment wants %s", p.Index, got, p.Revision))
			revisions[p.Index] = p.Revision
		}
	}
	if len(wrong) == 0 || commit == "" {
		return wrong, revisions
	}
	repo, rc, unlock, err := a.repo(ctx, job.Project, d.Repo, d.Branch, func(string, ...any) {})
	if err != nil {
		return wrong, revisions
	}
	defer unlock()
	st := deploy.ReduceApplication(app, deploy.Spec{Health: "application"}, rc.ArgoCDURL,
		func(rev string) (bool, error) { return repo.Contains(ctx, commit, rev) })
	if st.Contains != nil && !*st.Contains {
		return nil, nil
	}
	return wrong, revisions
}

// verifyPair checks, after the sync, that every source was rendered at what the
// deployment intended. A sync of this deployment's values that ran with a mixed
// set is reported plainly and followed by a corrective sync. Where the runner
// may not request one (sync.request: never, or no right to patch the
// Application) the step says so and keeps waiting, for as long as the pin wait
// lasts, for the controller's own sync with the intended set; it never reports
// success while the last sync is mixed.
func (a *Agent) verifyPair(ctx context.Context, job *engine.Job, pins []pinned, commit string, log func(string, ...any)) (string, error) {
	d := job.Deploy
	cl, _, err := a.cluster(d.Target)
	if err != nil {
		return "", nil
	}
	deadline := time.Now().Add(a.pairTimeout())
	said, denied := false, ""
	for {
		app, err := cl.Application(ctx, d.Application)
		if err != nil || app == nil {
			return "", nil
		}
		if mm := mismatch(app, pins); len(mm) > 0 {
			return "", fmt.Errorf("the application's spec no longer shows the new chart pin (%s): something changed it back. Not syncing a mixed set", strings.Join(mm, "; "))
		}
		wrong, revisions := a.mixedSources(ctx, job, app, pins, commit)
		if len(wrong) == 0 {
			if said {
				log("%s was synced with the sources this deployment intended", d.Application)
			}
			return "", nil
		}
		what := strings.Join(wrong, "; ")
		if d.Sync.Request != "never" && denied == "" {
			if !said {
				log("MIXED RENDER: a sync of %s ran with a set of sources that is not the one this deployment intended (%s). Asking for a corrective sync", d.Application, what)
				said = true
			}
			meta, _ := app["metadata"].(map[string]any)
			rv, _ := meta["resourceVersion"].(string)
			err := cl.Sync(ctx, d.Application, rv, map[string]any{"prune": d.Sync.Prune, "revisions": revisions}, "Launchway deployment "+d.Deployment+": corrective sync after a mixed render")
			switch {
			case err == nil, errors.Is(err, errConflict):
				return "; a mixed render was found (" + what + ") and a corrective sync was requested", nil
			case errors.Is(err, ErrNoPatchRight):
				denied = err.Error()
				said = false // say the waiting, below
			default:
				return "", fmt.Errorf("a mixed render happened (%s) and the corrective sync could not be requested: %v", what, err)
			}
		}
		why := "sync.request: never"
		if denied != "" {
			why = denied
		}
		if !said {
			said = true
			log("MIXED RENDER: a sync of %s ran with a set of sources that is not the one this deployment intended (%s). Launchway does not ask for the corrective sync (%s). The application's spec already holds the intended sources, so Argo CD's own sync is expected to render them: waiting up to %s for a sync with exactly the intended sources; to hurry it, %s or sync %s",
				d.Application, what, why, a.pairTimeout(), howToRefresh(d.Application), d.Application)
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("a mixed render happened (%s) and no sync with the intended sources arrived within %s. Launchway does not ask for the corrective sync (%s), and Argo CD did not sync %s by itself. "+
				"%s, or sync %s with the intended sources (or fix why it does not sync), then run the deploy step again", what, a.pairTimeout(), why, d.Application, howToRefresh(d.Application), d.Application)
		}
		if err := sleepCtx(ctx, a.pairEvery()); err != nil {
			return "", err
		}
	}
}
