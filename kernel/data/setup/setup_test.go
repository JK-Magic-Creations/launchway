package setup_test

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data/setup"
)

var logins = setup.Logins{Owner: "own_x", App: "app_x", Read: "read_x", Erase: "erase_x", Backup: "backup_x"}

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
		if strings.Contains(out, "{{") || strings.Contains(out, "lw_owner") || strings.Contains(out, "lw_app") || strings.Contains(out, "lw_erase") {
			t.Errorf("%s still holds a template action or a fixed login name", name)
		}
	}
}

func TestBadNamesAreRefused(t *testing.T) {
	for name, l := range map[string]setup.Logins{
		"quote":             {Owner: "o'x", App: "a", Read: "r", Erase: "e"},
		"upper":             {Owner: "Owner", App: "a", Read: "r", Erase: "e"},
		"same":              {Owner: "a", App: "a", Read: "r", Erase: "e"},
		"empty":             {Owner: "o", App: "", Read: "r", Erase: "e"},
		"semicolon":         {Owner: "o;drop", App: "a", Read: "r", Erase: "e"},
		"no erase":          {Owner: "o", App: "a", Read: "r"},
		"erase is owner":    {Owner: "o", App: "a", Read: "r", Erase: "o"},
		"erase is app":      {Owner: "o", App: "a", Read: "r", Erase: "a"},
		"erase is read":     {Owner: "o", App: "a", Read: "r", Erase: "r"},
		"backup is the app": {Owner: "o", App: "a", Read: "r", Erase: "e", Backup: "a"},
		"bad backup":        {Owner: "o", App: "a", Read: "r", Erase: "e", Backup: "b;x"},
		"bad erase":         {Owner: "o", App: "a", Read: "r", Erase: "E;x"},
	} {
		if _, err := setup.Render(setup.Database, l, setup.Vars{}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := setup.Render(setup.Grants, logins, setup.Vars{Schema: "x; drop"}); err == nil {
		t.Error("a bad schema name was accepted")
	}
	if _, err := setup.Render(setup.Backup, setup.Logins{Owner: "o", App: "a", Read: "r", Erase: "e"}, setup.Vars{}); err == nil {
		t.Error("the backup script was rendered without a backup login")
	}
	if _, err := setup.Render("missing.sql", logins, setup.Vars{}); err == nil {
		t.Error("a script that is not there was rendered")
	}
}
