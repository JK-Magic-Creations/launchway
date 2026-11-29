package pulls

import (
	"context"
	"encoding/json"
	"strings"

	istore "github.com/jk-magic-creations/launchway/internal/store"
)

// Merge methods.
const (
	MethodMerge  = "merge"
	MethodSquash = "squash"
	MethodRebase = "rebase"
)

// Methods is the set, in a fixed order.
var Methods = []string{MethodMerge, MethodSquash, MethodRebase}

// Settings are a repository's pull request settings.
type Settings struct {
	AllowMerge  bool `json:"allow_merge"`
	AllowSquash bool `json:"allow_squash"`
	AllowRebase bool `json:"allow_rebase"`
	// DefaultMethod is the method the merge box offers first.
	DefaultMethod string `json:"default_method"`
	// DeleteBranch deletes the source branch after a merge unless the person
	// merging says otherwise.
	DeleteBranch bool `json:"delete_branch_after_merge"`
	// DismissStale dismisses approvals when new commits arrive.
	DismissStale bool `json:"dismiss_stale_approvals"`
	// MergeTemplate and SquashTemplate are the messages of merge and squash
	// commits; see ExpandTemplate for what they may contain.
	MergeTemplate  string `json:"merge_message_template"`
	SquashTemplate string `json:"squash_message_template"`
	// AssignReviewers says how reviewers are chosen when a pull request is
	// ready for review: "" (not at all), "owners" (every owner of the changed
	// files), "round_robin" or "least_loaded" (one person for each file's
	// owners, by turns or by fewest open requests; a group owner is always
	// asked as a group).
	AssignReviewers string `json:"assign_reviewers"`
}

// Ways of assigning reviewers.
const (
	AssignOwners      = "owners"
	AssignRoundRobin  = "round_robin"
	AssignLeastLoaded = "least_loaded"
)

// DefaultSettings are used until a repository sets its own.
var DefaultSettings = Settings{AllowMerge: true, AllowSquash: true, AllowRebase: true, DefaultMethod: MethodMerge, DismissStale: true,
	MergeTemplate: "Merge pull request #{number} from {source}\n\n{title}", SquashTemplate: "{title} (#{number})\n\n{body}"}

// Allowed lists the methods the settings allow, in the fixed order.
func (s Settings) Allowed() []string {
	var out []string
	for _, m := range Methods {
		if s.allows(m) {
			out = append(out, m)
		}
	}
	return out
}

func (s Settings) allows(m string) bool {
	switch m {
	case MethodMerge:
		return s.AllowMerge
	case MethodSquash:
		return s.AllowSquash
	case MethodRebase:
		return s.AllowRebase
	}
	return false
}

// Validate checks settings a person sent.
func (s *Settings) Validate() error {
	if !s.AllowMerge && !s.AllowSquash && !s.AllowRebase {
		return invalid("at least one way of merging must be allowed, or nothing could ever be merged")
	}
	if s.DefaultMethod == "" {
		s.DefaultMethod = MethodMerge
	}
	if !s.allows(s.DefaultMethod) {
		return invalid("the default method %q is not one of the allowed methods (%s)", s.DefaultMethod, strings.Join(s.Allowed(), ", "))
	}
	switch s.AssignReviewers {
	case "", AssignOwners, AssignRoundRobin, AssignLeastLoaded:
	default:
		return invalid("reviewers are assigned by owners, round_robin or least_loaded, or not at all")
	}
	if len(s.MergeTemplate) > 4096 || len(s.SquashTemplate) > 4096 {
		return invalid("a message template is at most 4096 characters")
	}
	return nil
}

// Settings returns a repository's settings.
func (s *Store) Settings(ctx context.Context, repoID string) (Settings, error) {
	row, err := s.pulls.PullSettings(s.sc(ctx), repoID)
	if err != nil {
		return Settings{}, nf(err)
	}
	if row == nil {
		return DefaultSettings, nil
	}
	out := Settings{DefaultMethod: row.DefaultMethod, MergeTemplate: row.MergeTemplate, SquashTemplate: row.SquashTemplate,
		AllowMerge: row.AllowMerge, AllowSquash: row.AllowSquash, AllowRebase: row.AllowRebase, DeleteBranch: row.DeleteBranch, DismissStale: row.DismissStale}
	var ex struct {
		Assign string `json:"assign"`
	}
	_ = json.Unmarshal([]byte(row.Extra), &ex)
	out.AssignReviewers = ex.Assign
	if out.MergeTemplate == "" {
		out.MergeTemplate = DefaultSettings.MergeTemplate
	}
	if out.SquashTemplate == "" {
		out.SquashTemplate = DefaultSettings.SquashTemplate
	}
	return out, nil
}

func (s *Store) SetSettings(ctx context.Context, repoID string, in Settings, by string) error {
	if err := in.Validate(); err != nil {
		return err
	}
	eb, _ := json.Marshal(map[string]string{"assign": in.AssignReviewers})
	return nf(s.pulls.SetPullSettings(s.sc(ctx), repoID, istore.PullSettingsRow{AllowMerge: in.AllowMerge, AllowSquash: in.AllowSquash, AllowRebase: in.AllowRebase,
		DefaultMethod: in.DefaultMethod, DeleteBranch: in.DeleteBranch, DismissStale: in.DismissStale, MergeTemplate: in.MergeTemplate, SquashTemplate: in.SquashTemplate, Extra: string(eb)}, by, ms(s.now())))
}
