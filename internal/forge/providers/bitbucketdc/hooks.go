package bitbucketdc

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jk-magic-creations/launchway/internal/forge"
)

// Repository webhooks (the install's REST API: GET and POST
// /rest/api/latest/projects/{key}/repos/{slug}/webhooks, PUT and DELETE
// .../webhooks/{id}). The token needs repository admin permission. The host has
// no test delivery to ask for.
var _ forge.HookAdmin = (*Provider)(nil)

var hookEvents = map[forge.HookEvent][]string{
	forge.HookPush:        {"repo:refs_changed"},
	forge.HookTag:         {"repo:refs_changed"},
	forge.HookPullRequest: {"pr:opened", "pr:modified", "pr:merged", "pr:declined", "pr:from_ref_updated"},
	forge.HookReview:      {"pr:reviewer:approved", "pr:reviewer:needs_work", "pr:reviewer:unapproved"},
	forge.HookComment:     {"pr:comment:added"},
}

type apiHook struct {
	ID  int64  `json:"id"`
	URL string `json:"url"`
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
	return map[string]any{"name": "Launchway", "url": spec.URL, "active": true, "events": evs, "configuration": map[string]string{"secret": spec.Secret}}
}

// CreateHook makes the hook, or re-keys the one that already has this address.
func (p *Provider) CreateHook(ctx context.Context, repo forge.Repository, spec forge.HookSpec) (forge.HookRef, error) {
	rp, err := p.repoPath(repo)
	if err != nil {
		return forge.HookRef{}, err
	}
	var have page[apiHook]
	if _, err := p.c.Get(ctx, rp+"/webhooks?limit=100", &have); err != nil {
		return forge.HookRef{}, err
	}
	for _, h := range have.Values {
		if h.URL == spec.URL {
			return p.UpdateHook(ctx, repo, forge.HookRef{ID: strconv.FormatInt(h.ID, 10)}, spec)
		}
	}
	var made apiHook
	if _, err := p.c.Call(ctx, http.MethodPost, rp+"/webhooks", hookBody(spec), &made); err != nil {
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
	_, err = p.c.Call(ctx, http.MethodPut, rp+"/webhooks/"+ref.ID, hookBody(spec), nil)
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
	_, err = p.c.Call(ctx, http.MethodDelete, rp+"/webhooks/"+ref.ID, nil, nil, http.StatusNotFound)
	return err
}
