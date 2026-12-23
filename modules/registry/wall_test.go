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
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/registrydb"
)

// Every query of the module, run for one Organization, reaches nothing of another.
func TestTheWallSuitePassesTheRegistry(t *testing.T) {
	// The indexes of the seeded digests are the same in both Organizations, so a query given them would find the other's rows if
	// the wall let it.
	s := &seeder{linkIndex: bytes.Repeat([]byte("l"), 32), manifestIndex: bytes.Repeat([]byte("m"), 32), sealed: call.Sealed(), rows: map[uuid.UUID]seededRows{}}
	man := registry.Module{}.Manifest()
	wall.Run(t, wall.Module[registrydb.Queries]{
		Name:       registry.Name,
		Migrations: wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir},
		New:        func(tx tenancy.Tx) *registrydb.Queries { return registrydb.New(tx) },
		Calls:      registrydbcalls.Calls(),
		Seed:       s.seed,
		Tune:       s.tune,
	})
}

// seededRows are rows an Organization was seeded with, for an insert of the suite to name rows of its own.
type seededRows struct{ repo, content, link, manifest uuid.UUID }

// seeder seeds the registry's tables for the wall suite and fits its calls to what was seeded.
type seeder struct {
	linkIndex, manifestIndex []byte
	sealed                   module.Sealed
	rows                     map[uuid.UUID]seededRows
}

// seed makes a repository nothing depends on, which comes first and has the lowest id so that an erasure of one row finds it,
// and one that holds a row of every table.
func (s *seeder) seed(ctx context.Context, q *registrydb.Queries, org uuid.UUID, tag string) error {
	now := time.Now()
	insert := func(name string) (uuid.UUID, error) {
		id := fresh()
		_, err := q.InsertRepository(ctx, registrydb.InsertRepositoryParams{OrgID: org, ID: id, Name: name, CreatedByKind: "person", CreatedBy: uuid.New(), Now: now})
		return id, err
	}
	if _, err := insert("0/" + tag); err != nil {
		return err
	}
	repo, err := insert(tag)
	if err != nil {
		return err
	}
	// What nothing depends on gets the lower ids, for the same reason.
	free := seededRows{content: fresh(), link: fresh(), manifest: fresh()}
	rows := seededRows{repo: repo, content: fresh(), link: fresh(), manifest: fresh()}
	s.rows[org] = rows
	if err = s.seedContents(ctx, q, org, free, rows, now); err != nil {
		return err
	}
	return s.seedManifests(ctx, q, org, tag, free, rows, now)
}

// seedContents makes a content nothing refers to, and one with its object and two links.
func (s *seeder) seedContents(ctx context.Context, q *registrydb.Queries, org uuid.UUID, free, rows seededRows, now time.Time) error {
	for _, c := range []uuid.UUID{free.content, rows.content} {
		if err := q.InsertContent(ctx, registrydb.InsertContentParams{OrgID: org, ID: c, RepositoryID: rows.repo, Kind: "blob", StartedByKind: "person", StartedBy: uuid.New(), Now: now}); err != nil {
			return err
		}
	}
	if _, err := q.SetContentObject(ctx, registrydb.SetContentObjectParams{OrgID: org, ID: rows.content, ObjectID: uuid.New(), LeaseToken: 1, Now: now}); err != nil {
		return err
	}
	for id, index := range map[uuid.UUID][]byte{free.link: []byte("free-link"), rows.link: s.linkIndex} {
		if _, err := q.PutLink(ctx, registrydb.PutLinkParams{OrgID: org, ID: id, RepositoryID: rows.repo, ContentID: rows.content, DigestSealed: s.sealed, DigestBidx: index, Now: now}); err != nil {
			return err
		}
	}
	return nil
}

// seedManifests makes two manifests, a need of one and its tag.
func (s *seeder) seedManifests(ctx context.Context, q *registrydb.Queries, org uuid.UUID, tag string, free, rows seededRows, now time.Time) error {
	for id, index := range map[uuid.UUID][]byte{free.manifest: []byte("free-manifest"), rows.manifest: s.manifestIndex} {
		if err := q.InsertManifest(ctx, registrydb.InsertManifestParams{OrgID: org, ID: id, RepositoryID: rows.repo, ContentID: rows.content, DigestSealed: s.sealed, DigestBidx: index,
			MediaType: manifestType, Size: 1, TotalSize: 1, PushedByKind: "person", PushedBy: uuid.New(), Now: now}); err != nil {
			return err
		}
	}
	if err := q.InsertNeeds(ctx, registrydb.InsertNeedsParams{OrgID: org, ManifestID: rows.manifest, Ids: []uuid.UUID{uuid.New()}, Links: []uuid.UUID{rows.link}, Children: []uuid.UUID{uuid.Nil}}); err != nil {
		return err
	}
	return q.InsertTag(ctx, registrydb.InsertTagParams{OrgID: org, ID: uuid.New(), RepositoryID: rows.repo, Name: tag, NameKey: []byte(tag), ManifestID: rows.manifest,
		MovedByKind: "person", MovedBy: uuid.New(), Now: now})
}

// tune gives a call of the suite what it needs to reach the seeded rows.
func (s *seeder) tune(_ string, params any) {
	s.batches(params)
	s.indexes(params)
	s.inserts(params)
}

// batches makes each erasure take one row.
func (*seeder) batches(params any) {
	switch p := params.(type) {
	case *registrydb.EraseContentsParams:
		p.Batch = 1
	case *registrydb.EraseLinksParams:
		p.Batch = 1
	case *registrydb.EraseManifestsParams:
		p.Batch = 1
	case *registrydb.EraseRepositoriesParams:
		p.Batch = 1
	}
}

// indexes gives the lookups by digest the indexes that were seeded.
func (s *seeder) indexes(params any) {
	switch p := params.(type) {
	case *registrydb.GetLinkParams:
		p.DigestBidx = [][]byte{s.linkIndex}
	case *registrydb.ShareLinkParams:
		p.DigestBidx = [][]byte{s.linkIndex}
	case *registrydb.TakeLinkParams:
		p.DigestBidx = [][]byte{s.linkIndex}
	case *registrydb.GetManifestParams:
		p.DigestBidx = [][]byte{s.manifestIndex}
	}
}

// inserts gives the inserts values the tables take, naming rows of their Organization.
func (s *seeder) inserts(params any) {
	switch p := params.(type) {
	case *registrydb.InsertContentParams:
		p.RepositoryID, p.Kind, p.StartedByKind = s.rows[p.OrgID].repo, "blob", "person"
	case *registrydb.InsertRepositoryParams:
		p.Name, p.CreatedByKind = "seeded/by-the-suite", "person"
	case *registrydb.InsertManifestParams:
		p.RepositoryID, p.ContentID, p.DigestBidx = s.rows[p.OrgID].repo, s.rows[p.OrgID].content, []byte("by-the-suite")
		p.MediaType, p.PushedByKind, p.Size, p.TotalSize = manifestType, "person", 1, 1
	case *registrydb.InsertNeedsParams:
		p.ManifestID, p.Ids = s.rows[p.OrgID].manifest, []uuid.UUID{uuid.New()}
		p.Links, p.Children = []uuid.UUID{s.rows[p.OrgID].link}, []uuid.UUID{uuid.Nil}
	case *registrydb.PutLinkParams:
		p.RepositoryID, p.ContentID, p.DigestBidx = s.rows[p.OrgID].repo, s.rows[p.OrgID].content, []byte("by-the-suite")
	case *registrydb.InsertTagParams:
		p.RepositoryID, p.ManifestID = s.rows[p.OrgID].repo, s.rows[p.OrgID].manifest
		p.Name, p.NameKey, p.MovedByKind = "by-the-suite", []byte("by-the-suite"), "person"
	case *registrydb.MoveTagParams:
		p.ManifestID, p.MovedByKind = s.rows[p.OrgID].manifest, "person"
	}
}

// fresh is a new id.
func fresh() uuid.UUID { return uuid.Must(uuid.NewV7()) }
