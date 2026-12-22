package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix/ledgerfixdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// reportOf runs the report on the world's database and returns its lines without the Organization, and the last line apart.
func (w *gitTokenWorld) reportOf(t *testing.T, more ...string) (lines []string, last string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "db")
	if err := os.WriteFile(file, []byte(w.dbURL+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run(t.Context(), t.Context(), append([]string{"branch-rights-report", "-database-url-file", file}, more...), &out, &errOut, wiring{}); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	all := strings.Split(strings.TrimSpace(out.String()), "\n")
	for _, line := range all[:len(all)-1] {
		what, org, ok := strings.Cut(line, " organization=")
		if !ok || org != w.acme.Organization().ID().String() {
			t.Errorf("the line %q is not of the Organization", line)
		}
		lines = append(lines, what)
	}
	return lines, all[len(all)-1]
}

// credentialKeptAfterMove points two pipelines at another address. The one it returns has the credential it had before, as every build before
// this one left it; the other had one named for the new address.
func (w *gitTokenWorld) credentialKeptAfterMove(t *testing.T) string {
	t.Helper()
	credential := map[string]any{"credential": map[string]any{"store": "vault", "key": "robot"}}
	id := ""
	for _, name := range []string{"moved", "named"} {
		if name == "named" {
			w.decide(t, name, "credential", credential)
		} // for the other one this build would write that the move took the credential off, which the build before did not
		path := "/v1/organizations/acme/pipelines/" + name
		status, raw := w.r.browse(w.session.cookies, "PATCH", path, map[string]any{"repository_url": "https://git.example.net/o/" + name + ".git", "repository_id": ""}, "If-Match", w.etagOf(t, path), "Idempotency-Key", uuid.NewString())
		got := map[string]any{}
		if err := json.Unmarshal(raw, &got); status != http.StatusOK || err != nil {
			t.Fatalf("point %s elsewhere: %d %s", name, status, raw)
		}
		if name == "moved" {
			id = fmt.Sprint(got["id"])
		}
	}
	w.decide(t, "named", "credential", credential)
	testlib.AsOwner(t, w.dbURL, func(ctx context.Context, tx data.DBTX) error {
		org := w.acme.Organization().ID()
		if err := ledgerfixdb.New(tx).BindOrganization(ctx, org.String()); err != nil {
			return err
		}
		q := pipelinesdb.New(tx)
		p, err := q.LockPipeline(ctx, pipelinesdb.LockPipelineParams{OrgID: org, ID: uuid.MustParse(id), State: "live"})
		if err != nil {
			return err
		}
		store, key := "vault", "robot"
		_, err = q.UpdatePipeline(ctx, pipelinesdb.UpdatePipelineParams{OrgID: org, ID: p.ID, Version: p.Version, RepositoryUrl: p.RepositoryUrl, CredentialStore: &store, CredentialKey: &key,
			DefaultBranch: p.DefaultBranch, DefinitionPath: p.DefinitionPath, Settings: p.Settings, PoolID: p.PoolID, RepositoryID: p.RepositoryID, SecretRefs: p.SecretRefs, IsArchived: p.IsArchived})
		return err
	})
	return id
}

// The report names each program that gains or loses a right to branches and each ref that then needs a
// maintainer because it may use the secrets of a pipeline, by id, and nobody else. It needs the database alone.
func TestTheBranchRightsReportNamesWhomTheUpgradeChanges(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	dev, lead := w.mint(t, w.acme, access.RoleDeveloper), w.mint(t, w.acme, access.RoleMaintainer)
	w.makePipelines(t, "payments", "build", "moved", "named")
	_, repo := w.api(t, http.MethodGet, "/repositories/payments", "")
	w.session.stepUp(t, w.r)
	post := func(path string, body any) map[string]any {
		t.Helper()
		status, raw := w.r.browse(w.session.cookies, "POST", "/v1/organizations/acme"+path, body, "Idempotency-Key", uuid.NewString())
		got := map[string]any{}
		if err := json.Unmarshal(raw, &got); status >= 300 || err != nil {
			t.Fatalf("%s: %d %s", path, status, raw)
		}
		return got
	}
	keys := map[string]any{}
	for _, level := range []string{"read", "write"} {
		_, line := ownerKey(t, t.TempDir(), level)
		keys[level] = post("/deploy-keys", map[string]any{"name": level, "public_key": line, "access": level, "repositories": []any{repo["id"]}})["id"]
	}
	pipeline := w.decide(t, "build", "secret-refs", map[string]any{"refs": []string{"refs/heads/release/*"}})["id"]
	moved := w.credentialKeptAfterMove(t)

	got, last := w.reportOf(t)
	want := []string{
		"gains-push token=" + dev.ID.String() + " role=developer",
		"gains-default-branch token=" + lead.ID.String() + " role=maintainer",
		"loses-default-branch deploy_key=" + fmt.Sprint(keys["write"]),
		fmt.Sprintf("needs-maintainer pipeline=%s repository=%s ref=%q", pipeline, repo["id"], "refs/heads/release/*"),
		"credential-kept-after-move pipeline=" + moved,
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) || last != "looked at 2 Organizations, 5 lines" {
		t.Errorf("the report:\n%s\n%s\nwant\n%s", strings.Join(got, "\n"), last, strings.Join(want, "\n"))
	}
	for _, args := range [][]string{{}, {"-database-url-file"}, {"-database-url-file", "x", "more"}} {
		if code, out, _ := hostCommandAs(t, "branch-rights-report", args); code == 0 || out != "" {
			t.Errorf("%v: exit %d, printed %q", args, code, out)
		}
	}
}

// olderFiles are the migrations of a module without those from a number on, as a build before had them.
type olderFiles struct {
	fs.ReadDirFS
	from string
}

func (f olderFiles) ReadDir(name string) ([]fs.DirEntry, error) {
	all, err := f.ReadDirFS.ReadDir(name)
	return slices.DeleteFunc(all, func(e fs.DirEntry) bool { return !e.IsDir() && e.Name() >= f.from }), err
}

// The report is for the time before the upgrade, so everything it asks for is there in the schema of the build before, which has not what the
// Git module keeps of the default branch.
func TestTheBranchRightsReportRunsOnTheSchemaBeforeTheUpgrade(t *testing.T) {
	sources := moduleSources(t)
	i := slices.IndexFunc(sources, func(s data.Source) bool { return s.Name == gitmodule.Name })
	files, ok := sources[i].FS.(fs.ReadDirFS)
	if !ok {
		t.Fatalf("the migrations of the module are a %T", sources[i].FS)
	}
	sources[i].FS = olderFiles{files, "0007"}
	cell, dbURL := wall.NewCellWith(t, wall.Pool{}, sources...)
	w := &gitTokenWorld{acme: wall.NewOrganization(t, cell, "acme"), dbURL: dbURL}
	if lines, last := w.reportOf(t, "-cell", "wall"); len(lines) != 0 || last != "looked at 1 Organizations, 0 lines" {
		t.Errorf("%q %q", lines, last)
	}
}
