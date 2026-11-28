// Package refrules keeps the protected branches of hosted repositories (table
// branch_rules, schema 31) and judges a push against them.
//
// A protected branch takes no direct push except from an administrator of the
// repository, and cannot be deleted. Force pushes are refused for every
// branch by the storage itself. Rules are patterns on the branch name, where
// * matches any run of characters except a slash. Status checks, approvals
// and merge rules arrive with pull requests; this is the part that is needed
// to keep a main branch safe today.
package refrules

import (
	"context"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/ids"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// DB is the database the rules live in. It must host the Git hosting rows and say which Organization a context is for
// (the engine's Database does).
type DB interface {
	ForgeRows() *store.Forge
	ScopeOf(ctx context.Context) store.Scope
}

// Store is the rules' tables. Rules act for the Organization the context belongs to, and a repository ID of another
// Organization has none.
type Store struct {
	rows  *store.Forge
	scope func(ctx context.Context) store.Scope
	now   func() time.Time
}

// New makes a store over a database.
func New(db DB) *Store { return &Store{rows: db.ForgeRows(), scope: db.ScopeOf, now: time.Now} }

// Patterns returns a repository's protected branch patterns, sorted.
func (s *Store) Patterns(ctx context.Context, repoID string) ([]string, error) {
	return s.rows.BranchPatterns(s.scope(ctx), repoID)
}

// Validate checks a pattern.
func Validate(p string) error {
	switch {
	case p == "" || len(p) > 200 || strings.ContainsAny(p, " \\[]?\x00") || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "refs/"):
		return fmt.Errorf("%q is not a branch name or pattern: use names such as main or release/*", p)
	}
	if _, err := path.Match(p, "x"); err != nil {
		return fmt.Errorf("%q is not a valid pattern", p)
	}
	return nil
}

// Set replaces a repository's protected branches with patterns. A pattern that
// stays keeps its merge rules (internal/forge/pulls).
func (s *Store) Set(ctx context.Context, repoID string, patterns []string, by string) error {
	seen := map[string]bool{}
	var clean []string
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if err := Validate(p); err != nil {
			return err
		}
		if !seen[p] {
			seen[p] = true
			clean = append(clean, p)
		}
	}
	if len(clean) > 100 {
		return fmt.Errorf("at most 100 protected branch patterns")
	}
	// A pattern that stays keeps its row (and the merge rules on it); one that
	// goes is deleted; a new one is added.
	return s.rows.SetBranchPatterns(s.scope(ctx), repoID, clean, s.now().UnixMilli(), by, func() string { return ids.New("rul") })
}

// Update is one ref a push moves.
type Update struct{ Name, Old, New string }

// Match reports whether a ref is a branch that a pattern protects.
func Match(patterns []string, ref string) (string, bool) {
	br, ok := strings.CutPrefix(ref, "refs/heads/")
	if !ok {
		return "", false
	}
	for _, p := range patterns {
		if m, _ := path.Match(p, br); m {
			return br, true
		}
	}
	return "", false
}

// Check judges a push: nil if it may go on, otherwise the sentence the pusher
// is told. isAdmin says whether the pusher administers the repository.
func Check(patterns []string, updates []Update, isAdmin bool) error {
	for _, u := range updates {
		br, protected := Match(patterns, u.Name)
		if !protected {
			continue
		}
		if strings.Trim(u.New, "0") == "" {
			return fmt.Errorf("the branch %s is protected and cannot be deleted; an administrator can remove its protection first", br)
		}
		if !isAdmin {
			return fmt.Errorf("the branch %s is protected: only an administrator of the repository may push to it directly; push to another branch and ask an administrator to merge it", br)
		}
	}
	return nil
}
