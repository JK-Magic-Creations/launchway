package gitlab

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jk-magic-creations/launchway/internal/forge"
)

// Project webhooks (https://docs.gitlab.com/api/project_webhooks/): POST,
// GET, PUT and DELETE /projects/:id/hooks and the test call
// POST /projects/:id/hooks/:hook_id/test/:trigger. The token needs the Maintainer
// role on the project (and the api scope).
var _ forge.HookAdmin = (*Provider)(nil)

type apiHook struct {
	ID  int64  `json:"id"`
	URL string `json:"url"`
}

func hookBody(spec forge.HookSpec) map[string]any {
	b := map[string]any{"url": spec.URL, "token": spec.Secret, "enable_ssl_verification": true,
		"push_events": false, "tag_push_events": false, "merge_requests_events": false, "note_events": false, "releases_events": false}
	for _, e := range spec.Events {
		switch e {
		case forge.HookPush:
			b["push_events"] = true
		case forge.HookTag:
			b["tag_push_events"] = true
		case forge.HookPullRequest, forge.HookReview:
			// An approval arrives as a merge request event.
			b["merge_requests_events"] = true
		case forge.HookComment:
			b["note_events"] = true
		case forge.HookRelease:
			b["releases_events"] = true
		}
	}
	return b
}

// CreateHook makes the hook, or re-keys the one that already has this address.
func (p *Provider) CreateHook(ctx context.Context, repo forge.Repository, spec forge.HookSpec) (forge.HookRef, error) {
	pp, err := p.projectPath(repo)
	if err != nil {
		return forge.HookRef{}, err
	}
	var have []apiHook
	if _, err := p.c.Get(ctx, pp+"/hooks?per_page=100", &have); err != nil {
		return forge.HookRef{}, err
	}
	for _, h := range have {
		if h.URL == spec.URL {
			return p.UpdateHook(ctx, repo, forge.HookRef{ID: strconv.FormatInt(h.ID, 10)}, spec)
		}
	}
	var made apiHook
	if _, err := p.c.Call(ctx, http.MethodPost, pp+"/hooks", hookBody(spec), &made); err != nil {
		return forge.HookRef{}, err
	}
	return forge.HookRef{ID: strconv.FormatInt(made.ID, 10)}, nil
}

// UpdateHook changes the hook's address, secret and events.
func (p *Provider) UpdateHook(ctx context.Context, repo forge.Repository, ref forge.HookRef, spec forge.HookSpec) (forge.HookRef, error) {
	pp, err := p.projectPath(repo)
	if err != nil {
		return ref, err
	}
	_, err = p.c.Call(ctx, http.MethodPut, pp+"/hooks/"+ref.ID, hookBody(spec), nil)
	return ref, err
}

// PingHook asks the host for a test push delivery.
func (p *Provider) PingHook(ctx context.Context, repo forge.Repository, ref forge.HookRef) error {
	pp, err := p.projectPath(repo)
	if err != nil {
		return err
	}
	_, err = p.c.Call(ctx, http.MethodPost, pp+"/hooks/"+ref.ID+"/test/push_events", nil, nil)
	return err
}

// DeleteHook removes the hook; one already gone is fine.
func (p *Provider) DeleteHook(ctx context.Context, repo forge.Repository, ref forge.HookRef) error {
	pp, err := p.projectPath(repo)
	if err != nil {
		return err
	}
	_, err = p.c.Call(ctx, http.MethodDelete, pp+"/hooks/"+ref.ID, nil, nil, http.StatusNotFound)
	return err
}
