package source

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/expression"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

type plainSealer struct{}

func (plainSealer) Seal(_ context.Context, _ string, plain []byte) (string, error) {
	return "sealed:" + string(plain), nil
}

// A definition saved before the language change is converted once at start: the new text works on an event, the
// old text is kept, and a definition that cannot be converted is left as it was, flagged, and counted.
func TestSavedDefinitionsAreConvertedOnce(t *testing.T) {
	if testdb.Postgres() {
		t.Skip("the test marks rows as old by writing to SQLite")
	}
	addr := testdb.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng, err := engine.Open(engine.Options{Database: addr, Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, s := range []engine.EventSource{
		{Project: "app", Name: "good", Ref: "main", Filter: `body.action == "released" && body.release.n >= 3`,
			DedupeKey: `join([body.release.version, default(body.env, "dev")], "@")`,
			Mapping:   map[string]string{"version": "body.release.version", "dry": `body.env != "prod"`}},
		{Project: "app", Name: "broken", Ref: "main", Filter: `body.action ==`},
	} {
		if _, err := eng.CreateEventSource(ctx, s, "secret", plainSealer{}); err != nil {
			t.Fatal(err)
		}
	}
	// Rows made by an older server are in the old language: mark them so.
	raw, err := sql.Open("sqlite", "file:"+addr)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(`UPDATE event_sources SET expr_version = 1`); err != nil {
		t.Fatal(err)
	}

	converted, refused, err := ConvertSavedExpressions(eng, log)
	if err != nil || converted != 1 || refused != 1 {
		t.Fatalf("converted %d, refused %d, %v", converted, refused, err)
	}
	good, _, err := eng.EventSourceNamed("app", "good")
	if err != nil || good.LegacyExpressions {
		t.Fatalf("%+v %v", good, err)
	}
	if want := `at(body, "action") == "released" && ge(at(body, "release.n"), 3.0)`; good.Filter != want {
		t.Fatalf("the filter is %s", good.Filter)
	}
	body, _ := expression.ParseBody([]byte(`{"action":"released","env":"prod","release":{"version":"v7","n":4}}`))
	vars := map[string]any{"body": body}
	f, err := expression.CompileDecision(expression.EventEnv, good.Filter)
	if ok, err2 := f.Evaluate(ctx, vars); err != nil || err2 != nil || !ok {
		t.Fatalf("the converted filter: %v %v %v", ok, err, err2)
	}
	for in, want := range map[string]string{good.DedupeKey: "v7@prod", good.Mapping["version"]: "v7", good.Mapping["dry"]: "false"} {
		x, err := expression.CompileValue(expression.EventEnv, in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if got, err := x.Text(ctx, vars); err != nil || got != want {
			t.Fatalf("%s = %q %v, want %q", in, got, err, want)
		}
	}
	var original string
	if err := raw.QueryRow(`SELECT expr_original FROM event_sources WHERE name = 'good'`).Scan(&original); err != nil ||
		!strings.Contains(original, `body.action == \"released\"`) {
		t.Fatalf("the old text was not kept: %q %v", original, err)
	}
	broken, _, _ := eng.EventSourceNamed("app", "broken")
	if !broken.LegacyExpressions || broken.Filter != `body.action ==` {
		t.Fatalf("%+v", broken)
	}
	// A second start finds one still unconverted, and converts nothing again.
	if c, r, err := ConvertSavedExpressions(eng, log); err != nil || c != 0 || r != 1 {
		t.Fatalf("%d %d %v", c, r, err)
	}
	// A server that does not know the fingerprint edits the converted row: it is seen as old text, never read as CEL,
	// and is converted again at the next start.
	if _, err := raw.Exec(`UPDATE event_sources SET filter_expr = 'body.action == "edited"', dedupe_expr = 'body.id', mapping = '{}' WHERE name = 'good'`); err != nil {
		t.Fatal(err)
	}
	if edited, _, _ := eng.EventSourceNamed("app", "good"); !edited.LegacyExpressions {
		t.Fatal("an edit by an older server was read as the new language")
	}
	if c, r, err := ConvertSavedExpressions(eng, log); err != nil || c != 1 || r != 1 {
		t.Fatalf("%d %d %v", c, r, err)
	}
	if again, _, _ := eng.EventSourceNamed("app", "good"); again.LegacyExpressions || again.Filter != `at(body, "action") == "edited"` {
		t.Fatalf("%+v", again)
	}
}
