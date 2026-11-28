package bitbucket

import (
	"context"
	"net/http"

	"github.com/jk-magic-creations/launchway/internal/forge"
	"github.com/jk-magic-creations/launchway/internal/forge/providers/restkit"
)

// Repository webhooks (https://developer.atlassian.com/cloud/bitbucket/rest/api-group-repositories/#api-repositories-workspace-repo-slug-hooks-get):
// GET and POST /repositories/{ws}/{slug}/hooks, PUT and DELETE .../hooks/{uid}.
// The token needs the webhook permission on the repository. The host has no
// test delivery to ask for.
var _ forge.HookAdmin = (*Provider)(nil)

var hookEvents = map[forge.HookEvent][]string{
	forge.HookPush:        {"repo:push"},
	forge.HookTag:         {"repo:push"},
	forge.HookPullRequest: {"pullrequest:created", "pullrequest:updated", "pullrequest:fulfilled", "pullrequest:rejected"},
	forge.HookReview:      {"pullrequest:approved", "pullrequest:unapproved", "pullrequest:changes_request_created"},
	forge.HookComment:     {"pullrequest:comment_created"},
}

type apiHook struct {
	UUID string `json:"uuid"`
	URL  string `json:"url"`
}

func hookBody(spec forge.HookSpec) map[string]any {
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
	return map[string]any{"description": "Launchway", "url": spec.URL, "active": true, "secret": spec.Secret, "events": evs}
}

// CreateHook makes the hook, or re-keys the one that already has this address.
func (p *Provider) CreateHook(ctx context.Context, repo forge.Repository, spec forge.HookSpec) (forge.HookRef, error) {
	rp, err := p.repoPath(repo)
	if err != nil {
		return forge.HookRef{}, err
	}
	var have page[apiHook]
	if _, err := p.c.Get(ctx, rp+"/hooks?pagelen=100", &have); err != nil {
		return forge.HookRef{}, err
	}
	for _, h := range have.Values {
		if h.URL == spec.URL {
			return p.UpdateHook(ctx, repo, forge.HookRef{ID: h.UUID}, spec)
		}
	}
	var made apiHook
	if _, err := p.c.Call(ctx, http.MethodPost, rp+"/hooks", hookBody(spec), &made); err != nil {
		return forge.HookRef{}, err
	}
	return forge.HookRef{ID: made.UUID}, nil
}

// UpdateHook changes the hook's address, secret and events.
func (p *Provider) UpdateHook(ctx context.Context, repo forge.Repository, ref forge.HookRef, spec forge.HookSpec) (forge.HookRef, error) {
	rp, err := p.repoPath(repo)
	if err != nil {
		return ref, err
	}
	_, err = p.c.Call(ctx, http.MethodPut, rp+"/hooks/"+restkit.Esc(ref.ID), hookBody(spec), nil)
	return ref, err
}

// PingHook: the host has no test delivery.
func (p *Provider) PingHook(context.Context, forge.Repository, forge.HookRef) error {
	return forge.ErrNoPing
}

// DeleteHook removes the hook; one already gone is fine.
func (p *Provider) DeleteHook(ctx context.Context, repo forge.Repository, ref forge.HookRef) error {
	rp, err := p.repoPath(repo)
	if err != nil {
		return err
	}
	_, err = p.c.Call(ctx, http.MethodDelete, rp+"/hooks/"+restkit.Esc(ref.ID), nil, nil, http.StatusNotFound)
	return err
}
