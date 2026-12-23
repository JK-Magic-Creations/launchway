package git

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// A commit of files made through the API is a push whose objects the server makes. It is made in three steps, so that no transaction is open
// while Git moves the branch and none of them can leave a commit without its record:
//
//  1. The unit of the request has the Git role put the commit together beside the repository, holds it to the rules of the refs as a push is,
//     and writes the intent: a row that says which commit is about to go to which branch, for whom, and the job that settles it
//     (KindCommitSettle). It takes no lock before the commit is made, and none that a push, a job of pull requests or another commit waits for.
//  2. With no transaction open, the server is asked once more what the caller may do, and Git receives the commit as a push and moves the
//     branch if it is where it was.
//  3. A second unit ends the intent, records the push as the record of any push does, and opens the pull request that was asked for.
//
// If the third step does not come (the server stopped, the database did not answer), the job does it: it asks Git whether the branch holds the
// commit, and ends the intent. Whichever is first records the push, and the other finds that it is recorded. The job opens no pull request: that is
// asked in a person's name, and its record says that one was asked for and not opened.

// Writer is the part of the Git server that makes a commit of files: it puts the commit together and changes nothing in the repository
// (PrepareWrite), gives it to Git as a push (PublishWrite), and says whether a branch holds a commit (Holds).
type Writer interface {
	PrepareWrite(ctx context.Context, c gitview.Caller, w gitview.Write) (gitview.Prepared, error)
	// PrepareMerge puts the commits of a merge together, as PrepareWrite does one of files.
	PrepareMerge(ctx context.Context, c gitview.Caller, m gitview.Merge) (gitview.Prepared, error)
	PublishWrite(ctx context.Context, c gitview.Caller, p gitview.Prepared) (gitview.Published, error)
	Holds(ctx context.Context, c gitview.Caller, branch, commit string) (bool, error)
}

const (
	// KindCommitSettle is the job that records a commit whose request did not.
	KindCommitSettle = "git.commit_settle"
	// KindCommitUnsettled is the entry of a commit the job could not ask Git about for retipGiveUpAfter.
	KindCommitUnsettled entry.Kind = "git.commit_unsettled"

	// permissionPush and permissionOpenPull are the permissions of gitCommitFiles and of gitOpenPullRequest in the contract. A commit asks for
	// them again just before Git is given it: the body and the build before that take as long as their sender and Git make them take.
	permissionPush     = "git.push"
	permissionOpenPull = "git.pull_write"
	// permissionRunPipelines is what a push asks after for the pipelines it starts (the door's RecordPermissions): a commit asks the same.
	permissionRunPipelines = "pipelines.run"

	// commitSettleAfter is when the job first looks: after the longest a request may take to give the commit to Git (a minute for its class),
	// for Git to end it (half a minute) and for the second unit (api.LaterUnitTime), so a request that is going well is never overtaken.
	commitSettleAfter   = commitSettleSeconds * time.Second
	commitSettleSeconds = 120

	commitTitleBound = 256
	commitBodyBound  = 65536
	noReplyHost      = "users.noreply."
)

// FileChangeBody is one change of a commit of files.
type FileChangeBody struct {
	Action string  `json:"action"`
	Path   string  `json:"path"`
	From   string  `json:"from,omitempty"`
	Text   *string `json:"text,omitempty"`
	// Content is the whole new content of a file that is not text, in base64.
	Content *string `json:"content_base64,omitempty"`
	// Binary is the content of a file uploaded as it is.
	Binary []byte `json:"-"`
	// Stream is the content of an uploaded file, read where it is used.
	Stream *gitview.Stream `json:"-"`
	Blob   string          `json:"blob,omitempty"`
}

// CommitPullBody is the pull request asked for with a commit.
type CommitPullBody struct {
	TargetBranch string `json:"target_branch"`
	Title        string `json:"title,omitempty"`
	Body         string `json:"body,omitempty"`
	Draft        bool   `json:"draft,omitempty"`
}

// CommitFilesBody is the body of gitCommitFiles.
type CommitFilesBody struct {
	Branch      string           `json:"branch"`
	NewBranch   string           `json:"new_branch,omitempty"`
	Base        string           `json:"base,omitempty"`
	Title       string           `json:"title"`
	Body        string           `json:"body,omitempty"`
	Changes     []FileChangeBody `json:"changes"`
	PullRequest *CommitPullBody  `json:"pull_request,omitempty"`
}

// CommitMadeBody is the answer of gitCommitFiles.
type CommitMadeBody struct {
	Commit string `json:"commit"`
	// Parent is the commit it follows, and absent for the first of a repository.
	Parent string `json:"parent,omitempty"`
	Branch string `json:"branch"`
	// BaseMoved says the branch had moved since the commit the caller read, and that none of the files of this commit had changed in between.
	BaseMoved bool `json:"base_moved"`
	// Repeated says the commit was made by an earlier request like this one, and nothing was written now.
	Repeated    bool             `json:"repeated"`
	PullRequest *CommitPullState `json:"pull_request,omitempty"`
}

// CommitPullState is what became of the pull request that was asked for: its number, or why there is none.
type CommitPullState struct {
	Number  int    `json:"number,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// commitFiles makes a commit of files (gitCommitFiles).
func (h *Hosting) commitFiles(ctx context.Context, call *api.OrgCall, in CommitFilesBody) (CommitMadeBody, error) {
	b, c, repo, err := h.target(ctx, call)
	if err != nil {
		return CommitMadeBody{}, err
	}
	if repo.Archived {
		return CommitMadeBody{}, archivedCommit()
	}
	want, err := h.commitWanted(ctx, call, b, c, in)
	if err != nil {
		return CommitMadeBody{}, err
	}
	p, err := b.PrepareWrite(ctx, c, want.write)
	if err != nil {
		return CommitMadeBody{}, commitProblem(err, in)
	}
	m := &madeCommit{h: h, b: b, c: c, repo: repo, prepared: p, pull: want.pull, branch: want.branch, who: call.Unit.Actor(), org: call.Unit.Slug()}
	if p.Repeated {
		return m.again(ctx, call)
	}
	out, err := m.decide(ctx, call)
	if err != nil {
		h.letGo(ctx, b, c, p)
	}
	return out, err
}

// letGoTime is how long the Git server is given to let a held pack go.
const letGoTime = 5 * time.Second

// letGo lets the pack of a prepared write that is not going to be published go, where the Git server holds it. One it does not hear of
// is removed by its age.
func (h *Hosting) letGo(ctx context.Context, b Writer, c gitview.Caller, p gitview.Prepared) {
	if p.Held == "" {
		return
	}
	p.Abandon = true
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), letGoTime)
	defer cancel()
	if _, err := b.PublishWrite(ctx, c, p); err != nil && h.log != nil {
		h.log.DebugContext(ctx, "a prepared pack was not let go", "repository", c.Repository, "error", err)
	}
}

// wanted is a request that was checked: the commit to make, the branch it goes to and the pull request to open.
type wanted struct {
	write  gitview.Write
	branch string
	pull   *pulls.New
}

// binaryContent decodes the content of a file that is not text.
func binaryContent(encoded string) ([]byte, error) {
	out, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return nil, api.NewError("unprocessable", "The content of a file is not base64.")
	}
	return out, nil
}

// commitWanted checks what the request asks for, as far as it can be told before the commit is made.
func (h *Hosting) commitWanted(ctx context.Context, call *api.OrgCall, b Browser, c gitview.Caller, in CommitFilesBody) (wanted, error) {
	branch := in.Branch
	if in.NewBranch != "" {
		branch = in.NewBranch
	}
	if err := h.ValidBranch(branch); err != nil {
		return wanted{}, api.NewError("unprocessable", sentence(err))
	}
	if namesBehalf(in.Body) {
		return wanted{}, behalfRefused()
	}
	message, err := commitMessage(in.Title, in.Body)
	if err != nil {
		return wanted{}, err
	}
	pull, err := h.pullWanted(ctx, call, b, c, branch, in)
	if err != nil {
		return wanted{}, err
	}
	changes := make([]gitview.Change, len(in.Changes))
	for i, ch := range in.Changes {
		changes[i] = gitview.Change{Action: ch.Action, Path: ch.Path, From: ch.From, Text: ch.Text, Blob: ch.Blob, Binary: ch.Binary, Stream: ch.Stream}
		if ch.Content != nil {
			if changes[i].Binary, err = binaryContent(*ch.Content); err != nil {
				return wanted{}, err
			}
		}
	}
	who, behalf := h.signature(call.Unit.Actor())
	if behalf != nil {
		message += "\n" + trailerBehalf + ": " + behalf.Name + " <" + behalf.Address + ">\n"
	}
	return wanted{branch: branch, pull: pull, write: gitview.Write{Branch: in.Branch, NewBranch: in.NewBranch, Base: in.Base, Changes: changes, Message: message, By: who, When: call.Unit.Now()}}, nil
}

// pullWanted checks the pull request asked for with a commit: that the caller may open one, that it could be made, and that the branch it goes
// to is there. Nothing is written for a request whose pull request can be seen to fail.
func (h *Hosting) pullWanted(ctx context.Context, call *api.OrgCall, b Browser, c gitview.Caller, branch string, in CommitFilesBody) (*pulls.New, error) {
	if in.PullRequest == nil {
		return nil, nil
	}
	if !api.May(call.Call, "gitOpenPullRequest") {
		return nil, mayNotOpen()
	}
	n := pulls.New{Title: in.PullRequest.Title, Body: in.PullRequest.Body, SourceBranch: branch, TargetBranch: in.PullRequest.TargetBranch, Draft: in.PullRequest.Draft}
	if n.Title == "" {
		n.Title = in.Title
	}
	if err := n.Validate(); err != nil {
		return nil, pullProblem(err)
	}
	if err := h.ValidBranch(n.TargetBranch); err != nil {
		return nil, api.NewError("unprocessable", sentence(err))
	}
	tip, err := branchTip(ctx, b, c, n.TargetBranch)
	if err != nil {
		return nil, browseProblem(err)
	}
	if tip == "" {
		return nil, api.NewError("unprocessable", fmt.Sprintf("The target_branch %q is not a branch of this repository.", n.TargetBranch))
	}
	return &n, nil
}

// trailerBehalf is the line of a commit's message that the server alone writes: the member an agent acts for.
const trailerBehalf = "On-behalf-of"

func behalfRefused() error {
	return api.NewError("unprocessable", "The last paragraph of the message holds a line that begins with On-behalf-of. The server writes that line, for an agent that acts for a member, so nobody else may. Take it out or put it in an earlier paragraph.")
}

// namesBehalf says whether the last paragraph of a message, which is where Git reads such lines, holds one of the server's own.
func namesBehalf(body string) bool {
	lines := strings.Split(strings.TrimSpace(body), "\n")
	for _, line := range slices.Backward(lines) {
		line = strings.TrimSpace(line)
		if line == "" {
			return false
		}
		if name, _, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(name), trailerBehalf) {
			return true
		}
	}
	return false
}

// commitMessage is the message of a commit from its title and body, as Git keeps one.
func commitMessage(title, body string) (string, error) {
	title = strings.TrimSpace(title)
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	switch {
	case title == "" || len(title) > commitTitleBound || !utf8.ValidString(title) || strings.ContainsFunc(title, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		return "", api.NewError("unprocessable", fmt.Sprintf("The title of a commit is one line of at most %d bytes.", commitTitleBound))
	case len(body) > commitBodyBound || !utf8.ValidString(body) || strings.ContainsRune(body, 0):
		return "", api.NewError("unprocessable", fmt.Sprintf("The body of a commit's message is text of at most %d bytes.", commitBodyBound))
	case body == "":
		return title + "\n", nil
	}
	return title + "\n\n" + body + "\n", nil
}

// signature is the one place that says how a principal is named in a commit: as its author and committer, and for an agent also the member it
// acts for. A commit is copied and kept for good, so it holds no address of a person and no name the platform was not given for this use: the
// kind of principal and the start of its id, and an address at a host that takes no mail.
func (h *Hosting) signature(a entry.Actor) (by gitview.Person, behalf *gitview.Person) {
	host := "invalid"
	if u, err := url.Parse(h.cfg.CloneBase); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	person := func(kind string, id uuid.UUID) gitview.Person {
		return gitview.Person{Name: kind + " " + id.String()[:8], Address: id.String() + "@" + noReplyHost + host}
	}
	kinds := map[entry.ActorKind]string{entry.ActorService: "Service account", entry.ActorAgent: "Agent", entry.ActorOperator: "Operator"}
	kind, ok := kinds[a.Kind]
	if !ok {
		kind = "Member"
	}
	if a.OnBehalfOf != uuid.Nil {
		p := person("Member", a.OnBehalfOf)
		behalf = &p
	}
	return person(kind, a.Ref), behalf
}

// madeCommit is a commit on its way from the first unit to its record.
type madeCommit struct {
	h      *Hosting
	b      Browser
	c      gitview.Caller
	repo   Repository
	branch string
	// refusal is the entry of a refusal by the last judgement, which the third step writes.
	refusal  *entry.Entry
	prepared gitview.Prepared
	pull     *pulls.New
	// id is the intent, and the id of the push the commit is recorded as.
	id uuid.UUID
	// floor is the number of the last push recorded before the branches were compared for the pull request.
	floor     int64
	published gitview.Published
	cmp       gitview.Compare
	// compared says that the branches could be compared for the pull request, which cmp holds.
	compared bool
	// beside says that another request made the commit at the same time.
	beside bool
	// branchStays says of a merge that another request made that its source branch is still there.
	branchStays bool
	// who and org are the caller of the request and the slug of its Organization, to ask what they hold once the unit of the request is over.
	who entry.Actor
	org string
	// held is what the caller holds of what a push asks after, and heldUnknown says that it could not be read.
	held        []string
	heldUnknown bool
	// ref says the request moves a branch or a tag and is not a commit of files, so it is answered as one.
	ref bool
	// refused is why the commit was not made, or not made by this request. The intent is let go before it is answered.
	refused error
}

func (m *madeCommit) body() CommitMadeBody {
	p := m.prepared
	return CommitMadeBody{Commit: p.Commit, Parent: p.Parent, Branch: m.branch, BaseMoved: p.BaseMoved, Repeated: p.Repeated}
}

// moves are the refs the request moves: one, and for a rename the branch that goes too.
func (m *madeCommit) moves() []api.RefChange {
	p := m.prepared
	ref := p.Ref
	if !m.ref { // a commit moves the branch that was asked for and judged by that name
		ref = branchRefPrefix + m.branch
	}
	out := []api.RefChange{{Ref: ref, Old: p.Old, New: p.Commit}}
	if p.Drop != "" {
		out = append(out, api.RefChange{Ref: p.Drop, Old: p.DropAt, New: strings.Repeat("0", len(p.Commit))})
	}
	return out
}

// intentName is how an intent names the refs it is for: a branch by its short name, a tag by its full name, and after a space the
// branch a rename removes. A ref name holds no space.
func intentName(ref, gone string) string {
	name := strings.TrimPrefix(ref, branchRefPrefix)
	if gone != "" {
		name += " " + strings.TrimPrefix(gone, branchRefPrefix)
	}
	return name
}

// intentRefs are the full names of intentName's.
func intentRefs(name string) (ref, gone string) {
	ref, gone, _ = strings.Cut(name, " ")
	if !strings.HasPrefix(ref, "refs/tags/") {
		ref = branchRefPrefix + ref
	}
	if gone != "" {
		gone = branchRefPrefix + gone
	}
	return ref, gone
}

// decide is the rest of the first unit: the rules of the refs judge the move as they do a push, and the intent and its job are written.
func (m *madeCommit) decide(ctx context.Context, call *api.OrgCall) (CommitMadeBody, error) {
	u := call.Unit
	if err := m.stillThere(ctx, u); err != nil {
		return CommitMadeBody{}, err
	}
	moves := m.moves()
	plan, err := m.h.judgePush(ctx, u, m.repo.ID, moves)
	var refused *api.RefusedPush
	if errors.As(err, &refused) {
		return CommitMadeBody{}, refused // the door answers it, with its entry
	}
	if err != nil {
		return CommitMadeBody{}, err
	}
	var bypassed []intentBypass
	for i, move := range moves {
		for _, b := range plan.Bypassed[move.Ref] {
			bypassed = append(bypassed, intentBypass{RefBypass: b, Gone: i > 0})
		}
	}
	if err = m.intend(ctx, u, bypassed, mergeOf{}); err != nil {
		return CommitMadeBody{}, err
	}
	if m.floor, err = pushFloor(ctx, u); err != nil {
		return CommitMadeBody{}, err
	}
	api.LaterUnit(call, m.publish, m.record)
	api.LastLook(call, m.judgeAgain)
	return CommitMadeBody{}, nil
}

// judgeAgain judges the move once more right before Git makes it: the default branch, its right and the rules may have changed since the unit
// that judged it first. A refusal is kept for the third step, which lets the intent go and puts the refusal on the trail.
func (m *madeCommit) judgeAgain(ctx context.Context, u *work.Unit) error {
	_, err := m.h.judgePush(ctx, u, m.repo.ID, m.moves())
	var refused *api.RefusedPush
	switch {
	case errors.As(err, &refused):
		m.refused, m.refusal = api.NewError("unprocessable", refused.Message), refused.Record
	case errors.Is(err, ErrNotFound):
		m.refused = problem(err)
	case err != nil:
		m.refused = notAuthorised(err)
	}
	return nil
}

func notAuthorised(err error) error {
	return api.NewError("unavailable", "The request could not be authorised. Nothing was written. Try again.").WithCause(err).WithRetryAfter(1)
}

// intentBypass is a rule of the refs that a move of the intent bypassed. Gone says it was the move that removes the old name of a
// rename.
type intentBypass struct {
	api.RefBypass
	Gone bool `json:",omitempty"`
}

// stillThere reads the repository again: it was read before the commit was put together, which takes a while.
func (m *madeCommit) stillThere(ctx context.Context, u *work.Unit) error {
	row, err := gitdb.New(u.Tx()).LiveByID(ctx, gitdb.LiveByIDParams{OrgID: u.Organization(), ID: m.repo.ID})
	switch {
	case tenancy.IsNoRows(err):
		return problem(ErrNotFound)
	case err != nil:
		return err
	case row.IsArchived:
		return archivedCommit()
	}
	return nil
}

func archivedCommit() error {
	return api.NewError("conflict", "This repository is archived, so nothing can be committed to it. Take the repository out of the archive first.")
}

// mergeOf is what the intent of a merge says besides: its pull request, how it is merged, the branch that goes with it, and its source
// branch, which may stay.
type mergeOf struct {
	pull         *uuid.UUID
	method, head *string
	drop         *string
	source       string
}

// intend writes the intent of the commit and queues the job that settles it.
func (m *madeCommit) intend(ctx context.Context, u *work.Unit, bypassed []intentBypass, merge mergeOf) error {
	by := u.Actor()
	m.id = pushOf(m.repo.ID, u.Call().Request)
	if bypassed == nil {
		bypassed = []intentBypass{}
	}
	rules, err := json.Marshal(bypassed)
	if err != nil {
		return err
	}
	err = gitdb.New(u.Tx()).InsertCommitIntent(ctx, gitdb.InsertCommitIntentParams{
		OrgID: u.Organization(), ID: m.id, RepositoryID: m.repo.ID, Branch: m.branch, OldCommit: m.prepared.Old, NewCommit: m.prepared.Commit, Way: by.Via,
		ActorKind: string(by.Kind), Actor: by.Ref, Bypassed: rules, IsPullAsked: m.pull != nil, CreatedAt: u.Now(),
		PullRequestID: merge.pull, MergeMethod: merge.method, MergeHead: merge.head, DropBranch: merge.drop,
	})
	if err != nil {
		return err
	}
	return m.h.enqueueCommitSettle(ctx, u, commitTask{Intent: m.id.String(), Repository: m.repo.ID.String(), Branch: m.branch, Commit: m.prepared.Commit, IsMerge: merge.pull != nil, Source: merge.source, FirstAt: u.Now()})
}

// ask asks what the caller may do now, with no transaction open: the right to push, the right to open the pull request that was asked for, and
// what a push asks after for the pipelines it starts. A caller who lost one of the first two since the request began is refused. A failure to
// read the last is said and does not stop the commit, as it stops no push.
func (m *madeCommit) ask(ctx context.Context) error {
	if m.h.holds == nil {
		return errors.New("git: a commit needs to ask what its caller may do, and the server gave the module no way to")
	}
	needs := []string{permissionPush}
	if m.pull != nil {
		needs = append(needs, permissionOpenPull)
	}
	for _, permission := range needs {
		ok, err := m.h.holds(ctx, m.who, m.org, permission)
		switch {
		case err != nil:
			return notAuthorised(err)
		case !ok && permission == permissionPush:
			return problem(ErrNotFound) // as for anyone who may not push
		case !ok:
			return mayNotOpen()
		}
	}
	m.askRuns(ctx)
	return nil
}

// askRuns asks what a push asks after for the pipelines it starts.
func (m *madeCommit) askRuns(ctx context.Context) {
	m.held = []string{}
	ok, err := m.h.holds(ctx, m.who, m.org, permissionRunPipelines)
	if m.heldUnknown = err != nil; ok && err == nil {
		m.held = []string{permissionRunPipelines}
	}
}

// isRefused says whether the commit was refused after its intent was written; the third step answers why.
func (m *madeCommit) isRefused() bool { return m.refused != nil }

// stillMay says whether the caller may still have the commit made, and keeps the refusal when not. One the last judgement refused is not asked for.
func (m *madeCommit) stillMay(ctx context.Context) bool {
	if m.refused == nil {
		m.refused = m.ask(ctx)
	}
	return m.refused == nil
}

func mayNotOpen() error {
	return api.NewError("unprocessable", "You may not open a pull request in this Organization. Send the commit without one.")
}

// publish is the second step: Git moves the branch, with no transaction open. When a pull request was asked for, the two branches are then
// compared, as it is opened at what is read; a comparison that fails costs the pull request and not the commit, which is made. A commit that
// is not made is answered by the third step, which lets its intent go first. Only when it is not known whether it was made does the intent
// stay, for the job that finds out.
func (m *madeCommit) publish(ctx context.Context) error {
	if !m.stillMay(ctx) { // refused by the last judgement, or by what the caller may do now
		m.h.letGo(ctx, m.b, m.c, m.prepared)
		return nil
	}
	var err error
	m.published, err = m.b.PublishWrite(ctx, m.c, m.prepared)
	switch {
	case errors.Is(err, gitview.ErrUnknown):
		return commitProblem(err, CommitFilesBody{})
	case err != nil && !m.madeBeside(ctx, err):
		m.refused = commitProblem(err, CommitFilesBody{})
		return nil
	}
	m.compare(ctx)
	return nil
}

// repeat is the second step of a request whose commit is there already: nothing is given to Git.
func (m *madeCommit) repeat(ctx context.Context) error {
	if !m.stillMay(ctx) {
		return m.refused
	}
	m.compare(ctx)
	return nil
}

// madeBeside says whether a commit the branch would not take is there already: the same request sent twice in one second (a second click)
// makes one commit twice, and the branch takes it once. The other request records it, and this one answers with it.
func (m *madeCommit) madeBeside(ctx context.Context, refused error) bool {
	if !errors.Is(refused, gitview.ErrConflict) {
		return false
	}
	held, err := holdsMove(ctx, m.b, m.c, m.prepared.Ref, m.prepared.Drop, m.prepared.Commit)
	m.beside = err == nil && held
	m.prepared.Repeated = m.beside
	return m.beside
}

// holdsMove says whether the repository holds a move: the ref at the commit, or past it, and for a rename the old name gone too.
func holdsMove(ctx context.Context, b Writer, c gitview.Caller, ref, gone, commit string) (bool, error) {
	held, err := b.Holds(ctx, c, ref, commit)
	if err != nil || !held || gone == "" {
		return held, err
	}
	return b.Holds(ctx, c, gone, strings.Repeat("0", len(commit)))
}

func (m *madeCommit) compare(ctx context.Context) {
	if m.pull != nil {
		cmp, err := m.b.Compare(ctx, m.c, gitview.CompareQuery{Base: branchRefPrefix + m.pull.TargetBranch, Head: branchRefPrefix + m.pull.SourceBranch})
		m.cmp, m.compared = cmp, err == nil
	}
}

// record is the third step, in a unit of its own: the push is recorded, unless the job was first, and the pull request opened.
func (m *madeCommit) record(ctx context.Context, call *api.OrgCall) (any, error) {
	u := call.Unit
	if m.refused != nil {
		return CommitMadeBody{}, m.letGo(ctx, call)
	}
	ready, err := m.readyPull(ctx, u)
	if err != nil {
		return nil, err
	}
	// The order of the locks is the one of every unit: the pull lock of the repository, then the rows and the number of the push.
	if m.pull != nil {
		if err = lockPullRepository(ctx, u, m.repo.ID); err != nil {
			return nil, err
		}
	}
	if err = m.settle(ctx, u); err != nil {
		return nil, err
	}
	if m.ref {
		// A ref that was made is a 201; one removed or renamed, which made nothing new, a 200.
		call.SetStatus(201)
		if m.prepared.Drop != "" || strings.Trim(m.prepared.Commit, "0") == "" {
			call.SetStatus(200)
		}
		call.SetETag("")
		return refBody(m.prepared), nil
	}
	out := m.body()
	if m.pull != nil {
		if out.PullRequest, err = m.openPull(ctx, call, ready); err != nil {
			return nil, err
		}
	}
	call.SetStatus(201)
	if m.prepared.Repeated {
		call.SetStatus(200)
	}
	call.SetETag("")
	call.SetLocation("/v1/organizations/" + u.Slug() + "/git/repositories/" + m.repo.Name + "/commits/" + m.prepared.Commit)
	return out, nil
}

// letGo ends a commit that was refused after its intent was written: the intent goes, the refusal is put on the trail, and then it is answered.
func (m *madeCommit) letGo(ctx context.Context, call *api.OrgCall) error {
	if err := m.h.dropIntent(ctx, call.Unit, m.id); err != nil {
		return err
	}
	if m.refusal != nil {
		if err := call.Unit.Record(ctx, *m.refusal); err != nil {
			return err
		}
	}
	api.KeepAndRefuse(call, m.refused)
	return nil
}

// settle ends the intent of the request and records its commit; the commit another request made at the same time is that one's to record.
func (m *madeCommit) settle(ctx context.Context, u *work.Unit) error {
	if m.beside {
		return m.h.dropIntent(ctx, u, m.id)
	}
	return m.h.endIntent(ctx, u, m.id, moved{Published: m.published, held: m.held, heldUnknown: m.heldUnknown, own: !m.prepared.Repeated, branchStays: m.branchStays})
}

// again answers a request whose commit an earlier one like it made: it records it if that is still to be done, and opens the pull request if
// there is none.
func (m *madeCommit) again(ctx context.Context, call *api.OrgCall) (CommitMadeBody, error) {
	u := call.Unit
	err := m.stillThere(ctx, u)
	if err != nil {
		return CommitMadeBody{}, err
	}
	if m.floor, err = pushFloor(ctx, u); err != nil {
		return CommitMadeBody{}, err
	}
	m.id, err = gitdb.New(u.Tx()).CommitIntentOf(ctx, gitdb.CommitIntentOfParams{OrgID: u.Organization(), RepositoryID: m.repo.ID, Branch: m.branch, NewCommit: m.prepared.Commit})
	if err != nil && !tenancy.IsNoRows(err) {
		return CommitMadeBody{}, err
	}
	api.LaterUnit(call, m.repeat, m.record)
	return CommitMadeBody{}, nil
}

// sealedPull is the id and the sealed description of the pull request to open, made before any lock is taken.
type sealedPull struct {
	id     uuid.UUID
	sealed module.Sealed
}

func (m *madeCommit) readyPull(ctx context.Context, u *work.Unit) (out sealedPull, err error) {
	if m.pull == nil || !m.compared {
		return out, nil
	}
	if out.id, err = uuid.NewV7(); err != nil {
		return out, err
	}
	if out.sealed, err = m.h.sealBody(ctx, u, out.id, m.pull.Body); err != nil {
		return out, err
	}
	return out, m.h.warmKeys(ctx, u)
}

// openPull opens the pull request that was asked for, under the pull lock, or says why there is none. The commit is made whatever it says.
func (m *madeCommit) openPull(ctx context.Context, call *api.OrgCall, ready sealedPull) (*CommitPullState, error) {
	u, q := call.Unit, gitdb.New(call.Unit.Tx())
	num, err := q.OpenPullBetween(ctx, gitdb.OpenPullBetweenParams{OrgID: u.Organization(), RepositoryID: m.repo.ID, SourceBranch: m.pull.SourceBranch, TargetBranch: m.pull.TargetBranch})
	if err == nil {
		return &CommitPullState{Number: int(num)}, nil
	}
	if !tenancy.IsNoRows(err) {
		return nil, err
	}
	switch _, err = q.LiveByID(ctx, gitdb.LiveByIDParams{OrgID: u.Organization(), ID: m.repo.ID}); {
	case tenancy.IsNoRows(err):
		return &CommitPullState{Problem: "The repository was deleted meanwhile, so no pull request was opened."}, nil
	case err != nil:
		return nil, err
	case !m.compared:
		return &CommitPullState{Problem: "The commit is made. The branches could not be compared just now, so the pull request was not opened; open it from the branch."}, nil
	case m.cmp.Ahead == 0:
		return &CommitPullState{Problem: fmt.Sprintf("%s has nothing that %s lacks, so there is nothing to merge.", m.pull.SourceBranch, m.pull.TargetBranch)}, nil
	}
	made, err := m.h.insertPull(ctx, call, m.repo, branchRead{n: *m.pull, cmp: m.cmp}, ready.id, ready.sealed, m.floor)
	if pulls.Words(err) != "" {
		// A rule of pull requests refused it. The commit is made, and its record stands.
		return &CommitPullState{Problem: "The commit is made. The pull request was not opened: " + pullSentence(err)}, nil
	}
	if err != nil {
		return nil, err
	}
	return &CommitPullState{Number: made.Number}, nil
}

// commitProblem is the answer for a commit that was not made.
func commitProblem(err error, in CommitFilesBody) error {
	var c *gitview.Conflict
	switch {
	case errors.As(err, &c):
		return conflictAnswer(c, in)
	case errors.Is(err, gitview.ErrUnknown):
		return api.NewError("unavailable", "Git ended before it said whether the branch moved, so it is not known whether the commit was made. Send the same request again: it answers with the commit if it was, and makes it if it was not.").WithRetryAfter(5)
	case errors.Is(err, gitview.ErrTooLarge):
		return api.NewError("unprocessable", "The files of this commit are more than the server takes at once. Nothing was written. Commit them in several parts.")
	case errors.Is(err, gitview.ErrBusy):
		return api.NewError("unavailable", "The server is making as many commits as it may, or this one took too long. Nothing was written. Try again in a moment.").WithRetryAfter(5)
	}
	return browseProblem(err)
}

// maxNamedConflicts is the most files a conflict names, one violation each.
const maxNamedConflicts = 19

// conflictAnswer says where the branch is and which of the caller's files changed: one violation for the branch and one for each file, at the
// place in the request that named it.
func conflictAnswer(c *gitview.Conflict, in CommitFilesBody) error {
	out := []api.Violation{}
	if c.Tip != "" {
		out = append(out, api.Violation{Pointer: "/base", Message: c.Branch + " is at " + c.Tip})
	}
	for _, f := range c.Files {
		if len(out) > maxNamedConflicts {
			break
		}
		now := "is not there now"
		if f.Blob != "" {
			now = "is now " + f.Blob
		}
		at := "/changes"
		for i, ch := range in.Changes {
			if ch.Path == f.Path || ch.From == f.Path {
				at = fmt.Sprintf("/changes/%d", i)
				break
			}
		}
		out = append(out, api.Violation{Pointer: at, Message: fmt.Sprintf("%q %s", f.Path, now)})
	}
	return api.NewError("conflict", upperFirst(c.Detail)+".").WithViolations(out)
}

func upperFirst(s string) string {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// moved is what is known of a commit when it is recorded: what it changed, and what the one who made it held. Settled says the job records
// it, whose unit is the system's: the entry then names who pushed, and that a pull request that was asked for was not opened. Own says that Git
// told this very request that it moved the branch.
type moved struct {
	gitview.Published
	held        []string
	heldUnknown bool
	settled     bool
	own         bool
	// branchStays says of a merge this request did not make itself that its source branch is still there.
	branchStays bool
}

// endIntent records the commit of an intent and marks it, unless it is marked: whoever of its request and its job is second finds it so. The row
// stays until its job has looked.
//
// Several intents can be for one move: a branch that goes from one commit to another. A request whom Git told that it moved the branch
// answers for its own intent alone, whatever the others say: a branch that was put back takes the same commit once more, and both are
// pushes. Who only finds the commit on the branch (the job, or a request that is sent again) cannot say which of the intents moved it: it
// records none when one of them is recorded, and else one for all of them.
func (h *Hosting) endIntent(ctx context.Context, u *work.Unit, id uuid.UUID, done moved) error {
	q, org := gitdb.New(u.Tx()), u.Organization()
	rows, err := q.LockCommitMove(ctx, gitdb.LockCommitMoveParams{OrgID: org, ID: id})
	if err != nil {
		return err
	}
	own := slices.IndexFunc(rows, func(in gitdb.GitCommitIntent) bool { return in.ID == id })
	if own < 0 || rows[own].RecordedAt != nil {
		return nil
	}
	recorded := false
	for _, in := range rows {
		switch {
		case in.RecordedAt != nil:
			recorded = recorded || !done.own
		case in.ID == id || !done.own:
			if err = q.MarkCommitRecorded(ctx, gitdb.MarkCommitRecordedParams{OrgID: org, ID: in.ID, RecordedAt: u.Now()}); err != nil {
				return err
			}
		}
	}
	if recorded {
		return nil
	}
	in := rows[own]
	if !done.own {
		in.DropBranch = droppedWith(rows, in, done.branchStays)
	}
	return h.recordIntent(ctx, u, in, done)
}

// droppedWith is the source branch that went with a merge one of several intents made, nobody knows which: none while the branch is there, and
// else the one that any intent of the pull request asked to delete.
func droppedWith(rows []gitdb.GitCommitIntent, in gitdb.GitCommitIntent, stays bool) *string {
	if stays || in.PullRequestID == nil {
		return nil
	}
	for _, r := range rows {
		if r.DropBranch != nil && r.PullRequestID != nil && *r.PullRequestID == *in.PullRequestID {
			return r.DropBranch
		}
	}
	return nil
}

// dropIntent lets an intent go whose commit is not to be recorded.
func (*Hosting) dropIntent(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	return gitdb.New(u.Tx()).DeleteCommitIntent(ctx, gitdb.DeleteCommitIntentParams{OrgID: u.Organization(), ID: id})
}

// recordIntent records the commit of an intent as the push it is, for the one who made it.
func (h *Hosting) recordIntent(ctx context.Context, u *work.Unit, in gitdb.GitCommitIntent, done moved) error {
	var stored []intentBypass
	if err := json.Unmarshal(in.Bypassed, &stored); err != nil {
		return fmt.Errorf("git: the rules a commit bypassed: %w", err)
	}
	facts := map[string]any{"way": in.Way}
	if done.settled {
		facts["by_kind"], facts["by"], facts["pull_not_opened"] = in.ActorKind, in.Actor, in.IsPullAsked
	}
	by := pusher{kind: in.ActorKind, id: in.Actor, push: in.ID, facts: facts}
	var moved, left []api.RefBypass
	for _, b := range stored {
		if b.Gone {
			left = append(left, b.RefBypass)
		} else {
			moved = append(moved, b.RefBypass)
		}
	}
	ref, gone := intentRefs(in.Branch)
	updates := map[string]api.RefUpdate{ref: {
		Old: in.OldCommit, New: in.NewCommit, Changed: done.Changed, ChangedKnown: done.ChangedKnown, Held: done.held, HeldUnknown: done.heldUnknown, Bypassed: moved,
	}}
	if gone != "" {
		updates[gone] = api.RefUpdate{Old: in.NewCommit, New: strings.Repeat("0", len(in.NewCommit)), Held: done.held, HeldUnknown: done.heldUnknown, Bypassed: left}
	}
	if in.PullRequestID != nil {
		// The merge is recorded before its push is told of, so that the pull request does not follow the push that merged it.
		if err := recordMerge(ctx, u, in, done.settled); err != nil {
			return err
		}
		if in.DropBranch != nil {
			head := valueOf(in.MergeHead)
			updates[branchRefPrefix+*in.DropBranch] = api.RefUpdate{Old: head, New: strings.Repeat("0", len(head)), Held: done.held, HeldUnknown: done.heldUnknown}
		}
	}
	return h.recordPush(ctx, u, in.RepositoryID, updates, by)
}

// commitTask names a commit whose record is to be looked after. FirstAt is when the first job of the tries was queued.
type commitTask struct {
	Intent     string `json:"intent"`
	Repository string `json:"repository"`
	Branch     string `json:"branch"`
	Commit     string `json:"commit"`
	IsMerge    bool   `json:"is_merge,omitempty"`
	// Source is the source branch of a merge; a job of an earlier release names none.
	Source  string    `json:"source,omitempty"`
	Retries int32     `json:"retries"`
	FirstAt time.Time `json:"first_at"`
}

func (h *Hosting) enqueueCommitSettle(ctx context.Context, u *work.Unit, t commitTask) error {
	if h.jobs == nil {
		return errors.New("git: a commit needs the job queue, which the server gave the module none of")
	}
	wait := commitSettleAfter
	if t.Retries > 0 {
		wait = jobs.RetryDelay(int(t.Retries)+1, retipBackoff, retipBackoffMax)
	}
	_, err := h.jobs.EnqueueFor(ctx, u, KindCommitSettle, t, jobs.Delay(wait), jobs.DedupKey(fmt.Sprintf("commit-settle/%s/%d", t.Intent, t.Retries)))
	return err
}

func (h *Hosting) settleCommit(ctx context.Context, ref work.Ref, raw []byte) (jobs.Record, error) {
	return h.settleCommitFor(ctx, ref.Organization(), raw)
}

// settleCommitFor asks Git, with no transaction open, whether the branch holds the commit, and answers the unit that takes the intent: it
// records the push, or lets the intent go when Git never made it. It does all the second unit of the request does but the pull request.
func (h *Hosting) settleCommitFor(ctx context.Context, org uuid.UUID, raw []byte) (jobs.Record, error) {
	var t commitTask
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("git: the payload of the record of a commit: %w", err)
	}
	repository, err := parseRepository(t.Repository)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(t.Intent)
	if err != nil {
		return nil, fmt.Errorf("git: the record of a commit names no commit: %q", t.Intent)
	}
	held, stays, known := h.becameOf(ctx, gitview.Caller{Key: "commit-settle/" + org.String(), Organization: org, Repository: repository}, t)
	if cerr := ctx.Err(); cerr != nil {
		return nil, cerr
	}
	if !known {
		return h.settleCommitLater(repository, id, t), nil
	}
	return func(ctx context.Context, u *work.Unit) error {
		if t.IsMerge { // the order of the locks is the one of every unit: the pull lock, then the rows
			if err := h.enterMerge(ctx, u, repository); err != nil {
				return err
			}
		}
		if done, err := h.settled(ctx, u, id, t); done || err != nil {
			return err
		}
		if !held {
			return h.dropIntent(ctx, u, id)
		}
		if err := h.endIntent(ctx, u, id, moved{held: []string{}, heldUnknown: true, settled: true, branchStays: stays}); err != nil {
			return err
		}
		_, err := h.settled(ctx, u, id, t)
		return err
	}, nil
}

// becameOf reads what became of a commit: whether its branch holds it, and of a merge whether its source branch is still there. It is not known
// when the repository cannot be read now, and is asked again later.
func (h *Hosting) becameOf(ctx context.Context, who gitview.Caller, t commitTask) (held, stays, known bool) {
	b, err := h.browser()
	if err != nil {
		return false, false, false
	}
	budget, cancel := context.WithTimeout(ctx, branchReadBudget)
	defer cancel()
	// A rename is one step of Git: the new name holding the commit says it was made, and it is recorded even when somebody has made
	// the old name again since.
	ref, _ := intentRefs(t.Branch)
	if held, err = b.Holds(budget, who, ref, t.Commit); err != nil || !held || t.Source == "" {
		return held, false, err == nil
	}
	tip, err := branchTip(budget, b, who, t.Source)
	return held, tip != "", err == nil
}

// settled ends the job of a commit that is recorded, or whose intent is gone, and says whether it did. A recorded intent is removed once none of
// the same move is left to record, whose job must find it.
func (h *Hosting) settled(ctx context.Context, u *work.Unit, id uuid.UUID, t commitTask) (bool, error) {
	rows, err := gitdb.New(u.Tx()).LockCommitMove(ctx, gitdb.LockCommitMoveParams{OrgID: u.Organization(), ID: id})
	if err != nil {
		return false, err
	}
	own := slices.IndexFunc(rows, func(in gitdb.GitCommitIntent) bool { return in.ID == id })
	switch {
	case own < 0:
		return true, nil
	case rows[own].RecordedAt == nil:
		return false, nil
	case !slices.ContainsFunc(rows, func(in gitdb.GitCommitIntent) bool { return in.RecordedAt == nil }):
		return true, h.dropIntent(ctx, u, id)
	}
	t.Retries++
	return true, h.enqueueCommitSettle(ctx, u, t)
}

// settleCommitLater queues the next try while the commit is not recorded, and says so in an entry, once, when the tries have gone on for a day.
func (h *Hosting) settleCommitLater(repository, id uuid.UUID, t commitTask) jobs.Record {
	return func(ctx context.Context, u *work.Unit) error {
		if done, err := h.settled(ctx, u, id, t); done || err != nil {
			return err
		}
		if u.Now().Sub(t.FirstAt) < retipGiveUpAfter {
			t.Retries++
			return h.enqueueCommitSettle(ctx, u, t)
		}
		intent, err := gitdb.New(u.Tx()).GetCommitIntent(ctx, gitdb.GetCommitIntentParams{OrgID: u.Organization(), ID: id})
		if err != nil {
			return ignoreNoRows(err)
		}
		if err = h.dropIntent(ctx, u, id); err != nil {
			return err
		}
		facts := map[string]any{"old": intent.OldCommit, "new": intent.NewCommit, "by_kind": intent.ActorKind, "by": intent.Actor}
		ref, _ := intentRefs(intent.Branch)
		putRefName(facts, ref)
		return u.Record(ctx, entry.Entry{Kind: KindCommitUnsettled, Target: target(repository), Facts: facts})
	}
}

// uploadFile commits one file given as it is (gitUploadFile): the same commit as one of gitCommitFiles with one change. A file that
// is there is a conflict unless replace is asked, and then it is replaced as it is now.
func (h *Hosting) uploadFile(ctx context.Context, call *api.OrgCall, in api.Upload) (CommitMadeBody, error) {
	branch, _ := call.Query("branch")
	path, _ := call.Query("path")
	replace, _ := call.Query("replace")
	title := queryOr(call, "title", "Upload "+downloadName(path))
	change := FileChangeBody{Action: gitview.ActionAdd, Path: path, Stream: &gitview.Stream{Size: in.Size, Open: in.Reader}}
	made := CommitFilesBody{Branch: branch, NewBranch: queryOr(call, "new_branch", ""), Base: queryOr(call, "base", ""), Title: title}
	if replace == "true" {
		b, c, _, err := h.target(ctx, call)
		if err != nil {
			return CommitMadeBody{}, err
		}
		old, err := b.Blob(ctx, c, "refs/heads/"+branch, path)
		switch {
		case err == nil:
			change.Action, change.Blob = gitview.ActionUpdate, old.ID
		case !errors.Is(err, gitview.ErrNoPath):
			return CommitMadeBody{}, browseProblem(err)
		}
	}
	made.Changes = []FileChangeBody{change}
	return h.commitFiles(ctx, call, made)
}
