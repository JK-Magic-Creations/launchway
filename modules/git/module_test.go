package git_test

import (
	"bytes"
	"crypto/sha256"

	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/modulecalls/git/gitdbcalls"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

func TestTheWallSuitePassesTheGitModule(t *testing.T) {
	man := git.Module{}.Manifest()
	wall.Run(t, wall.Module[gitdb.Queries]{
		Name:       man.Name,
		Migrations: wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir},
		New:        func(tx tenancy.Tx) *gitdb.Queries { return gitdb.New(tx) },
		Calls:      gitdbcalls.Calls(),
		Seed: func(ctx context.Context, q *gitdb.Queries, org uuid.UUID, tag string) error {
			if _, err := q.NextPushOrder(ctx, gitdb.NextPushOrderParams{OrgID: org, ID: uuid.New()}); err != nil {
				return err
			}
			server, err := q.CreateServer(ctx, gitdb.CreateServerParams{
				OrgID: org, ID: uuid.New(), Name: tag, NameKey: []byte(tag), RunBy: "platform", State: "ready",
			})
			if err != nil {
				return err
			}
			for _, name := range []string{tag + "-one", tag + "-two"} {
				id := uuid.New()
				if strings.HasSuffix(name, "-one") {
					id = anchorRepo(org)
				}
				r, err := q.CreateRepository(ctx, gitdb.CreateRepositoryParams{
					OrgID: org, ID: id, Name: name, NameKey: []byte(name), Visibility: "private", DefaultBranch: "main", GitServerID: server.ID,
				})
				if err != nil {
					return err
				}
				if err = q.StorageWanted(ctx, gitdb.StorageWantedParams{OrgID: org, RepositoryID: r.ID, At: time.Now()}); err != nil {
					return err
				}
				if err = seedMirror(ctx, q, org, r.ID, strings.HasSuffix(name, "-one")); err != nil {
					return err
				}
				if err = seedPull(ctx, q, org, r.ID, tag); err != nil {
					return err
				}
				if err = q.InsertCommitIntent(ctx, commitIntent(org, r.ID)); err != nil {
					return err
				}
				if err = seedRefRule(ctx, q, org, &r.ID, "refs/heads/"+name); err != nil {
					return err
				}
				old := []byte(name + "-old")
				if err = q.AddAlias(ctx, gitdb.AddAliasParams{OrgID: org, ID: uuid.New(), RepositoryID: r.ID, NameKey: old}); err != nil {
					return err
				}
			}
			return seedRefRule(ctx, q, org, nil, "refs/tags/"+tag)
		},
		Tune: func(_ string, params any) { tuneGitParams(params) },
	})
}

// tuneGitParams gives the wall suite's parameters the values the tables' checks hold a row to; the suite's own are not ones a row can have.
func tuneGitParams(params any) {
	if tunePullParams(params) || tuneStorageParams(params) {
		return
	}
	// The values the table's checks hold a row to; the suite's own values are not ones a repository can have.
	switch p := params.(type) {
	case *gitdb.CreateRepositoryParams:
		p.Name, p.NameKey, p.Visibility, p.DefaultBranch = "tuned", []byte("tuned"), "private", "main"
	case *gitdb.CreateServerParams:
		p.Name, p.NameKey, p.RunBy, p.State = "tuned", []byte("tuned"), "customer", "pending"
	case *gitdb.CreateDefaultServerParams:
		p.Name, p.NameKey = "tuned", []byte("tuned")
	case *gitdb.UpdateRepositoryParams:
		p.Name, p.NameKey, p.Visibility, p.DefaultBranch = "tuned", []byte("tuned"), "private", "main"
	case *gitdb.RestoreRepositoryParams:
		p.Name, p.NameKey = "tuned", []byte("tuned")
	case *gitdb.AddAliasParams:
		p.NameKey = []byte("tuned")
	case *gitdb.CreateMirrorParams:
		p.TargetUrl, p.CredentialStore, p.CredentialKey, p.PruneMode, p.RefsFilter = "https://example.org/a.git", "vault", "k", "off", []string{"refs/heads/"}
	case *gitdb.CreateRefRuleParams:
		p.RepositoryID = nil
		p.Pattern, p.CreatorIds, p.BypassIds, p.BypassReason = "refs/heads/tuned", []uuid.UUID{}, []uuid.UUID{}, ""
	case *gitdb.UpdateRefRuleParams:
		p.Pattern, p.CreatorIds, p.BypassIds, p.BypassReason = "refs/heads/tuned", []uuid.UUID{}, []uuid.UUID{}, ""
	case *gitdb.CreateMirrorStateParams:
		p.ID = stateless(p.OrgID)
	case *gitdb.SetMirrorScheduleParams:
		p.ID = stateless(p.OrgID)
	case *gitdb.UpdateMirrorParams:
		p.TargetUrl, p.CredentialStore, p.CredentialKey, p.PruneMode, p.RefsFilter = "https://example.org/a.git", "vault", "k", "off", []string{"refs/heads/"}
	}
}

// tuneStorageParams tunes the arguments of the queries of the repositories that are waited for, and says whether it did.
func tuneStorageParams(params any) bool {
	switch p := params.(type) {
	case *gitdb.StorageWantedParams:
		p.RepositoryID = anchorRepo(p.OrgID)
	case *gitdb.StorageFailedParams:
		p.RepositoryID, p.Reason = anchorRepo(p.OrgID), "tuned"
	case *gitdb.StorageMadeParams:
		p.RepositoryID = anchorRepo(p.OrgID)
	case *gitdb.StorageWaitingParams:
		p.After = uuid.Nil
	case *gitdb.StorageMadeOfParams:
		p.Ids = []uuid.UUID{anchorRepo(p.OrgID)}
	case *gitdb.StorageOfParams:
		p.Ids = []uuid.UUID{anchorRepo(p.OrgID)}
	default:
		return false
	}
	return true
}

// tunePullParams tunes the arguments of the queries of pull requests, and says whether it did. The attack names the values of the other
// Organization (its branches, whose names sort first, and its anchor ids, which sort first among its ids), so a control run and an attack
// run both reach the rows they are about: a claim finds the one pending revision the seed left, a settle finds the claimed one, an advance
// finds the branch, and an insert has a pull request to belong to.
func tunePullParams(params any) bool {
	switch p := params.(type) {
	case *gitdb.InsertCommitIntentParams:
		*p = commitIntent(p.OrgID, anchorRepo(p.OrgID))
	case *gitdb.CommitIntentOfParams:
		p.Branch, p.NewCommit = "main", orgSha(p.OrgID, "new")
	case *gitdb.InsertPullRequestParams:
		p.RepositoryID, p.Number, p.BodySealed = anchorRepo(p.OrgID), 9000, crypttest.Envelope()
		p.Title, p.SourceBranch, p.TargetBranch, p.Head, p.Base, p.AuthorActorKind = "tuned", "tuned-source", "tuned-target", sha, sha, "person"
	case *gitdb.UpdatePullRequestTextParams:
		p.BodySealed = crypttest.Envelope()
	case *gitdb.InsertPullRevisionParams:
		p.RepositoryID, p.PullRequestID, p.Seq = anchorRepo(p.OrgID), anchorPull(p.OrgID), 9000
		p.Head, p.Base, p.ActorKind, p.PusherKind = sha, sha, "person", ptr("person")
	case *gitdb.TakePullNumberParams:
		p.RepositoryID = anchorRepo(p.OrgID)
	case *gitdb.InsertPendingPullRevisionsParams:
		p.RepositoryID, p.ActorKind, p.Actor = anchorRepo(p.OrgID), "person", uuid.New()
		p.Ids, p.PullRequestIds, p.Seqs = []uuid.UUID{uuid.New()}, []uuid.UUID{anchorPull(p.OrgID)}, []int32{pendingSeq + 1}
		p.Heads, p.Bases, p.Sides, p.PusherKind = []string{sha}, []string{sha}, []string{"source"}, ptr("person")
	case *gitdb.ClaimPendingPullRevisionsParams:
		p.RepositoryID, p.PageSize, p.LeaseBefore, p.Now = anchorRepo(p.OrgID), 50, claimTime.Add(time.Hour), claimTime.Add(2*time.Hour)
	case *gitdb.SettlePullRevisionParams:
		p.ClaimedAt = claimTime
	case *gitdb.FollowPushOnPullsParams:
		p.NewID, p.PushOrder = "f"+sha[1:], 1<<40
	case *gitdb.PullsToFollowParams:
		p.PushOrder = 1 << 40
	case *gitdb.SetPullsToBranchTipParams:
		p.Tip, p.PushOrder = "f"+sha[1:], 1<<40
	case *gitdb.PullsPastPushElsewhereParams:
		p.Tip, p.PushOrder = "f"+sha[1:], -1
	case *gitdb.SetPullRequestTipsParams:
		p.Head, p.Base = "e"+sha[1:], "e"+sha[1:]
	default:
		return tuneReviewParams(params)
	}
	return true
}

// tuneReviewParams tunes the arguments of the queries of reviews and checks, and says whether it did.
func tuneReviewParams(params any) bool {
	switch p := params.(type) {
	case *gitdb.RecordBranchPushParams:
		p.RepositoryID, p.Branch, p.Commit, p.ActorKind = anchorRepo(p.OrgID), "pushed", sha, "person"
	case *gitdb.SavePullCheckParams:
		p.RepositoryID, p.PullRequestID, p.Name, p.Head, p.Base = anchorRepo(p.OrgID), anchorPull(p.OrgID), "build", sha, sha
		p.State, p.Most = "passed", 10
	case *gitdb.InsertPullReviewParams:
		p.RepositoryID, p.PullRequestID, p.Revision, p.Head = anchorRepo(p.OrgID), anchorPull(p.OrgID), 1, sha
		p.Verdict, p.ActorKind, p.BodySealed = "approve", "person", crypttest.Envelope()
	case *gitdb.DismissPullReviewParams:
		p.DismissedReasonSealed = crypttest.Envelope()
	case *gitdb.AskPullReviewerParams:
		p.PullRequestID = anchorPull(p.OrgID)
	case *gitdb.InsertPullThreadParams:
		p.RepositoryID, p.PullRequestID, p.Revision, p.AtCommit, p.LinesSealed = anchorRepo(p.OrgID), anchorPull(p.OrgID), 1, sha, crypttest.Envelope()
		p.Path, p.Side, p.StartLine, p.Line = "b.txt", "new", 1, 2
	case *gitdb.InsertPullCommentParams:
		p.RepositoryID, p.PullRequestID, p.ThreadID, p.Seq = anchorRepo(p.OrgID), anchorPull(p.OrgID), anchorThread(p.OrgID), 9000
		p.BodySealed, p.ActorKind = crypttest.Envelope(), "person"
	case *gitdb.MarkPullViewedParams:
		p.RepositoryID, p.PullRequestID, p.Path, p.Change, p.Most = anchorRepo(p.OrgID), anchorPull(p.OrgID), "b.txt", strings.Repeat("d", 64), 100
	case *gitdb.CountPullCommentParams:
		p.Cap = 100
	case *gitdb.EditPullCommentParams:
		p.BodySealed = crypttest.Envelope()
	case *gitdb.PullThreadsToPlaceParams:
		p.Head, p.MergeBase = sha, sha
	case *gitdb.PlacePullThreadParams:
		p.Was, p.SeenCommit, p.SeenStartLine, p.SeenLine = orgSha(p.OrgID, "head"), sha, 1, 1
	case *gitdb.PullHeadPusherParams:
		p.Head = orgSha(p.OrgID, "head")
	case *gitdb.PullHeadBringersParams:
		p.Head, p.Cap = orgSha(p.OrgID, "head"), 100
	default:
		return false
	}
	return true
}

// serverWorld is the module loaded and started as the server does it, in a cell with its tables and one Organization, served
// over HTTP by the API part.
type serverWorld struct {
	cell  *wall.Cell
	scope tenancy.Scope
	rec   *recordtest.MemoryRecorder
	units *work.Checker
	ts    *httptest.Server
	// clk is the server's clock, which a test moves.
	clk *clock.Fake
	// appURL is the address of the database the world runs on, to watch what the other sessions of it do.
	appURL string
	// keyClk is the clock of the key service, which a test moves to empty the cache of keys (a cold cache calls the key service); keyHold stops
	// the first call to the key service after it is armed, as a key service that answers slowly does.
	keyClk  *clock.Fake
	keyHold *holds
}

type anyone struct{}

func (anyone) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return api.Principal{ID: uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"), Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
	}
	return api.Principal{}, api.ErrUnauthenticated
}

type everything struct{}

func (everything) Authorize(context.Context, api.AuthzRequest) error { return nil }

func newServerWorld(t *testing.T) *serverWorld { return newServerWorldTuned(t) }

// newServerWorldTuned is newServerWorld with changes to the server's configuration.
func newServerWorldTuned(t *testing.T, tune ...func(*api.Config)) *serverWorld {
	t.Helper()
	return newServerWorldWith(t, git.RecordsOnly(git.Module{}), tune...)
}

// newServerWorldWith is newServerWorld with the module given, for the tests that start it another way.
func newServerWorldWith(t *testing.T, mod module.Module, tune ...func(*api.Config)) *serverWorld {
	t.Helper()
	// The key service's provider can be held (the first call after the test arms it waits until the test lets it go) and its cache emptied by
	// moving its clock, so that a call that needs the keys of the Organization reaches the provider.
	keyHold := newHolds()
	keys, keyClk := crypttest.NewHeld(t, keyHold.holdFirst)
	started := moduletest.StartWith(t, keys, mod)
	participants := append([]tenancy.Participant{keys.Participant()}, started.Set.Participants(clock.NewFake(time.Now()))...)
	man := git.Module{}.Manifest()
	cell, appURL := wall.NewCellWith(t, wall.Pool{Participants: participants},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	rec := recordtest.Memory()
	if err := errors.Join(api.DeclareKinds(rec.Registry()), started.Set.DeclareKinds(rec.Registry())); err != nil {
		t.Fatal(err)
	}
	units := wall.Checker(t, cell, man.Bookkeeping...)
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	cfg := api.Config{
		Modules: started.API(), Units: units, Organizations: api.CellOrganizations(cell), Authenticator: anyone{}, Authorizer: everything{},
		Clock: clk, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)}, Recorder: rec, Crypt: keys, Ready: started.Ready(),
	}
	withStationPermission(&cfg)
	for _, f := range tune {
		f(&cfg)
	}
	srv, err := api.NewServer(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &serverWorld{cell: cell, scope: scope, rec: rec, units: units, ts: ts, clk: clk, appURL: appURL, keyClk: keyClk, keyHold: keyHold}
}

// allowPublic has the Organization allow public resources, which it does not until its Project settings say so.
func (w *serverWorld) allowPublic(t *testing.T) {
	t.Helper()
	script, err := os.ReadFile("testdata/allow_public.sql")
	if err != nil {
		t.Fatal(err)
	}
	testlib.Seed(t, w.appURL, w.scope.Organization().ID(), string(script))
}

type answer struct {
	status int
	etag   string
	body   map[string]any
}

// call sends a request to the Organization's routes of the module and reads the answer.
func (w *serverWorld) call(t *testing.T, method, path, body string, header ...string) answer {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, w.ts.URL+"/v1/organizations/acme/git"+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer x")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := w.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	out := answer{status: res.StatusCode, etag: res.Header.Get("ETag"), body: map[string]any{}}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &out.body); err != nil {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, raw)
		}
	}
	return out
}

// callIn is call for the Organization given, for a request with no body.
func (w *serverWorld) callIn(t *testing.T, org, method, path string) answer {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, w.ts.URL+"/v1/organizations/"+org+"/git"+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer x")
	res, err := w.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	return answer{status: res.StatusCode}
}

func (w *serverWorld) kinds() []entry.Kind {
	var out []entry.Kind
	for _, r := range w.rec.Entries() {
		out = append(out, r.Kind)
	}
	return out
}

// expect fails the test unless the answer has the status and, for each pair of the fields, the field of the body whose text is
// the value (or, for a key that ends in "~", contains it).
func expect(t *testing.T, label string, a answer, status int, fields ...string) {
	t.Helper()
	bad := a.status != status
	for i := 0; i+1 < len(fields); i += 2 {
		key, want := fields[i], fields[i+1]
		if k, ok := strings.CutSuffix(key, "~"); ok {
			bad = bad || !strings.Contains(fmt.Sprint(a.body[k]), want)
		} else {
			bad = bad || fmt.Sprint(a.body[key]) != want
		}
	}
	if bad {
		t.Fatalf("%s: want %d %v, got %+v", label, status, fields, a)
	}
}

// object is a field of the body that is an object, failing the test when it is not.
func object(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("not an object: %v", v)
	}
	return m
}

// items is the list of items of a page, failing the test when there is none.
func items(t *testing.T, a answer) []any {
	t.Helper()
	list, ok := a.body["items"].([]any)
	if !ok {
		t.Fatalf("not a page: %+v", a)
	}
	return list
}

func key() string { return uuid.NewString() }

// A creation answers with safe defaults on the default Git server; a name taken in any case, a bad name, and a Git server that
// is not ready or not registered are refused in plain words.
func TestTheCreateOperationMakesARepositoryAndRefusesWhatItCannotMake(t *testing.T) {
	w := newServerWorld(t)
	made := w.call(t, "POST", "/repositories", `{"name":"Payments"}`, "Idempotency-Key", key())
	expect(t, "create", made, 201, "name", "Payments", "visibility", "private", "default_branch", "main")
	if made.body["git_server"] == nil {
		t.Errorf("no Git server: %+v", made)
	}
	expect(t, "the name in another case", w.call(t, "POST", "/repositories", `{"name":"payments"}`, "Idempotency-Key", key()), 409, "code", "already_exists")
	expect(t, "a bad name", w.call(t, "POST", "/repositories", `{"name":"x.git"}`, "Idempotency-Key", key()), 422)
	office := w.call(t, "POST", "/servers", `{"name":"office"}`, "Idempotency-Key", key())
	expect(t, "register a Git server", office, 201, "name", "office", "run_by", "customer", "state", "pending", "default", "false")
	onOffice := `{"name":"edge","git_server":"` + fmt.Sprint(office.body["id"]) + `"}`
	expect(t, "a Git server that is not ready", w.call(t, "POST", "/repositories", onOffice, "Idempotency-Key", key()), 422, "detail~", "not ready")
	unknown := `{"name":"edge","git_server":"` + uuid.NewString() + `"}`
	expect(t, "a Git server that is not registered", w.call(t, "POST", "/repositories", unknown, "Idempotency-Key", key()), 422, "detail~", "no Git server")
	expect(t, "a Git server that is no id, refused by the contract", w.call(t, "POST", "/repositories", `{"name":"edge","git_server":"x"}`, "Idempotency-Key", key()), 400)
	servers := w.call(t, "GET", "/servers", "")
	expect(t, "Git servers", servers, 200)
	if n := len(items(t, servers)); n != 2 {
		t.Errorf("Git servers: %d", n)
	}
	want := []entry.Kind{git.KindServerRegistered, git.KindRefRuleCreated, git.KindCreated, entry.CallKind, git.KindServerRegistered, entry.CallKind}
	if got := w.kinds(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("entries %v", got)
	}
}

// A change needs the version read (If-Match), answers with a new version, and the old name keeps leading to the repository.
func TestTheChangeOperationNeedsTheVersionReadAndKeepsTheOldName(t *testing.T) {
	w := newServerWorld(t)
	expect(t, "create", w.call(t, "POST", "/repositories", `{"name":"payments"}`, "Idempotency-Key", key()), 201)
	got := w.call(t, "GET", "/repositories/PAYMENTS", "")
	expect(t, "get", got, 200, "name", "payments")
	expect(t, "a change without If-Match", w.call(t, "PATCH", "/repositories/payments", `{"name":"billing"}`, "Idempotency-Key", key()), 428)
	renamed := w.call(t, "PATCH", "/repositories/payments", `{"name":"billing","archived":true}`, "If-Match", got.etag, "Idempotency-Key", key())
	expect(t, "rename", renamed, 200, "name", "billing", "archived", "true")
	if renamed.etag == "" || renamed.etag == got.etag {
		t.Errorf("the version: %q after %q", renamed.etag, got.etag)
	}
	expect(t, "a change at the old version", w.call(t, "PATCH", "/repositories/billing", `{"archived":true}`, "If-Match", got.etag, "Idempotency-Key", key()), 412)
	expect(t, "the old name", w.call(t, "GET", "/repositories/payments", ""), 200, "name", "billing")
	// A change addressed by an old name is refused with the current name, so a script cannot change the wrong repository unseen.
	expect(t, "a change at the old name", w.call(t, "PATCH", "/repositories/payments", `{"archived":true}`, "If-Match", renamed.etag, "Idempotency-Key", key()), 409, "code", "conflict", "detail~", `"billing"`)
	expect(t, "a deletion at the old name", w.call(t, "DELETE", "/repositories/payments", "", "If-Match", renamed.etag), 409, "detail~", `"billing"`)
	expect(t, "a creation at the old name", w.call(t, "POST", "/repositories", `{"name":"payments"}`, "Idempotency-Key", key()), 409, "detail~", "release")
	released := w.call(t, "POST", "/repositories/billing/release-old-name", `{"name":"payments"}`, "If-Match", renamed.etag, "Idempotency-Key", key())
	expect(t, "release the old name", released, 200, "name", "billing")
	expect(t, "the released name", w.call(t, "GET", "/repositories/payments", ""), 404)
	expect(t, "no such repository", w.call(t, "GET", "/repositories/nothing", ""), 404)
	want := []entry.Kind{git.KindServerRegistered, git.KindRefRuleCreated, git.KindCreated, entry.CallKind, git.KindRenamed, git.KindArchived, entry.CallKind, git.KindOldNameReleased, entry.CallKind}
	if got := w.kinds(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("entries\n got %v\nwant %v", got, want)
	}
}

// The visibility is set by its own operation, with the version read, and by no other: creation takes only private and a change
// that names the visibility is not in the contract.
func TestTheVisibilityIsSetByItsOwnOperationOnly(t *testing.T) {
	w := newServerWorld(t)
	expect(t, "a repository made public", w.call(t, "POST", "/repositories", `{"name":"open","visibility":"public"}`, "Idempotency-Key", key()), 400)
	made := w.call(t, "POST", "/repositories", `{"name":"payments","visibility":"private"}`, "Idempotency-Key", key())
	expect(t, "create", made, 201, "visibility", "private")
	got := w.call(t, "GET", "/repositories/payments", "")
	expect(t, "a change that names the visibility", w.call(t, "PATCH", "/repositories/payments", `{"visibility":"public"}`, "If-Match", got.etag, "Idempotency-Key", key()), 400)
	expect(t, "the visibility without If-Match", w.call(t, "PUT", "/repositories/payments/visibility", `{"visibility":"public"}`, "Idempotency-Key", key()), 428)
	expect(t, "a value that is none", w.call(t, "PUT", "/repositories/payments/visibility", `{"visibility":"secret"}`, "If-Match", got.etag, "Idempotency-Key", key()), 400)
	expect(t, "a blind change", w.call(t, "PUT", "/repositories/payments/visibility", `{"visibility":"public"}`, "If-Match", "*", "Idempotency-Key", key()), 412)
	expect(t, "a blind change among tags", w.call(t, "PUT", "/repositories/payments/visibility", `{"visibility":"public"}`, "If-Match", got.etag+`, *`, "Idempotency-Key", key()), 412)
	expect(t, "still private after the blind changes", w.call(t, "GET", "/repositories/payments", ""), 200, "visibility", "private")
	expect(t, "public where the Organization does not allow it", w.call(t, "PUT", "/repositories/payments/visibility", `{"visibility":"public"}`, "If-Match", got.etag, "Idempotency-Key", key()), 422, "detail~", "does not allow public repositories")
	w.allowPublic(t)
	set := w.call(t, "PUT", "/repositories/payments/visibility", `{"visibility":"public"}`, "If-Match", got.etag, "Idempotency-Key", key())
	expect(t, "set public", set, 200, "visibility", "public", "name", "payments")
	if set.etag == "" || set.etag == got.etag {
		t.Errorf("the version: %q after %q", set.etag, got.etag)
	}
	expect(t, "the visibility at the old version", w.call(t, "PUT", "/repositories/payments/visibility", `{"visibility":"private"}`, "If-Match", got.etag, "Idempotency-Key", key()), 412)
	expect(t, "read back", w.call(t, "GET", "/repositories/payments", ""), 200, "visibility", "public")
}

// Ported from the original's trash test: a deleted repository goes to the trash, is restored under another name when its own is
// taken, and is purged only with its exact name typed, once.
func TestTheTrashOperationsRestoreAndPurgeWhatTheTrashHolds(t *testing.T) {
	w := newServerWorld(t)
	made := w.call(t, "POST", "/repositories", `{"name":"billing"}`, "Idempotency-Key", key())
	expect(t, "create", made, 201)
	id := fmt.Sprint(made.body["id"])
	expect(t, "delete", w.call(t, "DELETE", "/repositories/billing", "", "If-Match", made.etag), 200, "id", id)
	expect(t, "a repository in the trash", w.call(t, "GET", "/repositories/billing", ""), 404)
	trash := w.call(t, "GET", "/trash", "")
	expect(t, "trash", trash, 200)
	held := items(t, trash)
	if len(held) != 1 {
		t.Fatalf("trash holds %d", len(held))
	}
	etag := fmt.Sprint(object(t, held[0])["etag"])
	expect(t, "create again", w.call(t, "POST", "/repositories", `{"name":"billing"}`, "Idempotency-Key", key()), 201)
	expect(t, "restore without If-Match", w.call(t, "POST", "/trash/"+id+"/restore", `{}`, "Idempotency-Key", key()), 428)
	expect(t, "restore onto a taken name", w.call(t, "POST", "/trash/"+id+"/restore", `{}`, "If-Match", etag, "Idempotency-Key", key()), 409, "detail~", "another name")
	back := w.call(t, "POST", "/trash/"+id+"/restore", `{"name":"billing-old"}`, "If-Match", etag, "Idempotency-Key", key())
	expect(t, "restore", back, 200, "name", "billing-old")
	again := w.call(t, "DELETE", "/repositories/billing-old", "", "If-Match", back.etag)
	expect(t, "delete again", again, 200, "etag", again.etag)
	expect(t, "purge from the stale read", w.call(t, "POST", "/trash/"+id+"/purge", `{"confirm":"billing-old"}`, "If-Match", etag, "Idempotency-Key", key()), 412)
	expect(t, "purge with the wrong name", w.call(t, "POST", "/trash/"+id+"/purge", `{"confirm":"billing"}`, "If-Match", again.etag, "Idempotency-Key", key()), 422)
	expect(t, "purge", w.call(t, "POST", "/trash/"+id+"/purge", `{"confirm":"billing-old"}`, "If-Match", again.etag, "Idempotency-Key", key()), 204)
	expect(t, "purge twice", w.call(t, "POST", "/trash/"+id+"/purge", `{"confirm":"billing-old"}`, "If-Match", again.etag, "Idempotency-Key", key()), 404)
	want := []entry.Kind{
		git.KindServerRegistered, git.KindRefRuleCreated, git.KindCreated, entry.CallKind, git.KindTrashed, entry.CallKind, git.KindRefRuleCreated, git.KindCreated, entry.CallKind,
		git.KindRestored, entry.CallKind, git.KindTrashed, entry.CallKind, git.KindPurged, entry.CallKind,
	}
	if got := w.kinds(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("entries\n got %v\nwant %v", got, want)
	}
}

func TestTheListOperationPagesInNameOrderAndKeepsToItsPrefix(t *testing.T) {
	w := newServerWorld(t)
	for _, n := range []string{"beta", "alpha", "al-two", "gamma"} {
		expect(t, "create "+n, w.call(t, "POST", "/repositories", `{"name":"`+n+`"}`, "Idempotency-Key", key()), 201)
	}
	names := func(query string) []string {
		var out []string
		for path := "/repositories?limit=1" + query; ; {
			a := w.call(t, "GET", path, "")
			expect(t, "list", a, 200)
			for _, it := range items(t, a) {
				out = append(out, fmt.Sprint(object(t, it)["name"]))
			}
			next, ok := a.body["next_cursor"].(string)
			if !ok {
				return out
			}
			path = "/repositories?limit=1" + query + "&cursor=" + next
		}
	}
	if got := fmt.Sprint(names("")); got != "[al-two alpha beta gamma]" {
		t.Errorf("list %s", got)
	}
	if got := fmt.Sprint(names("&prefix=AL")); got != "[al-two alpha]" {
		t.Errorf("search %s", got)
	}
}

// The module's part in the deletion of an Organization erases its repositories and old names, more than one batch of them, and
// leaves another Organization's alone.
func TestTheModuleErasesWhatItKeepsOfADeletedOrganization(t *testing.T) {
	w := newServerWorld(t)
	other := wall.NewOrganization(t, w.cell, "other")
	man := git.Module{}.Manifest()
	units := worktest.Units{Module: man.Name, Recorder: w.rec, Checker: w.units}
	h, _ := onDisk(t, git.Config{})
	person := actortest.User(t.Context(), uuid.New(), uuid.New())
	if err := units.Do(person, w.scope, false, func(ctx context.Context, u *work.Unit) error {
		for i := range 600 {
			r, err := h.Create(ctx, u, git.NewRepository{Name: fmt.Sprintf("r%d", i)})
			if err == nil && i%2 == 0 {
				_, err = h.Update(ctx, u, r.ID, r.Version, git.Change{Name: ptr(fmt.Sprintf("renamed%d", i))})
			}
			if err == nil && i < 50 {
				// A pull request with a revision on the first fifty: with steps of 20 their erasure takes several, a batch of revisions and a
				// batch of pull requests at a time, and no repository takes them all with it in one cascade.
				err = seedPull(ctx, gitdb.New(u.Tx()), u.Organization(), r.ID, "erase")
			}
			if err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := units.Do(person, other, false, func(ctx context.Context, u *work.Unit) error {
		_, err := h.Create(ctx, u, git.NewRepository{Name: "stays"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	wall.DeleteOrganization(t, w.cell, w.scope, 20)
	if err := units.Do(person, other, true, func(ctx context.Context, u *work.Unit) error {
		r, _, err := h.Find(ctx, u, "stays")
		if err == nil && r.Name != "stays" {
			err = errors.New("another repository")
		}
		return err
	}); err != nil {
		t.Errorf("another Organization's repository: %v", err)
	}
}

// withStationPermission gives the server the one thing of the identity part the module's Station routes need to be a valid contract:
// the permission Stations hold, which the identity part declares in the server.
func withStationPermission(cfg *api.Config) {
	core := api.CoreContract()
	core.Data = bytes.Replace(core.Data, []byte("x-launchway-permissions:\n"), []byte("x-launchway-permissions:\n  stations.work:\n    description: \"Lets a Station work its pool.\"\n    held: station\n"), 1)
	cfg.Core = &core
}

// seedMirror gives a repository a push mirror, as the wall suite needs a row in every table. With pending it also makes a mirror that
// has no state yet.
func seedMirror(ctx context.Context, q *gitdb.Queries, org, repo uuid.UUID, pending bool) error {
	id := uuid.New()
	if _, err := q.CreateMirror(ctx, gitdb.CreateMirrorParams{
		OrgID: org, ID: id, RepositoryID: repo, TargetUrl: "https://example.org/a.git", CredentialStore: "vault", CredentialKey: "k",
		PoolID: uuid.New(), PruneMode: "off", RefsFilter: []string{"refs/heads/"}, IsEnabled: true, Now: time.Now(),
	}); err != nil {
		return err
	}
	if _, err := q.CreateMirrorState(ctx, gitdb.CreateMirrorStateParams{OrgID: org, ID: id, Now: time.Now()}); err != nil {
		return err
	}
	if err := q.SetMirrorSchedule(ctx, gitdb.SetMirrorScheduleParams{OrgID: org, ID: id, DueAt: time.Now()}); err != nil {
		return err
	}
	if !pending {
		return nil
	}
	// A second mirror with no state yet, whose id is known, so the suite's call that makes a state has a mirror to make it for.
	_, err := q.CreateMirror(ctx, gitdb.CreateMirrorParams{
		OrgID: org, ID: stateless(org), RepositoryID: repo, TargetUrl: "https://example.org/b.git", CredentialStore: "vault", CredentialKey: "k",
		PoolID: uuid.New(), PruneMode: "off", RefsFilter: []string{"refs/heads/"}, IsEnabled: true, Now: time.Now(),
	})
	return err
}

// stateless is the id of the mirror of an Organization that the wall suite's seed leaves without a state.
func stateless(org uuid.UUID) uuid.UUID { return uuid.NewSHA1(org, []byte("stateless")) }

// sha is a commit id the tables' checks accept.
const sha = "0123456789abcdef0123456789abcdef01234567"

// claimTime is when the seed's pending revision was claimed, and pendingSeq the number of that revision.
var claimTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

const pendingSeq = 2

// commitIntent is a commit of files that is not recorded yet, with the values the table holds a row to.
func commitIntent(org, repo uuid.UUID) gitdb.InsertCommitIntentParams {
	return gitdb.InsertCommitIntentParams{OrgID: org, ID: uuid.New(), RepositoryID: repo, Branch: "main", OldCommit: orgSha(org, "old"), NewCommit: orgSha(org, "new"),
		Way: "api", ActorKind: "person", Actor: uuid.New(), Bypassed: []byte("[]"), CreatedAt: time.Now()}
}

// seedPull gives a repository a pull request with a revision of its own, and the anchor repository also a pending revision that a job has
// claimed. Every Organization has different branches, titles and commits, so what the attack names of the other's is not the attacker's own;
// the branches begin with "0-", which sorts before any other text, so the attack's arguments reach them.
func seedPull(ctx context.Context, q *gitdb.Queries, org, repo uuid.UUID, tag string) error {
	n, err := q.TakePullNumber(ctx, gitdb.TakePullNumberParams{OrgID: org, ID: uuid.New(), RepositoryID: repo})
	if err != nil {
		return err
	}
	id := uuid.New()
	anchor := repo == anchorRepo(org)
	if anchor {
		id = anchorPull(org)
	}
	head, base := orgSha(org, "head"), orgSha(org, "base")
	if _, err = q.InsertPullRequest(ctx, gitdb.InsertPullRequestParams{
		OrgID: org, ID: id, RepositoryID: repo, Number: n, Title: "0-title-" + tag, BodySealed: crypttest.Envelope(),
		SourceBranch: "0-source-" + tag, TargetBranch: "0-target-" + tag,
		Head: head, Base: base, MergeBase: base, AuthorActorKind: "person", AuthorPrincipal: uuid.New(), Now: time.Now(),
	}); err != nil {
		return err
	}
	if err = q.InsertPullRevision(ctx, gitdb.InsertPullRevisionParams{
		OrgID: org, ID: uuid.New(), RepositoryID: repo, PullRequestID: id, Seq: 1, Head: head, Base: base, ActorKind: "person", Actor: uuid.New(), Now: time.Now(),
	}); err != nil {
		return err
	}
	if err = q.RecordBranchPush(ctx, gitdb.RecordBranchPushParams{OrgID: org, ID: uuid.New(), RepositoryID: repo, Branch: "0-source-" + tag, Commit: head, ActorKind: "person", Actor: uuid.New(), Now: time.Now()}); err != nil {
		return err
	}
	if err = seedReview(ctx, q, org, repo, id, head); err != nil || !anchor {
		return err
	}
	if err = q.InsertPendingPullRevisions(ctx, gitdb.InsertPendingPullRevisionsParams{
		OrgID: org, RepositoryID: repo, ActorKind: "person", Actor: uuid.New(), Now: time.Now(),
		Ids: []uuid.UUID{anchorRevision(org)}, PullRequestIds: []uuid.UUID{id}, Seqs: []int32{pendingSeq}, Heads: []string{head}, Bases: []string{base}, Sides: []string{"source"},
	}); err != nil {
		return err
	}
	claimed, err := q.ClaimPendingPullRevisions(ctx, gitdb.ClaimPendingPullRevisionsParams{OrgID: org, RepositoryID: repo, LeaseBefore: claimTime, PageSize: 10, Now: claimTime})
	if err != nil {
		return err
	}
	if len(claimed) != 1 {
		return fmt.Errorf("the seed claimed %d pending revisions, want 1", len(claimed))
	}
	return nil
}

// seedReview gives a pull request a review and a member who is asked for one.
func seedReview(ctx context.Context, q *gitdb.Queries, org, repo, pull uuid.UUID, head string) error {
	id := uuid.New()
	if pull == anchorPull(org) {
		id = anchorOf(org, "pull-review")
	}
	if _, err := q.InsertPullReview(ctx, gitdb.InsertPullReviewParams{OrgID: org, ID: id, RepositoryID: repo, PullRequestID: pull, Revision: 1, Head: head, TargetBranch: "main",
		Verdict: "approve", BodySealed: crypttest.Envelope(), ActorKind: "person", Actor: uuid.New(), Now: time.Now()}); err != nil {
		return err
	}
	if err := seedThread(ctx, q, org, repo, pull, head); err != nil {
		return err
	}
	_, err := q.AskPullReviewer(ctx, gitdb.AskPullReviewerParams{OrgID: org, ID: uuid.New(), PullRequestID: pull, Reviewer: anchorOf(org, "pull-reviewer"), AskedBy: uuid.New(), Now: time.Now()})
	return err
}

// seedThread gives a pull request a thread on a file with a comment.
func seedThread(ctx context.Context, q *gitdb.Queries, org, repo, pull uuid.UUID, head string) error {
	id := uuid.New()
	if pull == anchorPull(org) {
		id = anchorThread(org)
	}
	if _, err := q.InsertPullThread(ctx, gitdb.InsertPullThreadParams{OrgID: org, ID: id, RepositoryID: repo, PullRequestID: pull, Revision: 1, AtCommit: head,
		Path: "a.txt", Side: "new", StartLine: 1, Line: 1, LinesSealed: crypttest.Envelope(), Now: time.Now()}); err != nil {
		return err
	}
	if _, err := q.MarkPullViewed(ctx, gitdb.MarkPullViewedParams{OrgID: org, ID: uuid.New(), RepositoryID: repo, PullRequestID: pull, Person: uuid.New(),
		Path: "a.txt", Change: strings.Repeat("b", 64), Now: time.Now(), Most: 10}); err != nil {
		return err
	}
	if _, err := q.SavePullCheck(ctx, gitdb.SavePullCheckParams{OrgID: org, ID: uuid.New(), RepositoryID: repo, PullRequestID: pull, SourceID: uuid.New(), Name: "build", Head: head, Base: head,
		Flight: uuid.New(), Run: 1, State: "passed", StartedAt: time.Now(), Now: time.Now(), Most: 10}); err != nil {
		return err
	}
	_, err := q.InsertPullComment(ctx, gitdb.InsertPullCommentParams{OrgID: org, ID: uuid.New(), RepositoryID: repo, PullRequestID: pull, ThreadID: id, Seq: 1,
		BodySealed: crypttest.Envelope(), ActorKind: "person", Actor: uuid.New(), Now: time.Now()})
	return err
}

func anchorThread(org uuid.UUID) uuid.UUID { return anchorOf(org, "pull-thread") }

// orgSha is a commit id that is the Organization's own, different for each Organization and each purpose.
func orgSha(org uuid.UUID, purpose string) string {
	sum := sha256.Sum256([]byte(org.String() + "/" + purpose))
	return fmt.Sprintf("%x", sum[:20])
}

// The ids the wall suite's calls point at. They begin with zeros, so that among the ids of an Organization they sort first and the attack, which
// takes the other Organization's ids in their order, names them.
func anchorOf(org uuid.UUID, what string) uuid.UUID {
	sum := sha256.Sum256([]byte(org.String() + "/" + what))
	var id uuid.UUID
	copy(id[8:], sum[:8])
	return id
}

func anchorRepo(org uuid.UUID) uuid.UUID     { return anchorOf(org, "pull-repository") }
func anchorPull(org uuid.UUID) uuid.UUID     { return anchorOf(org, "pull-request") }
func anchorRevision(org uuid.UUID) uuid.UUID { return anchorOf(org, "pull-revision") }

// seedRefRule makes a rule of a repository (or of the Organization, for none) for the wall suite.
func seedRefRule(ctx context.Context, q *gitdb.Queries, org uuid.UUID, repository *uuid.UUID, pattern string) error {
	_, err := q.CreateRefRule(ctx, gitdb.CreateRefRuleParams{OrgID: org, ID: uuid.New(), RepositoryID: repository, Pattern: pattern, AllowCreate: true,
		CreatorIds: []uuid.UUID{}, BypassIds: []uuid.UUID{}, Now: time.Now()})
	return err
}
