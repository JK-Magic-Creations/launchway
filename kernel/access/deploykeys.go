package access

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The kinds of the entries a deploy key writes in the Organization's ledger. They name the key and its fingerprint, never the key.
const (
	KindDeployKeyAdded entry.Kind = "access.deploy_key.added"
	KindDeployKeyGone  entry.Kind = "access.deploy_key.removed"
)

// The bounds on an Organization's deploy keys.
const (
	// MaxDeployKeys is how many deploy keys one Organization may hold.
	MaxDeployKeys = 100
	// MaxDeployKeyRepositories is how many repositories one deploy key may name.
	MaxDeployKeyRepositories = 100
)

// Errors of the deploy keys.
var (
	// ErrDeployKeyLimit: the Organization holds as many deploy keys as may be held.
	ErrDeployKeyLimit = errors.New("access: the Organization holds as many deploy keys as may be held")
)

// deployKeyActor is the permission and the refusal a deploy key meets: it may do exactly what its level says, over SSH, on the
// repositories it names.
const (
	permissionGitRead = "git.read"
	permissionGitPush = "git.push"
)

// DeployKeyInfo is a deploy key as an Organization's maintainers see it: never the key itself.
type DeployKeyInfo struct {
	ID           uuid.UUID
	Name         string
	Type         string
	Fingerprint  string
	Write        bool
	Repositories []uuid.UUID
	// Trashed are those of Repositories that are in the trash: restored, they give the key its access back.
	Trashed    []uuid.UUID
	CreatedAt  time.Time
	ExpiresAt  *time.Time
	LastUsedAt *time.Time
}

// NewDeployKey is a deploy key to add: the line of a .pub file, a name (the key's comment when it is empty), the repositories it may
// reach, whether it may push (it may not unless this is set), and when it ends (never when it is nil).
type NewDeployKey struct {
	Name         string
	PublicKey    string
	Write        bool
	Repositories []uuid.UUID
	ExpiresAt    *time.Time
}

// ListDeployKeys lists the deploy keys of the Organization of the scope, oldest first, in the transaction given.
func (s *Service) ListDeployKeys(ctx context.Context, tx tenancy.Tx, org uuid.UUID) ([]DeployKeyInfo, error) {
	q := accessdb.New(tx)
	rows, err := q.ListDeployKeys(ctx, org)
	if err != nil {
		return nil, err
	}
	sets, err := q.ListOrganizationDeployKeyRepositories(ctx, org)
	if err != nil {
		return nil, err
	}
	byKey := make(map[uuid.UUID][]uuid.UUID, len(rows))
	for _, r := range sets {
		byKey[r.KeyID] = append(byKey[r.KeyID], r.RepositoryID)
	}
	trashed, err := s.trashedRepositories(ctx, tx, org, sets)
	if err != nil {
		return nil, err
	}
	out := make([]DeployKeyInfo, 0, len(rows))
	for _, r := range rows {
		repos := byKey[r.ID]
		if repos == nil {
			repos = []uuid.UUID{}
		}
		var inTrash []uuid.UUID
		for _, id := range repos {
			if trashed[id] {
				inTrash = append(inTrash, id)
			}
		}
		out = append(out, DeployKeyInfo{ID: r.ID, Name: r.Name, Type: r.KeyType, Fingerprint: r.KeySha256, Write: r.AllowWrite, Repositories: repos, Trashed: inTrash,
			CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, LastUsedAt: r.LastUsedAt})
	}
	return out, nil
}

// checkedDeployKey is a deploy key to add, once its parts have been read and held to their bounds.
type checkedDeployKey struct {
	key          ssh.PublicKey
	name         string
	repositories []uuid.UUID
	expiresAt    *time.Time
}

// checkDeployKey reads the key and holds the rest of the request to its bounds, refusing with the reason a person can act on.
func (s *Service) checkDeployKey(in NewDeployKey) (checkedDeployKey, error) {
	key, comment, err := ParseSSHKey(in.PublicKey)
	if err != nil {
		return checkedDeployKey{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = strings.TrimSpace(comment)
	}
	if n := len([]rune(name)); n == 0 || n > SSHKeyName {
		return checkedDeployKey{}, invalidKey("give the key a name of 1 to %d characters, such as the tool that uses it", SSHKeyName)
	}
	repos := slices.Clone(in.Repositories)
	slices.SortFunc(repos, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	repos = slices.Compact(repos)
	if len(repos) == 0 || len(repos) > MaxDeployKeyRepositories || slices.Contains(repos, uuid.Nil) {
		return checkedDeployKey{}, invalidKey("name between 1 and %d repositories the key may reach", MaxDeployKeyRepositories)
	}
	var ends *time.Time
	if in.ExpiresAt != nil {
		if !in.ExpiresAt.After(s.clock.Now()) {
			return checkedDeployKey{}, invalidKey("the key is to end in the future: leave expires_at out for a key that does not expire")
		}
		t := in.ExpiresAt.UTC()
		ends = &t
	}
	return checkedDeployKey{key: key, name: name, repositories: repos, expiresAt: ends}, nil
}

// AddDeployKey registers a public key as a deploy key of the Organization, made by the member or account who. The fingerprint is
// unique among all SSH keys of the installation, people's and deploy keys: a key that is registered, by anyone, is ErrSSHKeyRegistered.
// Additions of one fingerprint run one after the other, so the rule holds when a person and an Organization add the same key at once.
func (s *Service) AddDeployKey(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, who uuid.UUID, in NewDeployKey) (DeployKeyInfo, error) {
	c, err := s.checkDeployKey(in)
	if err != nil {
		return DeployKeyInfo{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return DeployKeyInfo{}, err
	}
	org := scope.Organization().ID()
	info := DeployKeyInfo{ID: id, Name: c.name, Type: c.key.Type(), Fingerprint: ssh.FingerprintSHA256(c.key), Write: in.Write, Repositories: c.repositories,
		CreatedAt: s.clock.Now().UTC(), ExpiresAt: c.expiresAt}
	q := accessdb.New(tx)
	if err = s.checkRepositories(ctx, tx, org, c.repositories); err != nil {
		return DeployKeyInfo{}, err
	}
	if err = s.reserveFingerprint(ctx, q, info.Fingerprint, org); err != nil {
		return DeployKeyInfo{}, err
	}
	err = q.InsertDeployKey(ctx, accessdb.InsertDeployKeyParams{ID: id, OrganizationID: org, Name: c.name, KeyType: info.Type, KeySha256: info.Fingerprint,
		PublicKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(c.key))), AllowWrite: in.Write, CreatedBy: who, ExpiresAt: c.expiresAt})
	if tenancy.IsDuplicate(err) {
		return DeployKeyInfo{}, ErrSSHKeyRegistered
	}
	if err != nil {
		return DeployKeyInfo{}, err
	}
	for _, r := range c.repositories {
		if err = q.InsertDeployKeyRepository(ctx, accessdb.InsertDeployKeyRepositoryParams{KeyID: id, RepositoryID: r}); err != nil {
			return DeployKeyInfo{}, err
		}
	}
	facts := map[string]any{"key": id, "key_type": info.Type, "fingerprint": info.Fingerprint, "access": accessLevel(in.Write), "repositories": int64(len(c.repositories))}
	if c.expiresAt != nil {
		facts["expires_at"] = *c.expiresAt
	}
	if err = s.rec.Record(ctx, tx, scope, entry.Entry{Kind: KindDeployKeyAdded, Target: entry.Ref{Kind: "deploy_key", ID: id}, Facts: facts}); err != nil {
		return DeployKeyInfo{}, err
	}
	return info, nil
}

// reserveFingerprint takes the lock of the fingerprint and refuses it when a person's key has it, or the Organization has as many deploy
// keys as it may.
func (*Service) reserveFingerprint(ctx context.Context, q *accessdb.Queries, fingerprint string, org uuid.UUID) error {
	// The Organization's count first, then the fingerprint, always in this order: two additions at once see each other's key.
	if err := q.LockDeployKeyCount(ctx, org); err != nil {
		return err
	}
	if err := q.LockSSHFingerprint(ctx, fingerprint); err != nil {
		return err
	}
	held, err := q.PersonHoldsSSHFingerprint(ctx, fingerprint)
	if err != nil {
		return err
	}
	if held {
		return ErrSSHKeyRegistered
	}
	n, err := q.CountDeployKeys(ctx, org)
	if err != nil {
		return err
	}
	if n >= MaxDeployKeys {
		return ErrDeployKeyLimit
	}
	return nil
}

// RemoveDeployKey removes a deploy key of the Organization. A key of another Organization is ErrNotFound. A connection that signed in
// with the key is refused at its next command.
func (s *Service) RemoveDeployKey(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, key uuid.UUID) error {
	fingerprint, err := accessdb.New(tx).DeleteDeployKey(ctx, accessdb.DeleteDeployKeyParams{ID: key, OrganizationID: scope.Organization().ID()})
	if tenancy.IsNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return s.rec.Record(ctx, tx, scope, entry.Entry{Kind: KindDeployKeyGone, Target: entry.Ref{Kind: "deploy_key", ID: key}, Facts: map[string]any{"key": key, "fingerprint": fingerprint}})
}

func accessLevel(write bool) string {
	if write {
		return "write"
	}
	return "read"
}

// deployKeyOwnerOf finds the deploy key with a SHA256 fingerprint, as a sign-in over SSH asks. A key that has ended is not found.
func (s *Service) deployKeyOwnerOf(ctx context.Context, tx tenancy.Tx, fingerprint string) (SSHKeyOwner, error) {
	row, err := accessdb.New(tx).GetDeployKeyByFingerprint(ctx, fingerprint)
	if tenancy.IsNoRows(err) {
		return SSHKeyOwner{}, ErrSSHKeyUnknown
	}
	if err != nil {
		return SSHKeyOwner{}, err
	}
	if row.ExpiresAt != nil && !row.ExpiresAt.After(s.clock.Now()) {
		return SSHKeyOwner{}, ErrSSHKeyUnknown
	}
	return SSHKeyOwner{Key: row.ID, Org: row.OrganizationID, Deploy: true}, nil
}

// liveDeployKey reads the deploy key of a connection again: it is there, it has not ended and it is the Organization's it signed in for.
type liveDeployKey struct {
	org   uuid.UUID
	write bool
}

func (s *Service) readLiveDeployKey(ctx context.Context, tx tenancy.Tx, key uuid.UUID) (liveDeployKey, error) {
	row, err := accessdb.New(tx).GetDeployKey(ctx, key)
	if tenancy.IsNoRows(err) {
		return liveDeployKey{}, ErrSSHKeyUnknown
	}
	if err != nil {
		return liveDeployKey{}, err
	}
	if row.ExpiresAt != nil && !row.ExpiresAt.After(s.clock.Now()) {
		return liveDeployKey{}, ErrSSHKeyUnknown
	}
	return liveDeployKey{org: row.OrganizationID, write: row.AllowWrite}, nil
}

// deployKeyPrincipal is the caller a deploy key stands for in an Organization: the key itself, bound to its Organization, with the
// repositories it names. A key of another Organization stands for no one here (the zero Principal, as for a person who is no member):
// the transport answers it as it answers a repository that is not there. The key is read again for every command: a key removed or ended
// since the connection signed in is refused from then on.
func (s *Service) deployKeyPrincipal(ctx context.Context, owner SSHKeyOwner, org uuid.UUID) (api.Principal, error) {
	var repos []uuid.UUID
	var live liveDeployKey
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		if live, err = s.readLiveDeployKey(ctx, tx, owner.Key); err != nil {
			return err
		}
		if live.org != owner.Org {
			return ErrSSHKeyUnknown
		}
		repos, err = accessdb.New(tx).ListDeployKeyRepositoryIDs(ctx, owner.Key)
		return err
	})
	if err != nil {
		return api.Principal{}, err
	}
	if live.org != org {
		// In another Organization the key is still the key, with no repository: it is never the anonymous caller, who may read public
		// repositories, and every repository there is answered as a missing one.
		repos = nil
	}
	return api.Principal{ID: owner.Key, Kind: entry.ActorDeployKey, Via: entry.ViaToken, TokenRef: owner.Key, Organization: org.String(), Repositories: &api.RepositoryScope{IDs: repos}}, nil
}

// authorizeDeployKey decides for a deploy key: it may fetch (git.read) and, when it was made with write, push (git.push), in its own
// Organization, in the Git transport and nowhere else. The key is read again, so a key that was removed or has ended is denied. Which
// repositories it may reach is the transport door's: it answers any other as a missing one.
func (s *Service) authorizeDeployKey(ctx context.Context, p api.Principal, req api.AuthzRequest) error {
	if req.OperationID != "gitTransport" || req.Organization.IsZero() || p.Organization != req.Organization.ID().String() || p.TokenRef != p.ID {
		return api.ErrDenied
	}
	if req.Permission != permissionGitRead && req.Permission != permissionGitPush {
		return api.ErrDenied
	}
	var live liveDeployKey
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		live, err = s.readLiveDeployKey(ctx, tx, p.ID)
		return err
	})
	if errors.Is(err, ErrSSHKeyUnknown) {
		return api.ErrDenied
	}
	if err != nil {
		return err
	}
	if live.org != req.Organization.ID() || req.Permission == permissionGitPush && !live.write {
		return api.ErrDenied
	}
	return nil
}

// useDeployKey notes that a deploy key signed in, in the bookkeeping that is not recorded: at most once an hour for one key.
func (s *Service) useDeployKey(ctx context.Context, tx tenancy.Tx, key uuid.UUID) error {
	now := s.clock.Now()
	_, err := accessdb.New(tx).UseDeployKey(ctx, accessdb.UseDeployKeyParams{ID: key, UsedAt: now, Before: now.Add(-sshUsedEvery)})
	return err
}

// trashedRepositories says which of the repositories the keys name are in the trash. Without a directory of repositories none is known to be.
func (s *Service) trashedRepositories(ctx context.Context, tx tenancy.Tx, org uuid.UUID, sets []accessdb.KernelDeployKeyRepository) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if s.repos == nil || len(sets) == 0 {
		return out, nil
	}
	seen := map[uuid.UUID]bool{}
	var ids []uuid.UUID
	for _, r := range sets {
		if !seen[r.RepositoryID] {
			seen[r.RepositoryID] = true
			ids = append(ids, r.RepositoryID)
		}
	}
	states, err := s.repos.States(ctx, tx, org, ids)
	if err != nil {
		return nil, err
	}
	for id, st := range states {
		out[id] = st == RepositoryTrashed
	}
	return out, nil
}

// checkRepositories refuses a repository that is not a live repository of the Organization, naming the id: another Organization's, a
// typo, a purged one and one in the trash alike.
func (s *Service) checkRepositories(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID) error {
	if s.repos == nil {
		return invalidKey("repositories cannot be checked here: Git hosting is not set up on this server")
	}
	states, err := s.repos.States(ctx, tx, org, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if states[id] != RepositoryLive {
			return invalidKey("%s is not a live repository of this Organization", id)
		}
	}
	return nil
}
