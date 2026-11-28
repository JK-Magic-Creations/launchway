package azuredevops

import (
	"context"
	"net/http"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/forge"
	"github.com/jk-magic-creations/launchway/internal/forge/providers/restkit"
)

// Service hook subscriptions
// (https://learn.microsoft.com/en-us/rest/api/azure/devops/hooks/subscriptions):
// one subscription per event type, made with POST {organization}/_apis/hooks/subscriptions,
// listed with GET and removed with DELETE .../{id}. The web hooks consumer sends
// the secret as the password of HTTP Basic, which Verify accepts. The token needs
// the Service Hooks (read, write and manage) scope. The host has no signature of
// the body and no test delivery to ask for here. A re-key replaces the subscriptions.
var _ forge.HookAdmin = (*Provider)(nil)

var hookEvents = map[forge.HookEvent][]string{
	forge.HookPush:        {"git.push"},
	forge.HookTag:         {"git.push"},
	forge.HookPullRequest: {"git.pullrequest.created", "git.pullrequest.updated", "git.pullrequest.merged"},
	forge.HookReview:      {"git.pullrequest.updated"},
	forge.HookComment:     {"ms.vss-code.git-pullrequest-comment-event"},
}

type apiSub struct {
	ID              string            `json:"id"`
	EventType       string            `json:"eventType"`
	PublisherInputs map[string]string `json:"publisherInputs"`
	ConsumerInputs  map[string]string `json:"consumerInputs"`
}

func (p *Provider) subsPath(org string) string {
	return p.orgPath(org) + "/_apis/hooks/subscriptions" + qs()
}

func (p *Provider) repoIDs(ctx context.Context, repo forge.Repository) (org, repoID, projectID string, err error) {
	org, _, _, err = p.split(repo.Path)
	if err != nil {
		return
	}
	rp, err := p.repoPath(repo)
	if err != nil {
		return
	}
	var r apiRepo
	if _, err = p.c.Get(ctx, rp+qs(), &r); err != nil {
		return
	}
	return org, r.ID, r.Project.ID, nil
}

// CreateHook makes one subscription for each event type not yet present with this address.
func (p *Provider) CreateHook(ctx context.Context, repo forge.Repository, spec forge.HookSpec) (forge.HookRef, error) {
	org, repoID, projectID, err := p.repoIDs(ctx, repo)
	if err != nil {
		return forge.HookRef{}, err
	}
	var have page[apiSub]
	if _, err := p.c.Get(ctx, p.subsPath(org), &have); err != nil {
		return forge.HookRef{}, err
	}
	var ids []string
	for _, s := range have.Value {
		if s.ConsumerInputs["url"] == spec.URL && s.PublisherInputs["repository"] == repoID {
			// Re-made with the new secret below.
			if err := p.deleteSub(ctx, org, s.ID); err != nil {
				return forge.HookRef{}, err
			}
		}
	}
	seen := map[string]bool{}
	for _, e := range spec.Events {
		for _, t := range hookEvents[e] {
			if seen[t] {
				continue
			}
			seen[t] = true
			body := map[string]any{"publisherId": "tfs", "eventType": t, "resourceVersion": "1.0",
				"consumerId": "webHooks", "consumerActionId": "httpRequest",
				"publisherInputs": map[string]string{"projectId": projectID, "repository": repoID},
				"consumerInputs":  map[string]string{"url": spec.URL, "basicAuthUsername": "launchway", "basicAuthPassword": spec.Secret}}
			var made apiSub
			if _, err := p.c.Call(ctx, http.MethodPost, p.subsPath(org), body, &made); err != nil {
				// Do not leave half a set behind.
				for _, id := range ids {
					_ = p.deleteSub(ctx, org, id)
				}
				return forge.HookRef{}, err
			}
			ids = append(ids, made.ID)
		}
	}
	if len(ids) == 0 {
		return forge.HookRef{}, forge.ErrInvalid
	}
	return forge.HookRef{ID: ids[0], Extra: strings.Join(ids, ",")}, nil
}

func (p *Provider) deleteSub(ctx context.Context, org, id string) error {
	_, err := p.c.Call(ctx, http.MethodDelete, p.orgPath(org)+"/_apis/hooks/subscriptions/"+restkit.Esc(id)+qs(), nil, nil, http.StatusNotFound)
	return err
}

// UpdateHook replaces the subscriptions (a subscription's secret is not read back or patched).
func (p *Provider) UpdateHook(ctx context.Context, repo forge.Repository, ref forge.HookRef, spec forge.HookSpec) (forge.HookRef, error) {
	org, _, _, err := p.repoIDs(ctx, repo)
	if err != nil {
		return ref, err
	}
	for _, id := range strings.Split(ref.Extra, ",") {
		if id != "" {
			if err := p.deleteSub(ctx, org, id); err != nil {
				return ref, err
			}
		}
	}
	return p.CreateHook(ctx, repo, spec)
}

// PingHook: there is no test delivery to ask for.
func (p *Provider) PingHook(context.Context, forge.Repository, forge.HookRef) error {
	return forge.ErrNoPing
}

// DeleteHook removes every subscription of the hook.
func (p *Provider) DeleteHook(ctx context.Context, repo forge.Repository, ref forge.HookRef) error {
	org, _, _, err := p.split(repo.Path)
	if err != nil {
		return err
	}
	ids := strings.Split(ref.Extra, ",")
	if ref.Extra == "" {
		ids = []string{ref.ID}
	}
	for _, id := range ids {
		if id != "" {
			if err := p.deleteSub(ctx, org, id); err != nil {
				return err
			}
		}
	}
	return nil
}
