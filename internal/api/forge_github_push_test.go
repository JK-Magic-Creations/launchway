package api

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/forge/webhooks"
)

// githubPush mirrors, by hand, the types GitHub's documented push event has (and that the Go library Argo CD's
// webhook receiver reads it with declares): objects where GitHub has objects, an array of commits, booleans for
// the flags. Decoding into it fails when a field of ours has another JSON type. The fields we do not send are
// left absent, which is not a clash.
type githubPush struct {
	Ref     string `json:"ref"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Created bool   `json:"created"`
	Deleted bool   `json:"deleted"`
	Forced  bool   `json:"forced"`
	Commits []struct {
		ID       string   `json:"id"`
		Message  string   `json:"message"`
		Added    []string `json:"added"`
		Modified []string `json:"modified"`
		Removed  []string `json:"removed"`
	} `json:"commits"`
	HeadCommit *struct {
		ID string `json:"id"`
	} `json:"head_commit"`
	Pusher struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	} `json:"pusher"`
	Sender       ghUser  `json:"sender"`
	BaseRef      *string `json:"base_ref"`
	Compare      string  `json:"compare"`
	Installation struct {
		ID int64 `json:"id"`
	} `json:"installation"`
	Repository struct {
		ID               int64     `json:"id"`
		NodeID           string    `json:"node_id"`
		Name             string    `json:"name"`
		FullName         string    `json:"full_name"`
		Owner            ghUser    `json:"owner"`
		Private          bool      `json:"private"`
		HTMLURL          string    `json:"html_url"`
		Description      *string   `json:"description"`
		Fork             bool      `json:"fork"`
		URL              string    `json:"url"`
		ForksURL         string    `json:"forks_url"`
		KeysURL          string    `json:"keys_url"`
		CollaboratorsURL string    `json:"collaborators_url"`
		TeamsURL         string    `json:"teams_url"`
		HooksURL         string    `json:"hooks_url"`
		IssueEventsURL   string    `json:"issue_events_url"`
		EventsURL        string    `json:"events_url"`
		AssigneesURL     string    `json:"assignees_url"`
		BranchesURL      string    `json:"branches_url"`
		TagsURL          string    `json:"tags_url"`
		BlobsURL         string    `json:"blobs_url"`
		GitTagsURL       string    `json:"git_tags_url"`
		GitRefsURL       string    `json:"git_refs_url"`
		TreesURL         string    `json:"trees_url"`
		StatusesURL      string    `json:"statuses_url"`
		LanguagesURL     string    `json:"languages_url"`
		StargazersURL    string    `json:"stargazers_url"`
		ContributorsURL  string    `json:"contributors_url"`
		SubscribersURL   string    `json:"subscribers_url"`
		SubscriptionURL  string    `json:"subscription_url"`
		CommitsURL       string    `json:"commits_url"`
		GitCommitsURL    string    `json:"git_commits_url"`
		CommentsURL      string    `json:"comments_url"`
		IssueCommentURL  string    `json:"issue_comment_url"`
		ContentsURL      string    `json:"contents_url"`
		CompareURL       string    `json:"compare_url"`
		MergesURL        string    `json:"merges_url"`
		ArchiveURL       string    `json:"archive_url"`
		DownloadsURL     string    `json:"downloads_url"`
		IssuesURL        string    `json:"issues_url"`
		PullsURL         string    `json:"pulls_url"`
		MilestonesURL    string    `json:"milestones_url"`
		NotificationsURL string    `json:"notifications_url"`
		LabelsURL        string    `json:"labels_url"`
		ReleasesURL      string    `json:"releases_url"`
		DeploymentsURL   string    `json:"deployments_url"`
		CreatedAt        int64     `json:"created_at"`
		UpdatedAt        time.Time `json:"updated_at"`
		PushedAt         int64     `json:"pushed_at"`
		GitURL           string    `json:"git_url"`
		SSHURL           string    `json:"ssh_url"`
		CloneURL         string    `json:"clone_url"`
		SVNURL           string    `json:"svn_url"`
		Homepage         *string   `json:"homepage"`
		Size             int64     `json:"size"`
		StargazersCount  int64     `json:"stargazers_count"`
		WatchersCount    int64     `json:"watchers_count"`
		Language         *string   `json:"language"`
		HasIssues        bool      `json:"has_issues"`
		HasDownloads     bool      `json:"has_downloads"`
		HasWiki          bool      `json:"has_wiki"`
		HasPages         bool      `json:"has_pages"`
		ForksCount       int64     `json:"forks_count"`
		MirrorURL        *string   `json:"mirror_url"`
		Archived         bool      `json:"archived"`
		Disabled         bool      `json:"disabled"`
		OpenIssuesCount  int64     `json:"open_issues_count"`
		Topics           []string  `json:"topics"`
		Forks            int64     `json:"forks"`
		OpenIssues       int64     `json:"open_issues"`
		Watchers         int64     `json:"watchers"`
		DefaultBranch    string    `json:"default_branch"`
		Stargazers       int64     `json:"stargazers"`
		MasterBranch     string    `json:"master_branch"`
		Organization     string    `json:"organization"`
	} `json:"repository"`
}

// ghUser is GitHub's user object (the repository's owner and the sender): the numbers are numbers, the flags flags.
type ghUser struct {
	Name      string `json:"name"`
	Email     string `json:"email"`
	Login     string `json:"login"`
	ID        int64  `json:"id"`
	NodeID    string `json:"node_id"`
	AvatarURL string `json:"avatar_url"`
	URL       string `json:"url"`
	HTMLURL   string `json:"html_url"`
	Type      string `json:"type"`
	SiteAdmin bool   `json:"site_admin"`
}

// A real delivery of a push reads as GitHub's push event: the owner and the sender are objects.
func TestPushPayloadDecodesAsGitHubPushEvent(t *testing.T) {
	e, h := whEnv(t, webhooks.Options{})
	hostedRepo(t, e, "acme/shop")
	ada := e.signIn(t, "ada")
	rcv := newWhReceiver(t)
	whAdd(t, ada, e.srv.URL+"/api/v1/repositories/acme/shop/hooks", `{"url":"`+rcv.srv.URL+`","events":["push"]}`)
	tok := e.tokenFor(t, "ada", "t")
	mustGit(t, workingCopy(t), "push", "-q", withToken(e.srv.URL, "/git/acme/shop.git", tok), "HEAD:refs/heads/main")
	whUntil(t, h, "the push", func() bool { return rcv.count() == 1 })

	var p githubPush
	if err := json.Unmarshal(rcv.got[0].body, &p); err != nil {
		t.Fatalf("a GitHub-format receiver cannot read the push: %v\n%s", err, rcv.got[0].body)
	}
	if p.Repository.Owner.Login != "acme" || p.Repository.Owner.Name != "acme" || p.Sender.Login != "ada" ||
		p.Repository.FullName != "acme/shop" || p.Repository.Name != "shop" || p.Ref != "refs/heads/main" || !p.Created {
		t.Errorf("fields read: %+v", p)
	}
	var own webhooks.Payload
	if err := json.Unmarshal(rcv.got[0].body, &own); err != nil || own.Repository.Path != "acme/shop" || own.Sender.Name != "ada" {
		t.Errorf("Launchway's own fields: %+v %v", own, err)
	}
}
