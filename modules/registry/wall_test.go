package registry_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/modulecalls/registry/registrydbcalls"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/registrydb"
)

// Every query of the module, run for one Organization, reaches nothing of another.
func TestTheWallSuitePassesTheRegistry(t *testing.T) {
	// The indexes of the seeded digests are the same in both Organizations, so a query given them would find the other's rows if
	// the wall let it.
	linkIndex, manifestIndex := bytes.Repeat([]byte("l"), 32), bytes.Repeat([]byte("m"), 32)
	sealed := call.Sealed()
	man := registry.Module{}.Manifest()
	// What each Organization was seeded with, for an insert of the suite to name rows of its own.
	type rows struct{ repo, content, link, manifest uuid.UUID }
	seeded := map[uuid.UUID]rows{}
	wall.Run(t, wall.Module[registrydb.Queries]{
		Name:       registry.Name,
		Migrations: wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir},
		New:        func(tx tenancy.Tx) *registrydb.Queries { return registrydb.New(tx) },
		Calls:      registrydbcalls.Calls(),
		Seed: func(ctx context.Context, q *registrydb.Queries, org uuid.UUID, tag string) error {
			now := time.Now()
			// The rows nothing depends on come first and have the lowest ids, so that an erasure of one row finds them.
			for _, r := range []struct {
				n    byte
				name string
				free bool
			}{{1, "0/" + tag, true}, {2, tag, false}} {
				freeContent := fresh()
				repo, content, link, manifest := fresh(), fresh(), fresh(), fresh()
				if !r.free {
					seeded[org] = rows{repo, content, link, manifest}
				}
				if _, err := q.InsertRepository(ctx, registrydb.InsertRepositoryParams{OrgID: org, ID: repo, Name: r.name, CreatedByKind: "person", CreatedBy: uuid.New(), Now: now}); err != nil {
					return err
				}
				if r.free {
					// The free content names the repository that is seeded next.
					continue
				}
				for _, c := range []uuid.UUID{freeContent, content} {
					if err := q.InsertContent(ctx, registrydb.InsertContentParams{OrgID: org, ID: c, RepositoryID: repo, Kind: "blob", StartedByKind: "person", StartedBy: uuid.New(), Now: now}); err != nil {
						return err
					}
				}
				if _, err := q.SetContentObject(ctx, registrydb.SetContentObjectParams{OrgID: org, ID: content, ObjectID: uuid.New(), LeaseToken: 1, Now: now}); err != nil {
					return err
				}
				for _, l := range []struct {
					id    uuid.UUID
					index []byte
				}{{fresh(), []byte("free-link")}, {link, linkIndex}} {
					if _, err := q.PutLink(ctx, registrydb.PutLinkParams{OrgID: org, ID: l.id, RepositoryID: repo, ContentID: content, DigestSealed: sealed, DigestBidx: l.index, Now: now}); err != nil {
						return err
					}
				}
				for _, m := range []struct {
					id    uuid.UUID
					index []byte
				}{{fresh(), []byte("free-manifest")}, {manifest, manifestIndex}} {
					if err := q.InsertManifest(ctx, registrydb.InsertManifestParams{OrgID: org, ID: m.id, RepositoryID: repo, ContentID: content, DigestSealed: sealed, DigestBidx: m.index,
						MediaType: manifestType, Size: 1, TotalSize: 1, PushedByKind: "person", PushedBy: uuid.New(), Now: now}); err != nil {
						return err
					}
				}
				if err := q.InsertNeed(ctx, registrydb.InsertNeedParams{OrgID: org, ID: uuid.New(), ManifestID: manifest, LinkID: &link}); err != nil {
					return err
				}
				if err := q.InsertTag(ctx, registrydb.InsertTagParams{OrgID: org, ID: uuid.New(), RepositoryID: repo, Name: tag, NameKey: []byte(tag), ManifestID: manifest,
					MovedByKind: "person", MovedBy: uuid.New(), Now: now}); err != nil {
					return err
				}
			}
			return nil
		},
		Tune: func(_ string, params any) {
			switch p := params.(type) {
			case *registrydb.EraseContentsParams:
				p.Batch = 1
			case *registrydb.EraseLinksParams:
				p.Batch = 1
			case *registrydb.EraseManifestsParams:
				p.Batch = 1
			case *registrydb.EraseRepositoriesParams:
				p.Batch = 1
			case *registrydb.GetLinkParams:
				p.DigestBidx = [][]byte{linkIndex}
			case *registrydb.ShareLinkParams:
				p.DigestBidx = [][]byte{linkIndex}
			case *registrydb.TakeLinkParams:
				p.DigestBidx = [][]byte{linkIndex}
			case *registrydb.GetManifestParams:
				p.DigestBidx = [][]byte{manifestIndex}
			case *registrydb.InsertContentParams:
				p.RepositoryID, p.Kind, p.StartedByKind = seeded[p.OrgID].repo, "blob", "person"
			case *registrydb.InsertRepositoryParams:
				p.Name, p.CreatedByKind = "seeded/by-the-suite", "person"
			case *registrydb.InsertManifestParams:
				p.RepositoryID, p.ContentID, p.DigestBidx = seeded[p.OrgID].repo, seeded[p.OrgID].content, []byte("by-the-suite")
				p.MediaType, p.PushedByKind, p.Size, p.TotalSize = manifestType, "person", 1, 1
			case *registrydb.InsertNeedParams:
				p.ManifestID, p.LinkID, p.ChildID = seeded[p.OrgID].manifest, call.Ptr(seeded[p.OrgID].link), nil
			case *registrydb.PutLinkParams:
				p.RepositoryID, p.ContentID, p.DigestBidx = seeded[p.OrgID].repo, seeded[p.OrgID].content, []byte("by-the-suite")
			case *registrydb.InsertTagParams:
				p.RepositoryID, p.ManifestID = seeded[p.OrgID].repo, seeded[p.OrgID].manifest
				p.Name, p.NameKey, p.MovedByKind = "by-the-suite", []byte("by-the-suite"), "person"
			case *registrydb.MoveTagParams:
				p.ManifestID, p.MovedByKind = seeded[p.OrgID].manifest, "person"
			}
		},
	})
}

// fresh is a new id.
func fresh() uuid.UUID { return uuid.Must(uuid.NewV7()) }
