package access_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

const deployKeysPath = "/v1/organizations/acme/deploy-keys"

// addDeployKey adds a deploy key to acme as its Owner, after a step-up, and returns the answer.
func (k *keyWorld) addDeployKey(line string, extra map[string]any) (access.DeployKeyJSON, reply) {
	k.t.Helper()
	k.stepUp()
	body := map[string]any{"name": "deploy tool", "public_key": line}
	for key, v := range extra {
		body[key] = v
	}
	r := k.s.do(k.owner, "POST", deployKeysPath, body)
	var out access.DeployKeyJSON
	if r.status == 201 {
		if err := json.Unmarshal(r.body, &out); err != nil {
			k.t.Fatalf("the answer: %v %s", err, r.body)
		}
		if strings.Contains(string(r.body), strings.Fields(line)[1]) {
			k.t.Errorf("the answer carries the key: %s", r.body)
		}
	}
	return out, r
}

// authorize asks the Authorizer what the Git transport asks for a deploy key, in the Organization given.
func (k *keyWorld) authorize(p api.Principal, org tenancy.Organization, operation, permission string) error {
	k.t.Helper()
	return k.s.svc.Authorize(k.t.Context(), api.AuthzRequest{Principal: p, OperationID: operation, Method: "GET", Permission: permission, Organization: org})
}

// mustAdd adds a deploy key of a fresh key line, which must be accepted, and returns it and the line.
func (k *keyWorld) mustAdd(extra map[string]any) (access.DeployKeyJSON, string) {
	k.t.Helper()
	line := newEd25519Line(k.t)
	added, r := k.addDeployKey(line, extra)
	if r.status != 201 {
		k.t.Fatalf("add a deploy key: %d %s", r.status, r.body)
	}
	return added, line
}

// principalOf signs the key in as a connection over SSH does and says who it is in acme.
func (k *keyWorld) principalOf(added access.DeployKeyJSON) (access.SSHKeyOwner, api.Principal) {
	k.t.Helper()
	found, err := k.s.svc.SSHKeyOwnerOf(k.t.Context(), added.Fingerprint)
	if err != nil {
		k.t.Fatalf("the key does not sign in: %v", err)
	}
	who, err := k.s.svc.SSHPrincipal(k.t.Context(), found, k.scope.Organization().ID())
	if err != nil {
		k.t.Fatalf("the key's principal: %v", err)
	}
	return found, who
}

// checkDeployIdentity holds a signed-in deploy key to be the key itself, in its Organization, and no person.
func checkDeployIdentity(t *testing.T, found access.SSHKeyOwner, who api.Principal, key, org uuid.UUID) {
	t.Helper()
	if !found.Deploy || found.Key != key || found.Org != org || found.Person != uuid.Nil {
		t.Errorf("the key's owner: %+v", found)
	}
	if who.Kind != entry.ActorDeployKey || who.ID != key || who.Organization != org.String() {
		t.Errorf("the principal: %+v", who)
	}
}

// A maintainer adds a deploy key for repositories it names: read-only unless it asks for write, found by its fingerprint for a sign-in
// over SSH, and standing for the key itself in its own Organization only.
func TestADeployKeyStandsForItselfInItsOwnOrganizationOnly(t *testing.T) {
	k := newKeyWorld(t)
	repoA, repoB := uuid.New(), uuid.New()
	org := k.scope.Organization().ID()
	read, _ := k.mustAdd(map[string]any{"repositories": []uuid.UUID{repoA, repoB, repoA}})
	if read.Access != "read" || len(read.Repositories) != 2 || read.ExpiresAt != nil {
		t.Fatalf("a deploy key that asks for nothing but repositories: %+v", read)
	}
	if write, _ := k.mustAdd(map[string]any{"name": "pusher", "access": "write", "repositories": []uuid.UUID{repoA}}); write.Access != "write" || write.Name != "pusher" {
		t.Fatalf("a write key: %+v", write)
	}
	found, who := k.principalOf(read)
	checkDeployIdentity(t, found, who, read.ID, org)
	if !who.Repositories.Contains(repoA) || !who.Repositories.Contains(repoB) || who.Repositories.Contains(uuid.New()) {
		t.Errorf("the principal's repositories: %+v", who.Repositories)
	}
	// In another Organization the key is still the key, with no repository: never the anonymous caller, who reads public repositories.
	gamma := k.s.org("gamma").Organization().ID()
	other, err := k.s.svc.SSHPrincipal(t.Context(), found, gamma)
	if err != nil || other.Kind != entry.ActorDeployKey || other.ID != read.ID || other.Organization != gamma.String() || other.Repositories == nil || other.Repositories.Contains(repoA) {
		t.Errorf("a deploy key in another Organization: %+v %v", other, err)
	}
}

// A deploy key may do what its level says in the Git transport of its own Organization, and nothing else.
func TestADeployKeyMayDoOnlyWhatItsLevelSays(t *testing.T) {
	k := newKeyWorld(t)
	repo := []uuid.UUID{uuid.New()}
	acme := k.scope.Organization()
	read, _ := k.mustAdd(map[string]any{"repositories": repo})
	write, _ := k.mustAdd(map[string]any{"access": "write", "repositories": repo})
	_, reader := k.principalOf(read)
	_, writer := k.principalOf(write)
	if err := k.authorize(reader, acme, "gitTransport", "git.read"); err != nil {
		t.Errorf("a read key may not fetch: %v", err)
	}
	if err := k.authorize(reader, acme, "gitTransport", "git.push"); !errors.Is(err, api.ErrDenied) {
		t.Errorf("a read key may push: %v", err)
	}
	if err := k.authorize(writer, acme, "gitTransport", "git.push"); err != nil {
		t.Errorf("a write key may not push: %v", err)
	}
	forged := writer
	forged.TokenRef = uuid.New() // a principal that was altered to name another credential
	for name, c := range map[string]struct {
		who              api.Principal
		org              tenancy.Organization
		operation, grant string
	}{
		"another Organization":   {writer, k.s.org("delta").Organization(), "gitTransport", "git.read"},
		"another operation":      {writer, acme, "listMembers", "git.read"},
		"a permission of a role": {writer, acme, "gitTransport", "member.read"},
		"managing keys":          {writer, acme, "gitTransport", "deploy_keys.manage"},
		"another credential":     {forged, acme, "gitTransport", "git.read"},
	} {
		if err := k.authorize(c.who, c.org, c.operation, c.grant); !errors.Is(err, api.ErrDenied) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A deploy key never shares a fingerprint with any other SSH key of the installation, a person's or another Organization's.
func TestAFingerprintIsOneKeyAcrossPeopleAndDeployKeys(t *testing.T) {
	k := newKeyWorld(t)
	repo := []uuid.UUID{uuid.New()}
	person := k.add() // the first person's key, k.line
	if _, r := k.addDeployKey(k.line, map[string]any{"repositories": repo}); r.status != 409 {
		t.Errorf("a person's key as a deploy key: %d %s", r.status, r.body)
	}
	line := newEd25519Line(t)
	deploy, r := k.addDeployKey(line, map[string]any{"repositories": repo})
	if r.status != 201 {
		t.Fatalf("a deploy key: %d %s", r.status, r.body)
	}
	k.stepUp()
	if r = k.s.do(k.owner, "POST", "/v1/access/member/ssh-keys", map[string]string{"name": "mine", "public_key": line}); r.status != 409 {
		t.Errorf("a deploy key as a person's key: %d %s", r.status, r.body)
	}
	if _, r = k.addDeployKey(line, map[string]any{"repositories": repo}); r.status != 409 {
		t.Errorf("the same deploy key twice: %d %s", r.status, r.body)
	}
	k.stepUp()
	if r = k.s.do(k.peer, "POST", "/v1/organizations/beta/deploy-keys", map[string]any{"name": "theirs", "public_key": line, "repositories": repo}); r.status != 409 {
		t.Errorf("another Organization's deploy key with the same fingerprint: %d %s", r.status, r.body)
	}
	// A person's key still finds the person, and the deploy key the deploy key.
	if f, err := k.s.svc.SSHKeyOwnerOf(t.Context(), person.Fingerprint); err != nil || f.Deploy || f.Person == uuid.Nil {
		t.Errorf("the person's key: %+v %v", f, err)
	}
	if f, err := k.s.svc.SSHKeyOwnerOf(t.Context(), deploy.Fingerprint); err != nil || !f.Deploy {
		t.Errorf("the deploy key: %+v %v", f, err)
	}
}

// Another Organization sees none of an Organization's deploy keys, removes none, and its ledger holds none of the entries.
func TestDeployKeysOfOneOrganizationAreInvisibleToAnother(t *testing.T) {
	k := newKeyWorld(t)
	added, r := k.addDeployKey(k.line, map[string]any{"repositories": []uuid.UUID{uuid.New()}})
	if r.status != 201 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if r = k.s.do(k.peer, "GET", "/v1/organizations/beta/deploy-keys", nil); r.status != 200 || !strings.Contains(string(r.body), `"keys":[]`) {
		t.Errorf("another Organization's list: %d %s", r.status, r.body)
	}
	if r = k.s.do(k.peer, "GET", deployKeysPath, nil); r.status == 200 {
		t.Errorf("another Organization reads this one's keys: %s", r.body)
	}
	k.stepUp()
	if r = k.s.do(k.peer, http.MethodDelete, "/v1/organizations/beta/deploy-keys/"+added.ID.String(), nil); r.status != 404 {
		t.Errorf("another Organization removed the key: %d %s", r.status, r.body)
	}
	if _, err := k.s.svc.SSHKeyOwnerOf(t.Context(), added.Fingerprint); err != nil {
		t.Errorf("the key was removed: %v", err)
	}
	if kinds := k.w.ledgerKinds(k.peerScope); kinds[access.KindDeployKeyAdded] != 0 {
		t.Errorf("another Organization's ledger: %v", kinds)
	}
}

// A removed key is refused at the next command of a connection that signed in with it, and the ledger names the key by its id and
// fingerprint and never carries the key.
func TestARemovedDeployKeyIsRefusedAtOnce(t *testing.T) {
	k := newKeyWorld(t)
	org := k.scope.Organization().ID()
	removed, line := k.mustAdd(map[string]any{"repositories": []uuid.UUID{uuid.New()}})
	open, who := k.principalOf(removed)
	k.stepUp()
	path := deployKeysPath + "/" + removed.ID.String()
	if r := k.s.do(k.owner, http.MethodDelete, path, nil); r.status != 204 {
		t.Fatalf("remove the key: %d %s", r.status, r.body)
	}
	if p, err := k.s.svc.SSHPrincipal(t.Context(), open, org); !errors.Is(err, access.ErrSSHKeyUnknown) || !p.IsZero() {
		t.Errorf("a removed key still stands for someone: %+v %v", p, err)
	}
	if err := k.authorize(who, k.scope.Organization(), "gitTransport", "git.read"); !errors.Is(err, api.ErrDenied) {
		t.Errorf("a removed key is still allowed: %v", err)
	}
	if _, err := k.s.svc.SSHKeyOwnerOf(t.Context(), removed.Fingerprint); !errors.Is(err, access.ErrSSHKeyUnknown) {
		t.Errorf("a removed key still signs in: %v", err)
	}
	k.stepUp()
	for name, p := range map[string]string{"again": path, "a path that is no id": deployKeysPath + "/not-an-id"} {
		if r := k.s.do(k.owner, http.MethodDelete, p, nil); r.status != 404 && r.status != 400 {
			t.Errorf("remove it %s: %d", name, r.status)
		}
	}
	if kinds := k.w.ledgerKinds(k.scope); kinds[access.KindDeployKeyAdded] != 1 || kinds[access.KindDeployKeyGone] != 1 {
		t.Errorf("the ledger: %v", kinds)
	}
	var facts strings.Builder
	for _, row := range k.w.ledger(k.scope) {
		facts.Write(row.Facts)
	}
	text := facts.String()
	if !strings.Contains(text, removed.Fingerprint) || !strings.Contains(text, removed.ID.String()) || strings.Contains(text, strings.Fields(line)[1]) {
		t.Errorf("the ledger does not name the key by its id and fingerprint, or carries the key: %s", text)
	}
}

// A key that has an end signs in and passes commands until then, and from then on neither, on a connection that is open too.
func TestAnExpiredDeployKeyIsRefusedAtOnce(t *testing.T) {
	k := newKeyWorld(t)
	org := k.scope.Organization().ID()
	soon := k.w.clk.Now().Add(10 * time.Minute).UTC()
	ending, _ := k.mustAdd(map[string]any{"repositories": []uuid.UUID{uuid.New()}, "expires_at": soon})
	if ending.ExpiresAt == nil || !ending.ExpiresAt.Equal(soon) {
		t.Fatalf("the end of the key: %+v", ending)
	}
	open, who := k.principalOf(ending)
	if err := k.authorize(who, k.scope.Organization(), "gitTransport", "git.read"); err != nil {
		t.Fatalf("a key before its end: %v", err)
	}
	k.w.clk.Advance(11 * time.Minute)
	if p, err := k.s.svc.SSHPrincipal(t.Context(), open, org); !errors.Is(err, access.ErrSSHKeyUnknown) || !p.IsZero() {
		t.Errorf("an ended key still stands for someone: %+v %v", p, err)
	}
	if err := k.authorize(who, k.scope.Organization(), "gitTransport", "git.read"); !errors.Is(err, api.ErrDenied) {
		t.Errorf("an ended key is still allowed: %v", err)
	}
	if _, err := k.s.svc.SSHKeyOwnerOf(t.Context(), ending.Fingerprint); !errors.Is(err, access.ErrSSHKeyUnknown) {
		t.Errorf("an ended key still signs in: %v", err)
	}
}

// A request is held to its bounds, with a refusal a person can act on.
func TestADeployKeyIsHeldToItsBounds(t *testing.T) {
	k := newKeyWorld(t)
	repo := []uuid.UUID{uuid.New()}
	for name, c := range map[string]struct {
		extra  map[string]any
		status int
	}{
		"an end in the past":   {map[string]any{"repositories": repo, "expires_at": k.w.clk.Now().Add(-time.Minute).UTC()}, 422},
		"no repositories":      {map[string]any{"repositories": []uuid.UUID{}}, 400},
		"a level that is none": {map[string]any{"repositories": repo, "access": "admin"}, 400},
		"the nil repository":   {map[string]any{"repositories": []uuid.UUID{uuid.Nil}}, 422},
	} {
		if _, r := k.addDeployKey(newEd25519Line(t), c.extra); r.status != c.status {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
}

// A deploy key goes with its Organization.
func TestADeployKeyGoesWithItsOrganization(t *testing.T) {
	k := newKeyWorld(t)
	staying, _ := k.mustAdd(map[string]any{"repositories": []uuid.UUID{uuid.New()}})
	if _, err := k.s.svc.SSHKeyOwnerOf(t.Context(), staying.Fingerprint); err != nil {
		t.Fatal(err)
	}
	k.w.deleteOrganization(k.scope.Organization().ID())
	if _, err := k.s.svc.SSHKeyOwnerOf(t.Context(), staying.Fingerprint); !errors.Is(err, access.ErrSSHKeyUnknown) {
		t.Errorf("a key of a deleted Organization: %v", err)
	}
}

// The holders of a right to branches are read a page at a time to the last: every key that may write, whatever its number.
func TestEveryKeyThatMayWriteIsAmongTheHoldersOfBranches(t *testing.T) {
	k := newKeyWorld(t)
	want := map[uuid.UUID]bool{}
	for i := range 5 {
		added, _ := k.mustAdd(map[string]any{"repositories": []uuid.UUID{uuid.New()}, "access": []string{"write", "read"}[i/4]})
		if i < 4 {
			want[added.ID] = true
		}
	}
	for _, page := range []int32{1, 2, 4, 100} {
		var got []access.BranchHolder
		if err := wall.InOrg(t.Context(), k.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
			got, err = access.BranchHoldersBy(ctx, tx, k.scope.Organization().ID(), k.w.clk.Now(), page)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, h := range got {
			if h.Kind == "deploy_key" && want[h.ID] {
				n++
			} else if h.Kind == "deploy_key" {
				t.Errorf("pages of %d: %s may not write", page, h.ID)
			}
		}
		if n != len(want) {
			t.Errorf("pages of %d: %d keys, want %d", page, n, len(want))
		}
	}
}

// The use of a deploy key is noted at most once an hour, through the same call a person's key is.
func TestADeployKeyUseIsNotedOnceAnHour(t *testing.T) {
	k := newKeyWorld(t)
	added, r := k.addDeployKey(k.line, map[string]any{"repositories": []uuid.UUID{uuid.New()}})
	if r.status != 201 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	found, err := k.s.svc.SSHKeyOwnerOf(t.Context(), added.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	used := func() *time.Time {
		var listed access.DeployKeyList
		r := k.s.do(k.owner, "GET", deployKeysPath, nil)
		if jerr := json.Unmarshal(r.body, &listed); jerr != nil || len(listed.Keys) != 1 {
			t.Fatalf("the list: %d %s", r.status, r.body)
		}
		return listed.Keys[0].LastUsedAt
	}
	if used() != nil {
		t.Fatal("a key that never signed in was used")
	}
	if err = k.s.svc.UsedSSHKey(t.Context(), found); err != nil {
		t.Fatal(err)
	}
	first := used()
	if first == nil {
		t.Fatal("the use was not noted")
	}
	k.w.clk.Advance(10 * time.Minute)
	if err = k.s.svc.UsedSSHKey(t.Context(), found); err != nil || !used().Equal(*first) {
		t.Errorf("a use within the hour moved the time: %v", err)
	}
	for range 3 {
		k.w.clk.Advance(21 * time.Minute)
		k.s.do(k.owner, "GET", deployKeysPath, nil)
		k.s.do(k.peer, "GET", "/v1/organizations/beta/deploy-keys", nil)
	}
	if err = k.s.svc.UsedSSHKey(t.Context(), found); err != nil || !used().After(*first) {
		t.Errorf("a use after the hour did not move the time: %v", err)
	}
}

// fakeRepositories is the Git part's directory of the tests: every id is a live repository of every Organization unless the test says it
// is gone or in the trash.
type fakeRepositories struct {
	mu      sync.Mutex
	gone    map[uuid.UUID]bool
	trashed map[uuid.UUID]bool
}

func (f *fakeRepositories) States(_ context.Context, _ tenancy.Tx, _ uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]access.RepositoryState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[uuid.UUID]access.RepositoryState{}
	for _, id := range ids {
		switch {
		case f.gone[id]:
		case f.trashed[id]:
			out[id] = access.RepositoryTrashed
		default:
			out[id] = access.RepositoryLive
		}
	}
	return out, nil
}

// A deploy key names live repositories of its Organization: an id that is gone, another Organization's or in the trash is refused, naming
// it; a repository that goes to the trash after is marked in the list, and the key keeps its id.
func TestADeployKeyNamesLiveRepositoriesOnly(t *testing.T) {
	k := newKeyWorld(t)
	live, gone, trashed := uuid.New(), uuid.New(), uuid.New()
	k.w.repos.gone[gone], k.w.repos.trashed[trashed] = true, true
	for name, id := range map[string]uuid.UUID{"a repository that is not there": gone, "a repository in the trash": trashed} {
		_, r := k.addDeployKey(newEd25519Line(t), map[string]any{"repositories": []uuid.UUID{live, id}})
		if r.status != 422 || !strings.Contains(string(r.body), id.String()) {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	added, _ := k.mustAdd(map[string]any{"repositories": []uuid.UUID{live}})
	k.w.repos.mu.Lock()
	k.w.repos.trashed[live] = true
	k.w.repos.mu.Unlock()
	k.stepUp()
	var listed access.DeployKeyList
	r := k.s.do(k.owner, "GET", deployKeysPath, nil)
	if err := json.Unmarshal(r.body, &listed); err != nil || len(listed.Keys) != 1 || listed.Keys[0].ID != added.ID {
		t.Fatalf("the list: %d %s", r.status, r.body)
	}
	if got := listed.Keys[0]; len(got.Repositories) != 1 || len(got.Trashed) != 1 || got.Trashed[0] != live {
		t.Errorf("the trashed repository is not marked: %+v", got)
	}
}

// At the limit, additions made at once let one more key in at most: the count is taken under the Organization's lock.
func TestAtTheLimitOnlyOneOfSeveralAdditionsAtOnceIsLetIn(t *testing.T) {
	k := newKeyWorld(t)
	repo := []uuid.UUID{uuid.New()}
	k.stepUp()
	for i := range access.MaxDeployKeys - 1 {
		k.w.clk.Advance(time.Second) // the address is limited in the time of the world's clock
		r := k.s.do(k.owner, "POST", deployKeysPath, map[string]any{"name": "k", "public_key": newEd25519Line(t), "repositories": repo})
		if r.status != 201 {
			t.Fatalf("key %d: %d %s", i, r.status, r.body)
		}
	}
	k.w.clk.Advance(time.Minute)
	const racers = 4
	lines := make([]string, racers)
	for i := range lines {
		lines[i] = newEd25519Line(t)
	}
	statuses := make(chan int, racers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, line := range lines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			statuses <- k.s.do(k.owner, "POST", deployKeysPath, map[string]any{"name": "racer", "public_key": line, "repositories": repo}).status
		}()
	}
	close(start)
	wg.Wait()
	close(statuses)
	let := 0
	for st := range statuses {
		if st == 201 {
			let++
		}
	}
	if let != 1 {
		t.Errorf("%d of %d additions at the limit were let in, want 1", let, racers)
	}
}

// An addition waits for the lock of its Organization's count of keys: while another transaction holds it, the addition does not finish,
// and it finishes when the lock is let go.
func TestAnAdditionWaitsForTheLockOfTheOrganizationsCount(t *testing.T) {
	k := newKeyWorld(t)
	repo := []uuid.UUID{uuid.New()}
	k.stepUp()
	locked, release, held := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		held <- wall.InOrg(t.Context(), k.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			err := accessdb.New(tx).LockDeployKeyCount(ctx, k.scope.Organization().ID())
			close(locked)
			<-release
			return err
		})
	}()
	<-locked
	done := make(chan int, 1)
	go func() {
		done <- k.s.do(k.owner, "POST", deployKeysPath, map[string]any{"name": "waits", "public_key": newEd25519Line(t), "repositories": repo}).status
	}()
	patience, stop := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer stop()
	select {
	case <-patience.Done():
	case st := <-done:
		done <- st // handed back to the check below
	}
	select {
	case st := <-done:
		t.Errorf("an addition finished (%d) while the lock of the count was held", st)
		close(release)
		if err := <-held; err != nil {
			t.Error(err)
		}
		return
	default:
	}
	close(release)
	if err := <-held; err != nil {
		t.Fatal(err)
	}
	if st := <-done; st != 201 {
		t.Errorf("the addition after the lock: %d", st)
	}
}
