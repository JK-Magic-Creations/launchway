package github

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jk-magic-creations/launchway/internal/forge"
)

// Repository webhooks (https://docs.github.com/en/rest/repos/webhooks): create
// POST /repos/{o}/{r}/hooks, list GET, update PATCH /hooks/{id}, test delivery
// POST /hooks/{id}/pings, remove DELETE /hooks/{id}. The token needs the
// repository's webhook administration permission.
var _ forge.HookAdmin = (*Provider)(nil)

// hookEvents maps the product's events to the host's. A tag arrives as a push of a
// tag ref, so push covers it; comments on pull requests are issue comments.
var hookEvents = map[forge.HookEvent][]string{
	forge.HookPush:        {"push"},
	forge.HookTag:         {"push"},
	forge.HookPullRequest: {"pull_request"},
	forge.HookReview:      {"pull_request_review"},
	forge.HookComment:     {"issue_comment", "pull_request_review_comment"},
	forge.HookRelease:     {"release"},
}

func eventNames(evs []forge.HookEvent) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, e := range evs {
		for _, n := range hookEvents[e] {
			if !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out
}

type apiHook struct {
	ID     int64 `json:"id"`
	Config struct {
		URL string `json:"url"`
	} `json:"config"`
}

func hookBody(spec forge.HookSpec, create bool) map[string]any {
	b := map[string]any{"active": true, "events": eventNames(spec.Events),
		"config": map[string]any{"url": spec.URL, "content_type": "json", "secret": spec.Secret, "insecure_ssl": "0"}}
	if create {
		b["name"] = "web"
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
	if _, err := p.c.Call(ctx, http.MethodGet, rp+"/hooks?per_page=100", nil, &have); err != nil {
		return forge.HookRef{}, err
	}
	for _, h := range have {
		if h.Config.URL == spec.URL {
			return p.UpdateHook(ctx, repo, forge.HookRef{ID: itoa(h.ID)}, spec)
		}
	}
	var made apiHook
	if _, err := p.c.Call(ctx, http.MethodPost, rp+"/hooks", hookBody(spec, true), &made); err != nil {
		return forge.HookRef{}, err
	}
	return forge.HookRef{ID: itoa(made.ID)}, nil
}

// UpdateHook changes the hook's address, secret and events.
func (p *Provider) UpdateHook(ctx context.Context, repo forge.Repository, ref forge.HookRef, spec forge.HookSpec) (forge.HookRef, error) {
	rp, err := p.repoPath(repo)
	if err != nil {
		return ref, err
	}
	_, err = p.c.Call(ctx, http.MethodPatch, rp+"/hooks/"+esc(ref.ID), hookBody(spec, false), nil)
	return ref, err
}

// PingHook asks the host for a test delivery.
func (p *Provider) PingHook(ctx context.Context, repo forge.Repository, ref forge.HookRef) error {
	rp, err := p.repoPath(repo)
	if err != nil {
		return err
	}
	_, err = p.c.Call(ctx, http.MethodPost, rp+"/hooks/"+esc(ref.ID)+"/pings", nil, nil)
	return err
}

// DeleteHook removes the hook; one already gone is fine.
func (p *Provider) DeleteHook(ctx context.Context, repo forge.Repository, ref forge.HookRef) error {
	rp, err := p.repoPath(repo)
	if err != nil {
		return err
	}
	_, err = p.c.Call(ctx, http.MethodDelete, rp+"/hooks/"+esc(ref.ID), nil, nil, http.StatusNotFound)
	return err
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
