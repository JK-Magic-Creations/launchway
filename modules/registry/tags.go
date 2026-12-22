package registry

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/oci"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/registrydb"
)

// tagPage is the most tags one answer holds.
const tagPage = 1000

// setTag makes the tag name the manifest. The repository's row is locked by the caller, so what the tag named before is what the
// entry says.
func (h *registry) setTag(ctx context.Context, u *work.Unit, repo uuid.UUID, repository, name string, manifest uuid.UUID, digest string) error {
	db := registrydb.New(u.Tx())
	org := u.Organization()
	previous := ""
	tag, err := db.GetTag(ctx, registrydb.GetTagParams{OrgID: org, RepositoryID: repo, NameKey: []byte(name)})
	switch {
	case tenancy.IsNoRows(err):
		if err = h.insertTag(ctx, u, repo, name, manifest); err != nil {
			return err
		}
	case err != nil:
		return err
	case tag.ManifestID == manifest:
		return nil
	default:
		before, err := h.byID(ctx, u, repo, tag.ManifestID)
		if err != nil {
			return err
		}
		previous = before.digest
		if _, err = db.MoveTag(ctx, registrydb.MoveTagParams{OrgID: org, ID: tag.ID, ManifestID: manifest, MovedByKind: string(u.Actor().Kind), MovedBy: u.Actor().Ref, Now: u.Now()}); err != nil {
			return err
		}
	}
	return u.Record(ctx, entry.Entry{Kind: KindTagMoved, Target: entry.Ref{Kind: targetRepository, ID: repo},
		Facts: map[string]any{"repository": repository, "tag": name, "digest": digest, "previous": previous}})
}

// insertTag makes a tag the repository does not have, while it has room for one.
func (h *registry) insertTag(ctx context.Context, u *work.Unit, repo uuid.UUID, name string, manifest uuid.UUID) error {
	db := registrydb.New(u.Tx())
	most, err := h.settings.Int(ctx, u, SettingMaxTags)
	if err != nil {
		return err
	}
	count, err := db.CountTags(ctx, registrydb.CountTagsParams{OrgID: u.Organization(), RepositoryID: repo})
	if err != nil {
		return err
	}
	if count >= most {
		return refused(http.StatusForbidden, codeDenied, "the repository has as many tags as it may have")
	}
	id, err := newID()
	if err != nil {
		return err
	}
	return db.InsertTag(ctx, registrydb.InsertTagParams{OrgID: u.Organization(), ID: id, RepositoryID: repo, Name: name, NameKey: []byte(name), ManifestID: manifest,
		MovedByKind: string(u.Actor().Kind), MovedBy: u.Actor().Ref, Now: u.Now()})
}

// dropTag removes a tag and records it.
func (*registry) dropTag(ctx context.Context, u *work.Unit, repo uuid.UUID, repository string, id uuid.UUID, name, digest string) error {
	if _, err := registrydb.New(u.Tx()).DeleteTag(ctx, registrydb.DeleteTagParams{OrgID: u.Organization(), ID: id}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindTagDeleted, Target: entry.Ref{Kind: targetRepository, ID: repo},
		Facts: map[string]any{"repository": repository, "tag": name, "digest": digest}})
}

// listTags serves the tags of a repository, a page at a time in the order of their bytes.
func (q *request) listTags() error {
	query := q.r.URL.Query()
	page := tagPage
	if n := query.Get("n"); n != "" {
		asked, err := strconv.Atoi(n)
		if err != nil || asked < 0 {
			return refused(http.StatusBadRequest, codeUnsupported, "n is a count of tags")
		}
		page = min(asked, tagPage)
	}
	last := query.Get("last")
	if last != "" && !oci.ValidTag(last) {
		return refused(http.StatusBadRequest, codeUnsupported, "last is a tag")
	}
	var names []string
	if err := q.read(func(ctx context.Context, u *work.Unit) error {
		repo, err := find(ctx, u, q.name)
		if err != nil {
			return err
		}
		names, err = registrydb.New(u.Tx()).ListTags(ctx, registrydb.ListTagsParams{OrgID: u.Organization(), RepositoryID: repo, After: []byte(last), PageSize: pageSize(int64(page) + 1)})
		return err
	}); err != nil {
		return err
	}
	if len(names) > page {
		names = names[:page]
		if page > 0 {
			next := url.Values{"n": {strconv.Itoa(page)}, "last": {names[page-1]}}
			q.w.Header().Set("Link", "<"+q.address("tags/list")+"?"+next.Encode()+`>; rel="next"`)
		}
	}
	if names == nil {
		names = []string{}
	}
	writeJSON(q.w, http.StatusOK, struct {
		Name string   `json:"name"`
		Tags []string `json:"tags"`
	}{q.full(), names})
	return nil
}
