package registry

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/oci"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/registrydb"
)

// reference is what a manifest is asked for by: a digest, or a tag.
type reference struct{ digest, tag string }

func readReference(s string) (reference, error) {
	if _, ok := oci.ParseDigest(s); ok {
		return reference{digest: s}, nil
	}
	if oci.ValidTag(s) {
		return reference{tag: s}, nil
	}
	return reference{}, refused(http.StatusBadRequest, codeManifestInvalid, "a manifest is named by a tag or by its sha256 digest")
}

// held is a manifest of a repository.
type held struct {
	id                uuid.UUID
	object            uuid.UUID
	mediaType, digest string
	size              int64
}

// lookUp is the manifest of the repository that the reference names; errNoManifest when there is none.
func (h *registry) lookUp(ctx context.Context, u *work.Unit, repo uuid.UUID, ref reference) (held, error) {
	q := registrydb.New(u.Tx())
	org := u.Organization()
	if ref.tag != "" {
		tag, err := q.GetTag(ctx, registrydb.GetTagParams{OrgID: org, RepositoryID: repo, NameKey: []byte(ref.tag)})
		if tenancy.IsNoRows(err) {
			return held{}, errNoManifest()
		}
		if err != nil {
			return held{}, err
		}
		return h.byID(ctx, u, repo, tag.ManifestID)
	}
	candidates, err := h.candidates(ctx, u, manifestsTable, ref.digest)
	if err != nil {
		return held{}, err
	}
	row, err := q.GetManifest(ctx, registrydb.GetManifestParams{OrgID: org, RepositoryID: repo, DigestBidx: candidates})
	if tenancy.IsNoRows(err) || (err == nil && row.ObjectID == nil) {
		return held{}, errNoManifest()
	}
	if err != nil {
		return held{}, err
	}
	return held{id: row.ID, object: *row.ObjectID, mediaType: row.MediaType, digest: ref.digest, size: row.Size}, nil
}

// byID is a manifest of the repository by its id, with its digest.
func (h *registry) byID(ctx context.Context, u *work.Unit, repo, id uuid.UUID) (held, error) {
	row, err := registrydb.New(u.Tx()).GetManifestByID(ctx, registrydb.GetManifestByIDParams{OrgID: u.Organization(), RepositoryID: repo, ID: id})
	if tenancy.IsNoRows(err) || (err == nil && row.ObjectID == nil) {
		return held{}, errNoManifest()
	}
	if err != nil {
		return held{}, err
	}
	digest, err := h.unseal(ctx, u, manifestsTable, row.ID, row.DigestSealed)
	return held{id: row.ID, object: *row.ObjectID, mediaType: row.MediaType, digest: digest, size: row.Size}, err
}

// readManifest serves a manifest, by tag or digest, as the bytes and the media type it was pushed as.
func (q *request) readManifest() error {
	ref, err := readReference(q.call.Param("reference"))
	if err != nil {
		return err
	}
	var m held
	var read blob.Read
	if err = q.read(func(ctx context.Context, u *work.Unit) (err error) {
		repo, err := find(ctx, u, q.name)
		if err != nil {
			return err
		}
		if m, err = q.lookUp(ctx, u, repo, ref); err != nil {
			return err
		}
		read, err = q.blobs.Read(ctx, u, m.object)
		if module.IsQuarantined(err) {
			return errNoManifest()
		}
		return err
	}); err != nil {
		return err
	}
	return q.serveContent(read, m.mediaType, m.digest, 0, m.size, http.StatusOK)
}

// manifestPush is a manifest being pushed.
type manifestPush struct {
	ref    reference
	body   []byte
	sum    []byte
	digest string
	read   oci.Manifest
	// content is the object the bytes were written to, for a manifest the repository did not hold.
	content *upload
}

// errGone means a manifest the repository held when the push began was deleted before its end.
var errGone = errors.New("registry: the manifest was deleted while it was pushed")

// pushManifest stores a manifest after checking that the repository holds everything it names, and sets its tag.
func (q *request) pushManifest() error {
	m, leave, err := q.receive()
	defer leave()
	if err != nil {
		return err
	}
	// The first try may find the manifest there already and write no bytes; if it is deleted meanwhile, the second writes them.
	for attempt := 0; ; attempt++ {
		var there bool
		if there, err = q.checkNamed(m, attempt > 0); err != nil {
			return err
		}
		if !there {
			if err = q.writeManifest(m); err != nil {
				return err
			}
		}
		err = q.record(m)
		if !errors.Is(err, errGone) || attempt > 0 {
			break
		}
	}
	if err != nil {
		return err
	}
	q.stored("manifests/"+m.digest, m.digest)
	return nil
}

// receive reads the manifest of the request: at most the limit, under the reference's digest when it has one, and parsed. The
// memory it holds is taken from the room for manifests before a byte is read; the caller gives it back with leave, which is
// never nil.
func (q *request) receive() (m *manifestPush, leave func(), err error) {
	leave = func() {}
	if err = q.must(PermissionPush); err != nil {
		return nil, leave, err
	}
	ref, err := readReference(q.call.Param("reference"))
	if err != nil {
		return nil, leave, err
	}
	var most, named int64
	who := sender{org: q.call.Param("org")}
	if err = q.read(func(ctx context.Context, u *work.Unit) (err error) {
		if who.credential = u.Actor().TokenRef; who.credential == uuid.Nil {
			who.credential = u.Actor().Ref
		}
		if most, err = q.settings.Int(ctx, u, SettingMaxManifestBytes); err != nil {
			return err
		}
		named, err = q.settings.Int(ctx, u, SettingMaxDescriptors)
		return err
	}); err != nil {
		return nil, leave, err
	}
	// The length the sender says, or the most a manifest may hold when it says none.
	expect := q.r.ContentLength
	if expect > most {
		return nil, leave, errManifestLarge()
	}
	if expect < 0 {
		expect = most
	}
	leave, ok := q.manifests.enter(who, expect)
	if !ok {
		q.w.Header().Set("Retry-After", "1")
		return nil, func() {}, refused(http.StatusTooManyRequests, codeTooMany, "too many manifests are being pushed: try again shortly")
	}
	body := bytes.NewBuffer(make([]byte, 0, expect+bytes.MinRead))
	if _, err = body.ReadFrom(io.LimitReader(q.r.Body, expect+1)); err != nil {
		return nil, leave, err
	}
	if int64(body.Len()) > expect {
		return nil, leave, errManifestLarge()
	}
	sum := sha256.Sum256(body.Bytes())
	m = &manifestPush{ref: ref, body: body.Bytes(), sum: sum[:], digest: oci.Digest(sum[:])}
	if ref.digest != "" && ref.digest != m.digest {
		return nil, leave, refused(http.StatusBadRequest, codeDigestInvalid, "the manifest is not the digest it was sent under")
	}
	mediaType, _, err := mime.ParseMediaType(q.r.Header.Get("Content-Type"))
	if err != nil {
		mediaType = ""
	}
	if m.read, err = oci.ParseManifest(m.body, mediaType, int(named)); err != nil {
		return nil, leave, refused(http.StatusBadRequest, codeManifestInvalid, "not an OCI or Docker version 2 image manifest or index, or it names more than a manifest may")
	}
	return m, leave, nil
}

func errManifestLarge() error {
	return refused(http.StatusRequestEntityTooLarge, codeSizeInvalid, "the manifest is larger than a manifest may be")
}

// errMissing is the refusal of a manifest that names something the repository does not hold.
func errMissing(digest string) error {
	return refused(http.StatusBadRequest, codeManifestMissing, "the repository holds no "+digest+" of the size the manifest says")
}

// checkNamed refuses, before any byte is kept, a manifest that names what the repository does not hold, and says whether the
// repository holds the manifest already and can serve it (again: write it all the same).
func (q *request) checkNamed(m *manifestPush, again bool) (there bool, err error) {
	err = q.read(func(ctx context.Context, u *work.Unit) (err error) {
		repo, err := find(ctx, u, q.name)
		if errors.Is(err, errNameUnknown()) {
			if len(m.read.Blobs) > 0 {
				return errMissing(m.read.Blobs[0].Digest)
			}
			if len(m.read.Children) > 0 {
				return errMissing(m.read.Children[0].Digest)
			}
			return nil
		}
		if err != nil {
			return err
		}
		if err = q.holdsNamed(ctx, u, repo, m.read); err != nil {
			return err
		}
		kept, err := q.lookUp(ctx, u, repo, reference{digest: m.digest})
		if errors.Is(err, errNoManifest()) {
			return nil
		}
		if err != nil || again {
			return err
		}
		there, err = q.readable(ctx, u, &kept.object)
		return err
	})
	return there, err
}

// holdsNamed refuses a manifest that names a blob or a manifest the repository does not hold, before any byte of it is kept. A
// blob the collection has marked is held still: it is taken back when the manifest is recorded, and only then is it asked
// whether it can be read (take).
func (q *request) holdsNamed(ctx context.Context, u *work.Unit, repo uuid.UUID, m oci.Manifest) error {
	for _, d := range m.Blobs {
		candidates, err := q.candidates(ctx, u, linksTable, d.Digest)
		if err != nil {
			return err
		}
		row, err := registrydb.New(u.Tx()).HasLink(ctx, registrydb.HasLinkParams{OrgID: u.Organization(), RepositoryID: repo, DigestBidx: candidates})
		if tenancy.IsNoRows(err) || (err == nil && (row.Size == nil || *row.Size != d.Size)) {
			return errMissing(d.Digest)
		}
		if err != nil {
			return err
		}
	}
	for _, d := range m.Children {
		child, err := q.lookUp(ctx, u, repo, reference{digest: d.Digest})
		if errors.Is(err, errNoManifest()) || (err == nil && child.size != d.Size) {
			return errMissing(d.Digest)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// writeManifest keeps the manifest's bytes in blob storage.
func (q *request) writeManifest(m *manifestPush) error {
	up, err := q.begin(KindManifest)
	if err != nil {
		return err
	}
	if _, err = up.blob.Stream(q.r.Context(), blob.StreamParams{Token: up.token, Body: bytes.NewReader(m.body), Max: int64(len(m.body))}); err != nil {
		return err
	}
	if _, err = up.blob.Commit(q.r.Context(), up.token, int64(len(m.body)), m.sum); err != nil {
		return err
	}
	m.content = &up
	return nil
}

// record writes the manifest, what it names and its tag in one unit, so a reader sees the tag on the old manifest or on the new
// one. The repository's row is locked first: the changes of a repository's manifests and tags run one after the other.
func (q *request) record(m *manifestPush) error {
	if err := q.still(PermissionPush); err != nil {
		return err
	}
	return q.write(PermissionPush, func(ctx context.Context, u *work.Unit) (err error) {
		repo, err := q.ensure(ctx, u, q.name)
		if err != nil {
			return err
		}
		if err = lock(ctx, u, repo); err != nil {
			return err
		}
		links, children, total, err := q.take(ctx, u, repo, m.read)
		if err != nil {
			return err
		}
		id, total2, err := q.keep(ctx, u, repo, m, links, children, total)
		if err != nil {
			return err
		}
		if m.ref.tag != "" {
			if err = q.setTag(ctx, u, repo, q.name, m.ref.tag, id, m.digest); err != nil {
				return err
			}
		}
		return u.Record(ctx, entry.Entry{Kind: KindManifestPushed, Target: entry.Ref{Kind: targetRepository, ID: repo},
			Facts: map[string]any{"repository": q.name, "digest": m.digest, "media_type": m.read.MediaType, "total_size": total2}})
	})
}

// take locks what the manifest names: the links of its blobs, taking back any the collection had marked, and the manifests of its
// children. It answers their ids and the sizes added up.
func (q *request) take(ctx context.Context, u *work.Unit, repo uuid.UUID, m oci.Manifest) (links, children []uuid.UUID, total int64, err error) {
	db := registrydb.New(u.Tx())
	for _, d := range m.Blobs {
		candidates, err := q.candidates(ctx, u, linksTable, d.Digest)
		if err != nil {
			return nil, nil, 0, err
		}
		row, err := db.TakeLink(ctx, registrydb.TakeLinkParams{OrgID: u.Organization(), RepositoryID: repo, DigestBidx: candidates, Now: u.Now()})
		if tenancy.IsNoRows(err) || (err == nil && (row.Size == nil || *row.Size != d.Size)) {
			return nil, nil, 0, errMissing(d.Digest)
		}
		if err != nil {
			return nil, nil, 0, err
		}
		if ok, rerr := q.readable(ctx, u, row.ObjectID); rerr != nil || !ok {
			return nil, nil, 0, cmp.Or(rerr, errMissing(d.Digest))
		}
		links, total = append(links, row.ID), total+d.Size
	}
	for _, d := range m.Children {
		child, err := q.lookUp(ctx, u, repo, reference{digest: d.Digest})
		if errors.Is(err, errNoManifest()) || (err == nil && child.size != d.Size) {
			return nil, nil, 0, errMissing(d.Digest)
		}
		if err != nil {
			return nil, nil, 0, err
		}
		children, total = append(children, child.id), total+d.Size
	}
	return links, children, total, nil
}

// keep is the manifest's row: the one the repository holds, or a new one with what it names. errGone means it holds none and the
// bytes were not written.
func (q *request) keep(ctx context.Context, u *work.Unit, repo uuid.UUID, m *manifestPush, links, children []uuid.UUID, total int64) (uuid.UUID, int64, error) {
	there, err := q.lookUp(ctx, u, repo, reference{digest: m.digest})
	switch {
	case err == nil:
		return there.id, total, q.repair(ctx, u, there, m)
	case !errors.Is(err, errNoManifest()):
		return uuid.Nil, 0, err
	case m.content == nil:
		return uuid.Nil, 0, errGone
	}
	id, err := newID()
	if err != nil {
		return uuid.Nil, 0, err
	}
	sealed, err := q.seal(ctx, u, manifestsTable, id, m.digest)
	if err != nil {
		return uuid.Nil, 0, err
	}
	index, err := q.index(ctx, u, manifestsTable, m.digest)
	if err != nil {
		return uuid.Nil, 0, err
	}
	db := registrydb.New(u.Tx())
	org := u.Organization()
	if _, err = db.CompleteContent(ctx, registrydb.CompleteContentParams{OrgID: org, ID: m.content.content, Size: int64(len(m.body)), Now: u.Now()}); err != nil {
		return uuid.Nil, 0, err
	}
	if err = db.InsertManifest(ctx, registrydb.InsertManifestParams{OrgID: org, ID: id, RepositoryID: repo, ContentID: m.content.content, DigestSealed: sealed, DigestBidx: index,
		MediaType: m.read.MediaType, Size: int64(len(m.body)), TotalSize: total, PushedByKind: string(u.Actor().Kind), PushedBy: u.Actor().Ref, Now: u.Now()}); err != nil {
		return uuid.Nil, 0, err
	}
	// What it names goes in as one statement, however much that is.
	needs := registrydb.InsertNeedsParams{OrgID: org, ManifestID: id}
	name := func(link, child uuid.UUID) error {
		needID, nerr := newID()
		needs.Ids, needs.Links, needs.Children = append(needs.Ids, needID), append(needs.Links, link), append(needs.Children, child)
		return nerr
	}
	for _, link := range links {
		if err = name(link, uuid.Nil); err != nil {
			return uuid.Nil, 0, err
		}
	}
	for _, child := range children {
		if err = name(uuid.Nil, child); err != nil {
			return uuid.Nil, 0, err
		}
	}
	if err = db.InsertNeeds(ctx, needs); err != nil {
		return uuid.Nil, 0, err
	}
	return id, total, nil
}

// repair gives a manifest whose bytes can no longer be read the bytes that were sent again. errGone means they were not
// written.
func (q *request) repair(ctx context.Context, u *work.Unit, there held, m *manifestPush) error {
	ok, err := q.readable(ctx, u, &there.object)
	if err != nil || ok {
		return err
	}
	if m.content == nil {
		return errGone
	}
	db, org := registrydb.New(u.Tx()), u.Organization()
	if _, err = db.CompleteContent(ctx, registrydb.CompleteContentParams{OrgID: org, ID: m.content.content, Size: int64(len(m.body)), Now: u.Now()}); err != nil {
		return err
	}
	_, err = db.SetManifestContent(ctx, registrydb.SetManifestContentParams{OrgID: org, ID: there.id, ContentID: m.content.content})
	return err
}

// deleteManifest removes a tag, or a manifest with every tag that names it. A manifest an index names is not removed.
func (q *request) deleteManifest() error {
	ref, err := readReference(q.call.Param("reference"))
	if err != nil {
		return err
	}
	if err = q.still(PermissionDelete); err != nil {
		return err
	}
	if err = q.write(PermissionDelete, func(ctx context.Context, u *work.Unit) (err error) {
		repo, err := find(ctx, u, q.name)
		if err != nil {
			return err
		}
		org := u.Organization()
		if err = lock(ctx, u, repo); err != nil {
			return err
		}
		m, err := q.lookUp(ctx, u, repo, ref)
		if err != nil {
			return err
		}
		if ref.tag == "" {
			return q.removeManifest(ctx, u, repo, q.name, m)
		}
		tag, err := registrydb.New(u.Tx()).GetTag(ctx, registrydb.GetTagParams{OrgID: org, RepositoryID: repo, NameKey: []byte(ref.tag)})
		if err != nil {
			return err
		}
		return q.dropTag(ctx, u, repo, q.name, tag.ID, ref.tag, m.digest)
	}); err != nil {
		return err
	}
	q.w.WriteHeader(http.StatusAccepted)
	return nil
}

// removeManifest deletes a manifest with the tags that name it, and records it.
func (h *registry) removeManifest(ctx context.Context, u *work.Unit, repo uuid.UUID, repository string, m held) error {
	db, org := registrydb.New(u.Tx()), u.Organization()
	parents, err := db.CountParents(ctx, registrydb.CountParentsParams{OrgID: org, ChildID: m.id})
	if err != nil {
		return err
	}
	if parents > 0 {
		return errNamedByIndex()
	}
	if err = h.dropTags(ctx, u, repo, repository, m); err != nil {
		return err
	}
	if _, err = db.DeleteManifest(ctx, registrydb.DeleteManifestParams{OrgID: org, RepositoryID: repo, ID: m.id}); err != nil {
		return err
	}
	if err = h.collectLater(ctx, u); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindManifestDeleted, Target: entry.Ref{Kind: targetRepository, ID: repo},
		Facts: map[string]any{"repository": repository, "digest": m.digest}})
}

// dropTags removes the tags that name a manifest: all of them, however many the setting allows now, since it may have been
// lowered since they were made.
func (h *registry) dropTags(ctx context.Context, u *work.Unit, repo uuid.UUID, repository string, m held) error {
	db := registrydb.New(u.Tx())
	for {
		tags, err := db.ListManifestTags(ctx, registrydb.ListManifestTagsParams{OrgID: u.Organization(), ManifestID: m.id, PageSize: tagPage})
		if err != nil {
			return err
		}
		for _, t := range tags {
			if err = h.dropTag(ctx, u, repo, repository, t.ID, t.Name, m.digest); err != nil {
				return err
			}
		}
		if len(tags) < tagPage {
			return nil
		}
	}
}

// pageSize is a count as the size of a page of a statement: at most what fits one.
func pageSize(n int64) int32 {
	if n < 0 || n > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(n)
}
