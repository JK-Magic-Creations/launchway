package forge

import (
	"context"
	"errors"
)

// HookEvent is what Launchway asks an outside host to call it about. The set is
// the least that the product's triggers read; a provider maps each to the host's
// own event names and never subscribes to more.
type HookEvent string

// The events a repository webhook asks for.
const (
	HookPush        HookEvent = "push"
	HookTag         HookEvent = "tag"
	HookPullRequest HookEvent = "pull_request"
	HookReview      HookEvent = "review"
	HookComment     HookEvent = "comment"
	HookRelease     HookEvent = "release"
)

// HookEvents is the whole set, in a fixed order: what a webhook made by
// Launchway subscribes to.
var HookEvents = []HookEvent{HookPush, HookTag, HookPullRequest, HookReview, HookComment, HookRelease}

// HookSpec is a webhook to make or change on a repository. The secret is the one
// the host signs (or presents) each delivery with; it is sent to the host and
// never returned or logged.
type HookSpec struct {
	URL    string
	Secret string
	Events []HookEvent
}

// HookRef names a webhook on the host. Extra holds what the host needs besides
// the ID to find it again (a project ID, a list of subscription IDs) and is kept
// by the caller as is.
type HookRef struct {
	ID    string `json:"id"`
	Extra string `json:"extra,omitempty"`
}

// HookAdmin is the optional group of a provider whose host has an API for
// repository webhooks. A provider without one does not implement it, and the
// caller falls back to polling and says why.
type HookAdmin interface {
	// CreateHook makes the webhook. A host that has one for the same address
	// already must be left with exactly one (the call is safe to repeat).
	CreateHook(ctx context.Context, repo Repository, spec HookSpec) (HookRef, error)
	// UpdateHook changes the address, secret and events of a webhook (re-keying).
	UpdateHook(ctx context.Context, repo Repository, ref HookRef, spec HookSpec) (HookRef, error)
	// PingHook asks the host to send a test delivery now. A host that cannot is
	// answered with ErrNoPing and the first real delivery verifies the hook.
	PingHook(ctx context.Context, repo Repository, ref HookRef) error
	// DeleteHook removes the webhook; one already gone is not an error.
	DeleteHook(ctx context.Context, repo Repository, ref HookRef) error
}

// ErrNoPing is returned by PingHook when the host has no test delivery to ask for.
var ErrNoPing = errors.New("the host has no test delivery to ask for")
