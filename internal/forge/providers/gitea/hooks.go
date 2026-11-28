package gitea

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jk-magic-creations/launchway/internal/forge"
)

// Repository webhooks (the host's API: repoCreateHook, repoListHooks,
// repoEditHook, repoTestHook, repoDeleteHook under /repos/{o}/{r}/hooks). The
// token needs write access to the repository's settings.
var _ forge.HookAdmin = (*Provider)(nil)

var hookEvents = map[forge.HookEvent][]string{
	forge.HookPush:        {"push"},
	forge.HookTag:         {"create"},
	forge.HookPullRequest: {"pull_request"},
	forge.HookReview:      {"pull_request_review_approved", "pull_request_review_rejected"},
	forge.HookComment:     {"pull_request_comment", "issue_comment"},
	forge.HookRelease:     {"release"},
}

type apiHook struct {
	ID     int64 `json:"id"`
	Config struct {
		URL string `json:"url"`
	} `json:"config"`
}

func hookBody(spec forge.HookSpec, create bool) map[string]any {
	seen := map[string]bool{}
	evs := []string{}
	for _, e := range spec.Events {
		for _, n := range hookEvents[e] {
			if !seen[n] {
				seen[n] = true
				evs = append(evs, n)
			}
		}
	}
	b := map[string]any{"active": true, "events": evs, "branch_filter": "*",
		"config": map[string]string{"url": spec.URL, "content_type": "json", "secret": spec.Secret}}
	if create {
		b["type"] = "gitea"
	}
	return b
}

// CreateHook makes the hook, or re-keys the one that already has this address.
func (p *Provider) CreateHook(ctx context.Context, repo forge.Repository, spec forge.HookSpec) (forge.HookRef, error) {
	rp, err := p.repoPath(repo)
	if err != nil {
		return forge.HookRef{}, err
	}
	var have []apiHook
	if _, err := p.c.Get(ctx, rp+"/hooks?limit=50", &have); err != nil {
		return forge.HookRef{}, err
	}
	for _, h := range have {
		if h.Config.URL == spec.URL {
			return p.UpdateHook(ctx, repo, forge.HookRef{ID: strconv.FormatInt(h.ID, 10)}, spec)
		}
	}
	var made apiHook
	if _, err := p.c.Call(ctx, http.MethodPost, rp+"/hooks", hookBody(spec, true), &made); err != nil {
		return forge.HookRef{}, err
	}
	return forge.HookRef{ID: strconv.FormatInt(made.ID, 10)}, nil
}

// UpdateHook changes the hook's address, secret and events.
func (p *Provider) UpdateHook(ctx context.Context, repo forge.Repository, ref forge.HookRef, spec forge.HookSpec) (forge.HookRef, error) {
	rp, err := p.repoPath(repo)
	if err != nil {
		return ref, err
	}
	_, err = p.c.Call(ctx, http.MethodPatch, rp+"/hooks/"+ref.ID, hookBody(spec, false), nil)
	return ref, err
}

// PingHook asks the host for a test delivery.
func (p *Provider) PingHook(ctx context.Context, repo forge.Repository, ref forge.HookRef) error {
	rp, err := p.repoPath(repo)
	if err != nil {
		return err
	}
	_, err = p.c.Call(ctx, http.MethodPost, rp+"/hooks/"+ref.ID+"/tests", nil, nil)
	return err
}

// DeleteHook removes the hook; one already gone is fine.
func (p *Provider) DeleteHook(ctx context.Context, repo forge.Repository, ref forge.HookRef) error {
	rp, err := p.repoPath(repo)
	if err != nil {
		return err
	}
	_, err = p.c.Call(ctx, http.MethodDelete, rp+"/hooks/"+ref.ID, nil, nil, http.StatusNotFound)
	return err
}
