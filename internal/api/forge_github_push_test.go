package api

import (
	"encoding/json"
	"testing"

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
	Sender struct {
		Login string `json:"login"`
		ID    int64  `json:"id"`
	} `json:"sender"`
	Repository struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		FullName string `json:"full_name"`
		Owner    struct {
			Login string `json:"login"`
			Name  string `json:"name"`
		} `json:"owner"`
		Private       bool   `json:"private"`
		HTMLURL       string `json:"html_url"`
		CloneURL      string `json:"clone_url"`
		SSHURL        string `json:"ssh_url"`
		DefaultBranch string `json:"default_branch"`
	} `json:"repository"`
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
