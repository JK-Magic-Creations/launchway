package hosting_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/blobstore"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/forge"
	"github.com/jk-magic-creations/launchway/internal/forge/forgetest"
	"github.com/jk-magic-creations/launchway/internal/forge/hosting"
	"github.com/jk-magic-creations/launchway/internal/forge/mirror"
	"github.com/jk-magic-creations/launchway/internal/forge/providers/launchway"
	"github.com/jk-magic-creations/launchway/internal/forge/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

type minter struct{}

func (minter) Mint(repo string, write bool, ttl time.Duration) (string, error) {
	return "lwr_" + repo, nil
}

func open(t *testing.T, po launchway.Options) (*hosting.Hosting, *engine.Engine) {
	t.Helper()
	eng, err := engine.Open(engine.Options{Database: testdb.New(t), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { eng.Close() })
	blobs, err := blobstore.NewFilesystem(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	po.Minter = minter{}
	h, err := hosting.New(context.Background(), hosting.Options{Engine: eng, Blobs: blobs, Data: t.TempDir(), Server: "t", BaseURL: "https://lw.example", Provider: po})
	if err != nil {
		t.Fatal(err)
	}
	return h, eng
}

func TestConnectionIsMadeOnceAndIsOfKindLaunchway(t *testing.T) {
	h, eng := open(t, launchway.Options{})
	if h.Connection.Kind != forge.KindLaunchway || h.Connection.Name != hosting.ConnectionName {
		t.Fatalf("%+v", h.Connection)
	}
	h2, err := hosting.New(context.Background(), hosting.Options{Engine: eng, Blobs: mustBlobs(t), Data: t.TempDir(), Server: "u"})
	// A second server with another blob store refuses to host (it would split the repositories).
	if err == nil {
		t.Fatalf("a server with a different store was let in: %+v", h2)
	}
	if conns, _ := h.Forge.Connections(context.Background()); len(conns) != 1 {
		t.Fatalf("%d connections", len(conns))
	}
}

func mustBlobs(t *testing.T) blobstore.Store {
	b, err := blobstore.NewFilesystem(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRepositoriesLifecycle(t *testing.T) {
	h, _ := open(t, launchway.Options{})
	ctx := context.Background()
	repos := h.Provider.Repositories()
	r, err := repos.Create(ctx, forge.NewRepository{Home: "acme", Name: "demo"})
	if err != nil || r.Path != "acme/demo" || r.Visibility != forge.Private || r.DefaultBranch != "main" ||
		r.Clone.HTTPS != "https://lw.example/git/acme/demo.git" || !strings.HasPrefix(r.ID, "rep_") {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := repos.Create(ctx, forge.NewRepository{Home: "acme", Name: "demo"}); !errors.Is(err, store.ErrExists) {
		t.Errorf("duplicate: %v", err)
	}
	refs, err := h.Provider.Refs(ctx, r)
	if err != nil || len(refs) != 0 {
		t.Errorf("a new repository has refs %v %v", refs, err)
	}
	if err := repos.SetDefaultBranch(ctx, "acme/demo", "trunk"); err != nil {
		t.Fatal(err)
	}
	if err := repos.SetDefaultBranch(ctx, "acme/demo", "bad..name"); !errors.Is(err, forge.ErrInvalid) {
		t.Errorf("bad branch: %v", err)
	}
	if err := h.Provider.SetVisibility(ctx, "acme/demo", forge.Public); err != nil {
		t.Fatal(err)
	}
	moved, err := h.Provider.Rename(ctx, "acme/demo", "", "renamed")
	if err != nil || moved.ID != r.ID || moved.Path != "acme/renamed" || moved.DefaultBranch != "trunk" || moved.Visibility != forge.Public ||
		!strings.HasSuffix(moved.Clone.HTTPS, "/git/acme/renamed.git") {
		t.Fatalf("%+v %v", moved, err)
	}
	if _, err := repos.Get(ctx, "acme/demo"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the old name still answers: %v", err)
	}
	if _, err := repos.Create(ctx, forge.NewRepository{Home: "acme", Name: "other"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Provider.Rename(ctx, "acme/other", "", "renamed"); !errors.Is(err, store.ErrExists) {
		t.Errorf("rename onto a name in use: %v", err)
	}
	// Delete goes to the trash: gone from lists and lookups, restorable, name free for reuse.
	if err := repos.Delete(ctx, "acme/renamed"); err != nil {
		t.Fatal(err)
	}
	if _, err := repos.Get(ctx, "acme/renamed"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a deleted repository is served: %v", err)
	}
	page, _ := repos.List(ctx, "")
	if len(page.Items) != 1 || page.Items[0].Path != "acme/other" {
		t.Errorf("list: %+v", page.Items)
	}
	trash, _ := h.Provider.Trash(ctx)
	if len(trash) != 1 || trash[0].ID != r.ID {
		t.Fatalf("trash: %+v", trash)
	}
	if err := repos.Delete(ctx, ".trash/"+r.ID); err == nil {
		t.Error("the trash path can be addressed")
	}
	if err := h.Provider.Restore(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := repos.Get(ctx, "acme/renamed"); err != nil || got.ID != r.ID {
		t.Errorf("restore: %+v %v", got, err)
	}
	if _, err := h.Store.Refs(ctx, r.ID); err != nil {
		t.Errorf("the repository's storage went with the row: %v", err)
	}
}

func TestHostileNamesNeverReachTheFilesystem(t *testing.T) {
	h, _ := open(t, launchway.Options{})
	ctx := context.Background()
	for _, n := range []string{"..", "../../etc", "a/b", ".git", "x.git", "/root", strings.Repeat("a", 5000), "ünï", "a\x00b", "con", "x\nname"} {
		for _, home := range []string{"owner", n} {
			name := n
			if home == n {
				name = "ok"
			}
			if _, err := h.Provider.Repositories().Create(ctx, forge.NewRepository{Home: home, Name: name}); !errors.Is(err, forge.ErrInvalid) {
				t.Errorf("home %.20q name %.20q: %v", home, name, err)
			}
		}
	}
	if page, _ := h.Provider.Repositories().List(ctx, ""); len(page.Items) != 0 {
		t.Errorf("%d repositories exist", len(page.Items))
	}
}

func TestQuotaAndRateLimit(t *testing.T) {
	now := time.Now()
	h, _ := open(t, launchway.Options{MaxPerHome: 2, CreatesPerMinute: 3, Now: func() time.Time { return now }})
	ctx := context.Background()
	mk := func(home, name string) error {
		_, err := h.Provider.Repositories().Create(ctx, forge.NewRepository{Home: home, Name: name})
		return err
	}
	if err := mk("a", "one"); err != nil {
		t.Fatal(err)
	}
	if err := mk("a", "two"); err != nil {
		t.Fatal(err)
	}
	if err := mk("a", "three"); !errors.Is(err, launchway.ErrQuota) {
		t.Errorf("quota: %v", err)
	}
	if err := mk("b", "one"); err != nil {
		t.Fatal(err)
	}
	if err := mk("b", "two"); !errors.Is(err, launchway.ErrRateLimited) {
		t.Errorf("rate: %v", err)
	}
	now = now.Add(2 * time.Minute)
	if err := mk("b", "two"); err != nil {
		t.Errorf("the limit never lifts: %v", err)
	}
	// Deleting frees the quota.
	if err := h.Provider.Repositories().Delete(ctx, "a/one"); err != nil {
		t.Fatal(err)
	}
	if err := mk("a", "three"); err != nil {
		t.Errorf("after a delete: %v", err)
	}
}

func TestConformanceAndCredentials(t *testing.T) {
	h, _ := open(t, launchway.Options{})
	ctx := context.Background()
	r, err := h.Provider.Repositories().Create(ctx, forge.NewRepository{Name: "conformance"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Path != "launchway/conformance" {
		t.Fatalf("default owner: %s", r.Path)
	}
	forgetest.Run(t, forgetest.Harness{Provider: h.Provider, Repo: r})
	c, err := h.Provider.Access().Credential(ctx, r, false)
	if err != nil || c.Secret != "lwr_"+r.ID {
		t.Errorf("%+v %v", c, err)
	}
	if _, err := h.Provider.Access().Credential(ctx, r, true); err == nil {
		t.Error("a write credential was minted for a run")
	}
}

func TestMaintenanceRunsOverRepositories(t *testing.T) {
	h, _ := open(t, launchway.Options{})
	ctx := context.Background()
	if _, err := h.Provider.Repositories().Create(ctx, forge.NewRepository{Name: "m"}); err != nil {
		t.Fatal(err)
	}
	h.Maintain(ctx, true) // nothing to consolidate; must not fail or hang
}

func TestRefusesToHostWithoutAStore(t *testing.T) {
	eng, err := engine.Open(engine.Options{Database: testdb.New(t), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	if _, err := hosting.New(context.Background(), hosting.Options{Engine: eng, Data: t.TempDir()}); err == nil {
		t.Error("hosting started without a blob store")
	}
}

func TestPurgeEndsOnlyAStorageInTheTrash(t *testing.T) {
	h, _ := open(t, launchway.Options{})
	ctx := context.Background()
	r, err := h.Provider.Repositories().Create(ctx, forge.NewRepository{Home: "acme", Name: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Purge(ctx, r.ID); err == nil || !strings.Contains(err.Error(), "not in the trash") {
		t.Fatalf("a live repository was purged: %v", err)
	}
	if err := h.Provider.Repositories().Delete(ctx, r.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Purge(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	// A second purge finds no note of this Organization's and removes nothing: an ID that is nobody's here is not purged.
	if _, err := h.Purge(ctx, r.ID); !errors.Is(err, forge.ErrNotFound) {
		t.Fatalf("a second purge: %v", err)
	}
}

// A repository can be made, read back, renamed (MoveRepository) and made by an import, whatever the SSH port is: the
// SSH address is one URL, with the port left out when it is 22.
func TestRepositoriesAreMadeWithEveryFormOfSSHAddress(t *testing.T) {
	for _, c := range []struct {
		name, prefix, want, wantMoved string
	}{
		{"port 22", forge.SSHClonePrefix("git.example.com", 22), "ssh://git@git.example.com/acme/demo.git", "ssh://git@git.example.com/acme/renamed.git"},
		{"port 2222", forge.SSHClonePrefix("git.example.com", 2222), "ssh://git@git.example.com:2222/acme/demo.git", "ssh://git@git.example.com:2222/acme/renamed.git"},
		{"ssh off", "", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, _ := open(t, launchway.Options{SSHPrefix: c.prefix})
			ctx := context.Background()
			repos := h.Provider.Repositories()
			r, err := repos.Create(ctx, forge.NewRepository{Home: "acme", Name: "demo"})
			if err != nil || r.Clone.SSH != c.want || r.Clone.HTTPS != "https://lw.example/git/acme/demo.git" {
				t.Fatalf("%+v %v", r.Clone, err)
			}
			if got, err := repos.Get(ctx, "acme/demo"); err != nil || got.Clone.SSH != c.want {
				t.Errorf("read back %+v %v", got.Clone, err)
			}
			// An import makes its repository through the same creator.
			var creator mirror.Creator = repos
			if m, err := creator.Create(ctx, forge.NewRepository{Home: "acme", Name: "imported"}); err != nil || m.Clone.SSH != strings.Replace(c.want, "demo", "imported", 1) {
				t.Errorf("import: %+v %v", m.Clone, err)
			}
			moved, err := h.Provider.Rename(ctx, "acme/demo", "", "renamed")
			if err != nil || moved.Clone.SSH != c.wantMoved {
				t.Errorf("rename: %+v %v", moved.Clone, err)
			}
		})
	}
}

// The store holds URLs for hosted repositories; the short form, and credentials, are refused, with the right message.
func TestHostedStoreRefusesBadCloneAddresses(t *testing.T) {
	h, _ := open(t, launchway.Options{})
	ctx := context.Background()
	for name, c := range map[string]struct {
		clone forge.CloneAddresses
		want  string
	}{
		"short form":  {forge.CloneAddresses{SSH: "git@git.example.com:acme/x.git"}, "is not a valid address"},
		"credentials": {forge.CloneAddresses{SSH: "ssh://git:pw@git.example.com/acme/x.git"}, "must not carry credentials"},
	} {
		r := forge.Repository{Connection: h.Connection.ID, Name: "x", Path: "acme/x", Visibility: forge.Private, Clone: c.clone}
		if _, err := h.Forge.CreateRepository(ctx, r); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: create %v", name, err)
		}
	}
	r, err := h.Provider.Repositories().Create(ctx, forge.NewRepository{Home: "acme", Name: "ok"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Forge.MoveRepository(ctx, r.ID, "acme", "ok2", "acme/ok2", forge.CloneAddresses{SSH: "git@git.example.com:acme/ok2.git"}); !errors.Is(err, forge.ErrInvalid) {
		t.Errorf("move: %v", err)
	}
}

// A repository deleted while its row still held the short SSH form (from before addresses were URLs) is restored with
// freshly made addresses, not the stored ones.
func TestRestoreMakesFreshCloneAddresses(t *testing.T) {
	h, _ := open(t, launchway.Options{SSHPrefix: forge.SSHClonePrefix("git.example.com", 22)})
	ctx := context.Background()
	repos := h.Provider.Repositories()
	r, err := repos.Create(ctx, forge.NewRepository{Home: "acme", Name: "old"})
	if err != nil {
		t.Fatal(err)
	}
	if err := repos.Delete(ctx, "acme/old"); err != nil {
		t.Fatal(err)
	}
	// An old row: the address as it was stored then.
	row, err := h.Forge.Repository(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Forge.Rows().MoveRepository(h.Forge.Scope(ctx), r.ID, row.Home, row.Name, row.Path, row.Clone.HTTPS, "git@git.example.com:acme/old.git", time.Now().UnixMilli(), ""); err != nil {
		t.Fatal(err)
	}
	if err := h.Provider.Restore(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := repos.Get(ctx, "acme/old"); err != nil || got.Clone.SSH != "ssh://git@git.example.com/acme/old.git" {
		t.Errorf("restored: %+v %v", got.Clone, err)
	}
}
