package access_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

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
	// In another Organization the key stands for no one: the transport answers it as it answers a repository that is not there.
	if other, err := k.s.svc.SSHPrincipal(t.Context(), found, k.s.org("gamma").Organization().ID()); err != nil || !other.IsZero() {
		t.Errorf("a deploy key stands for someone in another Organization: %+v %v", other, err)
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
