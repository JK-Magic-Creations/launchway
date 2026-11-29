package pulls

import (
	"context"
	"sort"
	"time"

	istore "github.com/jk-magic-creations/launchway/internal/store"
)

// Inbox kinds: what a pull request wants of a person.
const (
	InboxReview      = "review_requested"
	InboxChanges     = "changes_requested"
	InboxQueueFailed = "queue_failed"
)

// InboxItem is one pull request that waits on a person.
type InboxItem struct {
	RepoID string `json:"-"`
	// Repository is the repository's path, filled by the API.
	Repository string    `json:"repository"`
	Number     int       `json:"number"`
	Title      string    `json:"title"`
	Kind       string    `json:"kind"`
	Why        string    `json:"why"`
	At         time.Time `json:"at"`
}

// Inbox lists the open pull requests that wait on a person, across the
// repositories (the caller keeps those the person may read): review asked of
// them or of a group of theirs, changes asked on their own, and their own that
// the merge queue took out. Newest first.
func (s *Store) Inbox(ctx context.Context, user string, groups []string) ([]InboxItem, error) {
	var out []InboxItem
	sc := s.sc(ctx)
	add := func(rows []istore.PullInboxRow, err error, kind string, why func(string) string) error {
		if err != nil {
			return nf(err)
		}
		for _, r := range rows {
			out = append(out, InboxItem{RepoID: r.RepoID, Number: r.Number, Title: r.Title, Kind: kind, Why: why(r.Extra), At: fromMS(r.At)})
		}
		return nil
	}
	rows, err := s.pulls.PullInboxRequested(sc, "reviewer", user, user)
	if err := add(rows, err, InboxReview, func(by string) string {
		if by == "" || by == "system" {
			return "you were asked to review it"
		}
		return by + " asked you to review it"
	}); err != nil {
		return nil, err
	}
	for _, g := range groups {
		rows, err := s.pulls.PullInboxRequested(sc, "reviewer_group", g, user)
		if err := add(rows, err, InboxReview, func(name string) string { return "the group " + name + " was asked to review it" }); err != nil {
			return nil, err
		}
	}
	rows, err = s.pulls.PullInboxQueueFailed(sc, user)
	if err := add(rows, err, InboxQueueFailed, func(reason string) string { return "the merge queue took it out: " + reason }); err != nil {
		return nil, err
	}
	changes, err := s.inboxChanges(ctx, user)
	if err != nil {
		return nil, err
	}
	out = append(out, changes...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, nil
}

func (s *Store) inboxChanges(ctx context.Context, user string) ([]InboxItem, error) {
	own, err := s.pulls.OwnOpenPulls(s.sc(ctx), user)
	if err != nil {
		return nil, nf(err)
	}
	var out []InboxItem
	for _, m := range own {
		rs, err := s.Reviews(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		last := map[string]Review{}
		for _, r := range rs {
			if r.State == "submitted" && r.Verdict != VerdictComment {
				last[r.Author] = r
			}
		}
		for who, r := range last {
			if r.Verdict == VerdictRequestChanges {
				out = append(out, InboxItem{RepoID: m.RepoID, Number: m.Number, Title: m.Title, Kind: InboxChanges, Why: who + " asked for changes", At: r.CreatedAt})
			}
		}
	}
	return out, nil
}

// OpenPulls lists open pull requests across the Organization's repositories, newest change first, a page at a time, inside the
// repositories at these paths (nil: every repository; the caller keeps those the person may read). See istore.Pulls.OpenPullsPage.
func (s *Store) OpenPulls(ctx context.Context, paths []string, limit, offset int) ([]istore.OpenPull, error) {
	out, err := s.pulls.OpenPullsPage(s.sc(ctx), paths, limit, offset)
	return out, nf(err)
}
