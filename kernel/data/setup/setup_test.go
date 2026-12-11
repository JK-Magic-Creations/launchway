package setup_test

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data/setup"
)

var logins = setup.Logins{Owner: "own_x", App: "app_x", Read: "read_x"}

func TestEveryScriptRendersWithTheNamesFilledIn(t *testing.T) {
	files, err := fs.Glob(setup.Files, "*.sql")
	if err != nil || len(files) < 5 {
		t.Fatalf("scripts: %v, %v", files, err)
	}
	for _, name := range files {
		out, err := setup.Render(name, logins, setup.Vars{Schema: "kernel", Index: "i_idx"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if strings.Contains(out, "{{") || strings.Contains(out, "lw_owner") || strings.Contains(out, "lw_app") {
			t.Errorf("%s still holds a template action or a fixed login name", name)
		}
	}
}

func TestBadNamesAreRefused(t *testing.T) {
	for name, l := range map[string]setup.Logins{
		"quote":     {Owner: "o'x", App: "a", Read: "r"},
		"upper":     {Owner: "Owner", App: "a", Read: "r"},
		"same":      {Owner: "a", App: "a", Read: "r"},
		"empty":     {Owner: "o", App: "", Read: "r"},
		"semicolon": {Owner: "o;drop", App: "a", Read: "r"},
	} {
		if _, err := setup.Render(setup.Database, l, setup.Vars{}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := setup.Render(setup.Grants, logins, setup.Vars{Schema: "x; drop"}); err == nil {
		t.Error("a bad schema name was accepted")
	}
	if _, err := setup.Render("missing.sql", logins, setup.Vars{}); err == nil {
		t.Error("a script that is not there was rendered")
	}
}
