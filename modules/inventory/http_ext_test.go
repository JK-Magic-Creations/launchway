package inventory_test

import (
	"testing"

	"github.com/google/uuid"
)

// The names of the levels are read by anyone who may read and set only by the holder of the configure permission.
func TestTheLevelNameRoutesAnswerAsTheContractNames(t *testing.T) {
	s := newServer(t)
	got := s.owner(t, "GET", "/level-names", "")
	levels := items2(got.body, "levels")
	if got.status != 200 || len(levels) != 3 {
		t.Fatalf("read: %d %v", got.status, got.body)
	}
	body := `{"levels":[{"level":"product","singular":"Business application","plural":"Business applications"}]}`
	if denied := s.call(t, "maintainer", "acme", "PUT", "/level-names", body); denied.status != 404 {
		t.Errorf("a manager names the levels: %d", denied.status)
	}
	if denied := s.call(t, "reader", "acme", "PUT", "/level-names", body); denied.status != 404 {
		t.Errorf("a reader names the levels: %d", denied.status)
	}
	set := s.owner(t, "PUT", "/level-names", body)
	if set.status != 200 || field(firstOf(t, set.body, "levels"), "singular") != "Business application" {
		t.Errorf("set: %d %v", set.status, set.body)
	}
	if bad := s.owner(t, "PUT", "/level-names", `{"levels":[{"level":"product","singular":"x"}]}`); bad.status != 400 && bad.status != 422 {
		t.Errorf("a level with one name: %d", bad.status)
	}
	if bad := s.owner(t, "PUT", "/level-names", `{"levels":[{"level":"product","singular":"x","plural":""}]}`); bad.status != 422 {
		t.Errorf("a level with one name empty: %d", bad.status)
	}
	other := s.call(t, "owner", "other", "GET", "/level-names", "")
	if field(firstOf(t, other.body, "levels"), "singular") != "Product" {
		t.Errorf("another Organization's names: %v", other.body)
	}
}

// firstOf is the first object of the list under a key of a body.
func firstOf(t *testing.T, body map[string]any, key string) map[string]any {
	t.Helper()
	list := items2(body, key)
	if len(list) == 0 {
		t.Fatalf("no %s in %v", key, body)
	}
	one, ok := list[0].(map[string]any)
	if !ok {
		t.Fatalf("the first of %s is %v", key, list[0])
	}
	return one
}

// items2 is the list under a key of a body.
func items2(body map[string]any, key string) []any {
	if v, ok := body[key].([]any); ok {
		return v
	}
	return nil
}

// A scheme is defined by the holder of the configure permission, listed by anyone, retired at the version read, and held to its
// values over the routes of Products and Projects.
func TestTheSchemeRoutesAnswerAsTheContractNames(t *testing.T) {
	s := newServer(t)
	scheme := `{"key":"asset_id","label":"Asset id","pattern":"AS-[0-9]+","unique":true,"levels":["product","project"]}`
	if denied := s.call(t, "maintainer", "acme", "POST", "/identifier-schemes", scheme); denied.status != 404 {
		t.Errorf("a manager defines a scheme: %d", denied.status)
	}
	made := s.owner(t, "POST", "/identifier-schemes", scheme)
	if made.status != 201 || made.etag == "" || field(made.body, "key") != "asset_id" || isTrue(made.body["retired"]) {
		t.Fatalf("define: %d %v", made.status, made.body)
	}
	if again := s.owner(t, "POST", "/identifier-schemes", scheme); again.status != 409 {
		t.Errorf("the key again: %d", again.status)
	}
	if bad := s.owner(t, "POST", "/identifier-schemes", `{"key":"x","label":"x","pattern":"(","levels":["project"]}`); bad.status != 422 {
		t.Errorf("a pattern that is none: %d", bad.status)
	}
	page := s.call(t, "reader", "acme", "GET", "/identifier-schemes?state=active", "")
	if page.status != 200 || len(items(page.body)) != 1 {
		t.Errorf("the list: %d %v", page.status, page.body)
	}
}

// A scheme is retired at the version read; the schemes of another Organization are out of reach.
func TestTheSchemeRoutesRetireAtTheVersionRead(t *testing.T) {
	s := newServer(t)
	made := s.owner(t, "POST", "/identifier-schemes", `{"key":"asset_id","label":"Asset id","levels":["project"]}`)
	if stale := s.owner(t, "POST", "/identifier-schemes/asset_id/retire", `{}`, "If-Match", `"stale"`); stale.status != 412 {
		t.Errorf("a stale retire: %d", stale.status)
	}
	if none := s.owner(t, "POST", "/identifier-schemes/asset_id/retire", `{}`); none.status != 428 {
		t.Errorf("a retire with no If-Match: %d", none.status)
	}
	retired := s.owner(t, "POST", "/identifier-schemes/asset_id/retire", `{}`, "If-Match", made.etag)
	if retired.status != 200 || !isTrue(retired.body["retired"]) {
		t.Errorf("retire: %d %v", retired.status, retired.body)
	}
	if theirs := s.call(t, "owner", "other", "GET", "/identifier-schemes", ""); theirs.status != 200 || len(items(theirs.body)) != 0 {
		t.Errorf("another Organization's schemes: %d %v", theirs.status, theirs.body)
	}
}

// An identifier is set on a Project and a Product over their routes, held to the pattern and to uniqueness, and found by the filter.
func TestTheIdentifierRoutesHoldValuesToTheirScheme(t *testing.T) {
	s := newServer(t)
	scheme := `{"key":"asset_id","label":"Asset id","pattern":"AS-[0-9]+","unique":true,"levels":["product","project"]}`
	if made := s.owner(t, "POST", "/identifier-schemes", scheme); made.status != 201 {
		t.Fatalf("define: %d", made.status)
	}
	id := s.w.project(t, s.acme, uuid.Nil, "checkout").ID.String()
	got := s.owner(t, "GET", "/projects/"+id, "")
	set := s.owner(t, "PATCH", "/projects/"+id, `{"identifiers":[{"scheme":"asset_id","value":"AS-1"}]}`, "If-Match", got.etag)
	if set.status != 200 || len(items2(set.body, "identifiers")) != 1 {
		t.Fatalf("an identifier on a Project: %d %v", set.status, set.body)
	}
	if bad := s.owner(t, "PATCH", "/projects/"+id, `{"identifiers":[{"scheme":"asset_id","value":"nope"}]}`, "If-Match", set.etag); bad.status != 422 {
		t.Errorf("a value off the pattern: %d", bad.status)
	}
	if taken := s.owner(t, "POST", "/products", `{"name":"Payments","identifiers":[{"scheme":"asset_id","value":"AS-1"}]}`); taken.status != 409 {
		t.Errorf("a value held by a Project: %d", taken.status)
	}
	found := s.owner(t, "GET", "/projects?identifier=asset_id:AS-1", "")
	if found.status != 200 || len(items(found.body)) != 1 {
		t.Errorf("the filter by identifier: %d %v", found.status, found.body)
	}
	if bad := s.owner(t, "GET", "/projects?identifier=asset_id", ""); bad.status != 422 {
		t.Errorf("an identifier with no value: %d", bad.status)
	}
}

// A custom field is defined, listed, set on a Product and a Project, filtered on and retired over the routes.
func TestTheFieldRoutesAnswerAsTheContractNames(t *testing.T) {
	s := newServer(t)
	def := `{"level":"project","key":"pci","label":"In scope of card rules","type":"yes_no","editable_by":"owner"}`
	if denied := s.call(t, "maintainer", "acme", "POST", "/field-definitions", def); denied.status != 404 {
		t.Errorf("a manager defines a field: %d", denied.status)
	}
	made := s.owner(t, "POST", "/field-definitions", def)
	if made.status != 201 || field(made.body, "key") != "pci" || field(made.body, "editable_by") != "owner" {
		t.Fatalf("define: %d %v", made.status, made.body)
	}
	if again := s.owner(t, "POST", "/field-definitions", def); again.status != 409 {
		t.Errorf("the key again: %d", again.status)
	}
	if bad := s.owner(t, "POST", "/field-definitions", `{"level":"project","key":"tier","label":"Tier","type":"choice"}`); bad.status != 422 {
		t.Errorf("a choice with no choices: %d", bad.status)
	}
	if page := s.call(t, "reader", "acme", "GET", "/field-definitions?level=project", ""); page.status != 200 || len(items(page.body)) != 1 {
		t.Errorf("the list: %d %v", page.status, page.body)
	}
	retired := s.owner(t, "POST", "/field-definitions/project/pci/retire", `{}`, "If-Match", made.etag)
	if retired.status != 200 || !isTrue(retired.body["retired"]) {
		t.Errorf("retire: %d %v", retired.status, retired.body)
	}
	if missing := s.owner(t, "POST", "/field-definitions/project/none/retire", `{}`, "If-Match", made.etag); missing.status != 404 {
		t.Errorf("a field that is not there: %d", missing.status)
	}
}

// A value of a custom field is set on a Project over its route, held to its type, and found by the filter.
func TestTheFieldValueRoutesHoldValuesToTheirType(t *testing.T) {
	s := newServer(t)
	if made := s.owner(t, "POST", "/field-definitions", `{"level":"project","key":"pci","label":"In scope of card rules","type":"yes_no","editable_by":"owner"}`); made.status != 201 {
		t.Fatalf("define: %d", made.status)
	}
	id := s.w.project(t, s.acme, uuid.Nil, "checkout").ID.String()
	got := s.owner(t, "GET", "/projects/"+id, "")
	set := s.owner(t, "PATCH", "/projects/"+id, `{"fields":[{"key":"pci","value":"true"}]}`, "If-Match", got.etag)
	if set.status != 200 || len(items2(set.body, "fields")) != 1 {
		t.Fatalf("a value on a Project: %d %v", set.status, set.body)
	}
	if bad := s.owner(t, "PATCH", "/projects/"+id, `{"fields":[{"key":"pci","value":"maybe"}]}`, "If-Match", set.etag); bad.status != 422 {
		t.Errorf("a value of the wrong type: %d", bad.status)
	}
	if found := s.owner(t, "GET", "/projects?field=pci:true", ""); found.status != 200 || len(items(found.body)) != 1 {
		t.Errorf("the filter by field: %d %v", found.status, found.body)
	}
	if bad := s.owner(t, "GET", "/projects?field=pci", ""); bad.status != 422 {
		t.Errorf("a field with no value: %d", bad.status)
	}
}
