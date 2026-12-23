package pipelines_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationrule"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// Who may read a pipeline reads its file over the wire, with no right on the repository, which is hosted elsewhere; the reasons for which
// there is none, and a request for two files at once, are answered in words.
func TestTheFileOfAPipelineIsReadOverTheWire(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	path := "/pipelines/payments/file"
	refused := func(query string, status int, says string) {
		t.Helper()
		if got, _ := s.send(t, "maintainer", "GET", path+query, ""); got.status != status || !strings.Contains(fmt.Sprint(got.body), says) {
			t.Errorf("%s: %d %v, want %d and %q", query, got.status, got.body, status, says)
		}
	}
	refused("", 404, "no Station has read the file of this pipeline yet")
	started, _ := s.send(t, "owner", "POST", "/pipelines/payments/flights", `{"ref":"release/1"}`)
	refused("", 404, "Flight 1 still waits for a Station")
	refused("?ref=release/1&flight=1", 422, "not both")
	refused("?flight=2", 404, "no such Flight")
	refused("?ref=a..b", 422, "a ref cannot hold")

	keepRead(t, s, started.body, commented)
	for _, query := range []string{"", "?ref=release/1", "?flight=1"} {
		got, _ := s.send(t, "maintainer", "GET", path+query, "")
		check, isObject := got.body["check"].(map[string]any)
		if valid, isBool := check["valid"].(bool); !isObject || !isBool || !valid || check["graph"] == nil {
			t.Errorf("%s: the check: %v", query, check)
		}
		if got.status != 200 || field(got.body, "text") != commented || field(got.body, "form") != "file" || field(got.body, "ref") != "release/1" || field(got.body, "read_at") == "" {
			t.Errorf("%s: %d %v", query, got.status, got.body)
		}
	}
	refused("?ref=main", 404, `no Station has read the file of this pipeline at`)
}

// A file that names a pool of Stations that is not there is shown with that, as a check of the same text says it.
func TestAReadFileThatNamesAPoolThatIsNotThereSaysSo(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	started, _ := s.send(t, "owner", "POST", "/pipelines/payments/flights", `{"ref":"main"}`)
	keepRead(t, s, started.body, "steps:\n  a: {image: registry.example.com/i:1, run: x, station: {pool: nowhere}}\n")
	got, _ := s.send(t, "maintainer", "GET", "/pipelines/payments/file", "")
	check, isObject := got.body["check"].(map[string]any)
	valid, isBool := check["valid"].(bool)
	if got.status != 200 || !isObject || !isBool || valid || check["graph"] != nil || !strings.Contains(fmt.Sprint(check["problems"]), `there is no pool of Stations named "nowhere"`) {
		t.Errorf("the check: %d %v", got.status, got.body)
	}
}

// keepRead keeps a text as the file a Station read for the Flight that was started.
func keepRead(t *testing.T, s *flightServer, started map[string]any, text string) {
	t.Helper()
	flight, pipeline := uuid.MustParse(field(started, "id")), uuid.MustParse(field(started, "pipeline_id"))
	if err := s.units.Do(actortest.User(t.Context(), person, uuid.New()), s.scope, false, func(ctx context.Context, u *work.Unit) error {
		q, sum := pipelinesdb.New(u.Tx()), sha256.Sum256([]byte(text))
		id, err := q.KeepDefinitionFile(ctx, pipelinesdb.KeepDefinitionFileParams{OrgID: u.Organization(), ID: uuid.New(), PipelineID: pipeline, Sha256: sum[:], Body: []byte(text)})
		if err != nil {
			return err
		}
		if _, err = q.SetFlightFile(ctx, pipelinesdb.SetFlightFileParams{OrgID: u.Organization(), ID: flight, FileID: id, ReadAt: u.Now()}); err != nil {
			return err
		}
		p, err := q.GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: pipeline})
		if err != nil {
			return err
		}
		if _, err = q.RecordReadFrom(ctx, pipelinesdb.RecordReadFromParams{OrgID: u.Organization(), ID: flight, Source: stationrule.Source(p.RepositoryUrl, "", p.DefinitionPath, p.DefaultBranch)}); err != nil {
			return err
		}
		return recordStart(ctx, u, flight, pipeline)
	}); err != nil {
		t.Fatal(err)
	}
}

// Who may run the pipeline has its file read, and who may see it follows the read; the answer says that no Station is connected.
func TestAReadOfTheFileIsAskedForOverTheWire(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	path := "/pipelines/payments/file-reads"
	asked, headers := s.send(t, "owner", "POST", path, `{"ref":"release/1"}`)
	id := field(asked.body, "id")
	if asked.status != 201 || field(asked.body, "status") != "waiting" || field(asked.body, "ref") != "release/1" || !strings.Contains(field(asked.body, "wait"), "No Station of the pipeline's pool is connected") ||
		!strings.HasSuffix(headers.Get("Location"), path+"/"+id) {
		t.Fatalf("asking: %d %v %v", asked.status, asked.body, headers)
	}
	if again, _ := s.send(t, "owner", "POST", path, `{"ref":"release/1"}`); again.status != 200 || field(again.body, "id") != id {
		t.Errorf("asking again: %d %v", again.status, again.body)
	}
	if got, _ := s.send(t, "maintainer", "GET", path+"/"+id, ""); got.status != 200 || field(got.body, "status") != "waiting" {
		t.Errorf("the read: %d %v", got.status, got.body)
	}
	for _, c := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", path + "/" + uuid.NewString(), "", 404},
		{"GET", path + "/none", "", 400},
		{"POST", path, `{"ref":"a..b"}`, 422},
		{"POST", "/pipelines/nobody/file-reads", "", 404},
	} {
		if got, _ := s.send(t, "owner", c.method, c.path, c.body); got.status != c.status {
			t.Errorf("%s %s: %d %v, want %d", c.method, c.path, got.status, got.body, c.status)
		}
	}
}
