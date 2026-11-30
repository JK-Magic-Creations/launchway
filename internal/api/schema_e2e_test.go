package api

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// /readyz and /api/v1/info say which schema this build knows and which the
// database is at. A running server whose database a newer release has
// migrated in a breaking way stops being ready.
func TestReadyzAndInfoReportTheSchema(t *testing.T) {
	e := setup(t, 5*time.Second)
	type schema struct{ Code, Database, Minimum int }
	var ready struct {
		Status string
		Error  string
		Schema schema
	}
	var info struct{ Schema schema }
	getJSON(t, e.srv.URL+"/readyz", &ready)
	getJSON(t, e.srv.URL+"/api/v1/info", &info)
	if ready.Status != "ok" || ready.Schema.Code == 0 || ready.Schema != info.Schema ||
		ready.Schema.Code != ready.Schema.Database || ready.Schema.Minimum > ready.Schema.Code {
		t.Fatalf("readyz %+v, info %+v", ready, info)
	}

	driver, dsn := "sqlite", "file:"+e.db
	if testdb.Postgres() {
		driver, dsn = "pgx", e.db
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	next := ready.Schema.Code + 1
	for _, key := range []string{"schema_version", "schema_min"} {
		q := `UPDATE meta SET value = '` + strconv.Itoa(next) + `' WHERE key = '` + key + `'`
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	resp, err := http.Get(e.srv.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	decodeBody(t, resp, &ready)
	if resp.StatusCode != http.StatusServiceUnavailable || ready.Status != "incompatible" ||
		!strings.Contains(ready.Error, "needs a Launchway build that knows schema "+strconv.Itoa(next)+" or newer") {
		t.Fatalf("readyz after a breaking migration: %d %+v", resp.StatusCode, ready)
	}
	// A server starting now refuses, saying the same.
	if _, err := engine.Open(engine.Options{Database: e.db, Logger: quiet()}); err == nil ||
		!strings.Contains(err.Error(), "knows schema "+strconv.Itoa(next)+" or newer") {
		t.Fatalf("starting against it: %v", err)
	}
}

// The health answers are public. When the catalog differs from what the migrations create, they say so in one word and nothing
// else: no object name, no count, no fingerprint (those are for `launchway doctor migrations`, which reads the database itself).
func TestHealthAnswersSayOnlyThatTheCatalogDriftedAndNeverWhat(t *testing.T) {
	if testdb.Template() {
		t.Skip("the application role of template mode cannot create the table this test makes by hand")
	}
	dbAddr := testdb.New(t)
	first, err := engine.Open(engine.Options{Database: dbAddr, Logger: quiet()})
	if err != nil {
		t.Fatal(err)
	}
	first.Close()
	driver, dsn := "sqlite", "file:"+dbAddr
	if testdb.Postgres() {
		driver, dsn = "pgx", dbAddr
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE secret_table_made_by_hand (secret_column INTEGER)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	eng, err := engine.Open(engine.Options{Database: dbAddr, Logger: quiet()})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	srv := httptest.NewServer((&Server{Engine: eng, RunnerToken: "secret", Actor: "tester", Log: quiet()}).Handler())
	defer srv.Close()
	for _, path := range []string{"/readyz", "/api/v1/info"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var body struct{ Schema map[string]any }
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("%s: %v\n%s", path, err, raw)
		}
		if body.Schema["catalog"] != "drift" {
			t.Errorf("%s: schema.catalog is %v, want drift:\n%s", path, body.Schema["catalog"], raw)
		}
		for _, leak := range []string{"secret_table", "secret_column", "sha256", "missing", "extra", "total", "fingerprint"} {
			if strings.Contains(string(raw), leak) {
				t.Errorf("%s says %q to anyone who asks:\n%s", path, leak, raw)
			}
		}
		for k := range body.Schema {
			if k != "code" && k != "database" && k != "minimum" && k != "catalog" {
				t.Errorf("%s: unexpected schema field %q", path, k)
			}
		}
	}
}
