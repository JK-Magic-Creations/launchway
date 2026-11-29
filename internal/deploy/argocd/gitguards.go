package argocd

import (
	"context"
	"errors"
	"fmt"

	"github.com/jk-magic-creations/launchway/internal/deploy/gitops"
	"github.com/jk-magic-creations/launchway/internal/engine"
)

// gitUnavailable makes a failure to reach the Git server (it may be
// restarting, because the deploy is of the Git host itself) an
// ErrUnavailable, so the runner waits and tries the action again. Doing an
// action again is safe: a commit already made is found by its trailer. After
// GitRetries failures in a row for the same action it is a plain failure, so
// a server that never answers is not waited for until the step's deadline.
// Any other error is returned as it is.
func (a *Agent) gitUnavailable(ctx context.Context, job *engine.Job, err error) error {
	key := job.Deploy.Action + "\x00" + job.Deploy.Deployment
	if err == nil || !errors.Is(err, gitops.ErrTransport) {
		a.gitFails.Delete(key)
		return err
	}
	if errors.Is(err, ErrUnavailable) {
		return err
	}
	limit := a.GitRetries
	if limit <= 0 {
		limit = 30
	}
	n := 1
	if v, ok := a.gitFails.Load(key); ok {
		n = v.(int) + 1
	} else {
		// The count lives as long as the action's context: when the action
		// ends (done, failed, canceled, its lease lost) the entry goes, so
		// the map cannot grow in a long-lived runner.
		context.AfterFunc(ctx, func() { a.gitFails.Delete(key) })
	}
	if n >= limit {
		a.gitFails.Delete(key)
		return fmt.Errorf("the Git server could not be reached %d times in a row; giving up (change the deploy runner's retries, or run the step again): %v", n, err)
	}
	a.gitFails.Store(key, n)
	return fmt.Errorf("%w: %w", ErrUnavailable, err)
}

// checkRevertable refuses to revert commits that touched a file this job's
// project may not change for this job's environment. A revert carries no
// changes of its own to check, so the files of the commit it undoes are
// checked instead: a commit found by trailer must still be one this step may
// write. Nothing is read or reverted when it refuses.
func (a *Agent) checkRevertable(ctx context.Context, repo *gitops.Repo, job *engine.Job, commit string) error {
	d := job.Deploy
	rc, ok := a.Config.Repos[d.Repo]
	if !ok {
		return fmt.Errorf("repository %s is not in this deploy runner's configuration (deploy.repos)", d.Repo)
	}
	files, err := repo.CommitFiles(ctx, commit)
	if err != nil {
		return fmt.Errorf("reading the files of %s to check what may be reverted: %w", short(commit), err)
	}
	for _, f := range files {
		if !rc.FileAllowedIn(job.Project, d.Environment, f) {
			return fmt.Errorf("project %s may not change %s in repository %s for environment %q, so it may not revert %s, which changed it (see deploy.repos.%s.paths)",
				job.Project, f, d.Repo, d.Environment, short(commit), d.Repo)
		}
	}
	return nil
}

// checkPinRevertable checks, before the first revert is pushed, the pin
// commit that revertPin will revert after it, so that a refusal never leaves
// half of a rollback in Git. Nothing to check when the deployment made no pin
// commit or writes back by pull request.
func (a *Agent) checkPinRevertable(ctx context.Context, repo *gitops.Repo, job *engine.Job) error {
	d := job.Deploy
	if d.WriteBack != nil && d.WriteBack.Mode == engine.WriteBackPullRequest {
		return nil
	}
	pin, err := repo.Find(ctx, d.Deployment+"-pin")
	if err != nil || pin == "" {
		return err
	}
	return a.checkRevertable(ctx, repo, job, pin)
}
