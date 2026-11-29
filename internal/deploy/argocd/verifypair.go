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
// deployment's values commit while another source (the chart) is at something
// other than the revision the deployment intended: the new values rendered by
// the wrong chart. Argo CD keeps two records, and both are judged:
//
//   - status.sync.revisions is the LAST COMPARISON of the application with Git
//     (what the controller would render now). It lags behind the spec: right
//     after the pin changes it still shows the revisions of the earlier comparison.
//   - status.operationState.syncResult.revisions is what the LAST SYNC OPERATION
//     really applied; it is judged only when that operation Succeeded.
//
// A record whose GitOps revision does not hold the values commit was made before
// the values existed, so it cannot have rendered them: it is an earlier, consistent
// state, and the application has only not synced this deployment yet. A record
// whose GitOps revision the runner cannot resolve in Git (the Git host is
// restarting, the commit was pruned) is not judged yet either.

// mixedFinding is what mixedSources found.
type mixedFinding struct {
	wrong      []string // the sources rendered off the intended revision, judged
	revisions  []any    // the revisions a corrective sync asks for
	unresolved bool     // a record could not be judged: its GitOps revision is unknown to Git
}

// mixedSources judges the comparison and the last applied sync against the intended pins.
func (a *Agent) mixedSources(ctx context.Context, job *engine.Job, app map[string]any, pins []pinned, commit string) mixedFinding {
	d := job.Deploy
	status := mapOf(app, "status")
	records := []struct {
		what string
		revs []any
	}{{"compared", listOf(mapOf(status, "sync"), "revisions")}}
	if op := mapOf(status, "operationState"); op != nil && op["phase"] == "Succeeded" {
		records = append(records, struct {
			what string
			revs []any
		}{"applied", listOf(mapOf(op, "syncResult"), "revisions")})
	}
	var f mixedFinding
	f.revisions = make([]any, len(liveSources(app)))
	for i := range f.revisions {
		f.revisions[i] = ""
	}
	type off struct {
		what string
		msg  []string
		revs []any // the corrective sync's revisions
		seen []any // the record's own revisions
	}
	var offs []off
	for _, r := range records {
		o := off{what: r.what, seen: r.revs, revs: make([]any, len(f.revisions))}
		for i := range o.revs {
			o.revs[i] = ""
		}
		for _, p := range pins {
			// Only a pinned source can be compared with what was synced: a chart
			// version, or a commit. A branch name resolves to a commit by itself.
			if p.Revision == "" || p.Index >= len(r.revs) || (p.Chart == "" && !isSHA(p.Revision)) {
				continue
			}
			if got, _ := r.revs[p.Index].(string); got != "" && got != p.Revision && !strings.HasPrefix(p.Revision, got) {
				o.msg = append(o.msg, fmt.Sprintf("source %d was %s at %s, the deployment wants %s", p.Index, r.what, got, p.Revision))
				o.revs[p.Index] = p.Revision
			}
		}
		if len(o.msg) > 0 {
			offs = append(offs, o)
		}
	}
	if len(offs) == 0 || commit == "" {
		return f
	}
	repo, rc, unlock, err := a.repo(ctx, job.Project, d.Repo, d.Branch, func(string, ...any) {})
	if err != nil {
		f.unresolved = true
		return f
	}
	defer unlock()
	for _, o := range offs {
		// The GitOps source's revision in this record, found as the watch finds it.
		rec := map[string]any{"status": map[string]any{"sync": map[string]any{"revisions": o.seen}}, "spec": app["spec"]}
		st := deploy.ReduceApplication(rec, deploy.Spec{Health: "application"}, rc.ArgoCDURL,
			func(rev string) (bool, error) { return repo.Contains(ctx, commit, rev) })
		switch {
		case st.Contains == nil:
			f.unresolved = true
		case *st.Contains:
			f.wrong = append(f.wrong, o.msg...)
			for i, r := range o.revs {
				if r != "" {
					f.revisions[i] = r
				}
			}
		}
	}
	return f
}

// verifyPair checks, after the values are written, that the application's last
// comparison and its last applied sync (see above) did not render this
// deployment's values with other sources than the intended ones. A mixed render
// is reported plainly and, where the runner may sync, followed by a corrective
// sync. Where it may not (sync.request: never, or no right to patch the
// Application) the step says so, asks for a hard refresh where it may, and keeps
// waiting, for as long as the pin wait lasts, for Argo CD's own sync with the
// intended sources; it fails at the deadline, naming what an operator can do.
// A record it cannot judge yet (its GitOps revision is unknown to Git) is looked
// at again each round and, at the deadline, left to the watch. This check only
// reports early; the verdict that ends a deployment (deploy.Evaluate) separately
// requires the compared chart pin to be the one the application asks for.
func (a *Agent) verifyPair(ctx context.Context, job *engine.Job, pins []pinned, commit string, log func(string, ...any)) (string, error) {
	d := job.Deploy
	cl, t, err := a.cluster(d.Target)
	if err != nil {
		return "", nil
	}
	deadline := time.Now().Add(a.pairTimeout())
	said, denied, unresolvedSaid, askedBefore := false, "", false, 0
	defer a.refresh.forget("mixed:" + d.Deployment)
	for {
		app, err := cl.Application(ctx, d.Application)
		if err != nil || app == nil {
			return "", nil
		}
		if mm := mismatch(app, pins); len(mm) > 0 {
			return "", fmt.Errorf("the application's spec no longer shows the new chart pin (%s): something changed it back. Not syncing a mixed set", strings.Join(mm, "; "))
		}
		found := a.mixedSources(ctx, job, app, pins, commit)
		wrong, revisions := found.wrong, found.revisions
		if len(wrong) == 0 && found.unresolved {
			// Not judged yet: the watch requires the values commit to be in the synced revision, so
			// nothing passes on this; look again (each look fetches again) until the deadline.
			if !unresolvedSaid {
				unresolvedSaid = true
				log("Cannot tell yet which sources %s was last synced with: its synced GitOps revision is not known to Git here (the Git host may be restarting). Looking again", d.Application)
			}
			if time.Now().After(deadline) {
				log("Still cannot resolve the synced revision of %s; the deployment's watch decides", d.Application)
				return "", nil
			}
			if err := sleepCtx(ctx, a.pairEvery()); err != nil {
				return "", err
			}
			continue
		}
		if len(wrong) == 0 {
			if said {
				log("%s was synced with the sources this deployment intended", d.Application)
			}
			return "", nil
		}
		what := strings.Join(wrong, "; ")
		if d.Sync.Request != "never" && denied == "" {
			if !said {
				log("MIXED RENDER: a sync of %s rendered a set of sources that is not the one this deployment intended (%s). Asking for a corrective sync", d.Application, what)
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
			log("MIXED RENDER: a sync of %s rendered a set of sources that is not the one this deployment intended (%s). Launchway does not ask for the corrective sync (%s). The application's spec already holds the intended sources, so Argo CD's own sync is expected to render them: waiting up to %s for a sync with exactly the intended sources; to hurry it, %s or sync %s",
				d.Application, what, why, a.pairTimeout(), howToRefresh(d.Application), d.Application)
		}
		if t.asksRefresh(d.Sync) {
			// Not a sync: a comparison older than the spec is the usual reason a mixed state stays. refresh.try is
			// throttled (it asks again only after a growing pause), and a line is logged for each NEW ask only.
			if n, deniedRefresh, _ := a.refresh.try(ctx, cl, "mixed:"+d.Deployment, d.Application, a.refreshFirst()); !deniedRefresh && n > askedBefore {
				askedBefore = n
				log("Asked Argo CD to refresh %s (hard, which syncs nothing) so that it compares the application again", d.Application)
			}
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("a mixed render happened (%s) and no sync with the intended sources arrived within %s. Launchway does not ask for the corrective sync (%s), and Argo CD did not sync %s by itself. "+
				"You can %s, or sync %s with the intended sources (or fix why it does not sync), then run the deploy step again", what, a.pairTimeout(), why, d.Application, howToRefresh(d.Application), d.Application)
		}
		if err := sleepCtx(ctx, a.pairEvery()); err != nil {
			return "", err
		}
	}
}
