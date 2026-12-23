package migcheck

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// classRules are the rules of a classification fixture: its own rules.json, or the repository's, and the kinds of store it registers in
// stores.json.
func classRules(t *testing.T, dir string) Rules {
	t.Helper()
	rules := fixtureRules(t, dir)
	text, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "stores.json")))
	if err != nil {
		return rules
	}
	if rules.Stores, err = ParseStores(dir, text); err != nil {
		t.Fatal(err)
	}
	return rules
}

// Every rule that reads declarations refuses a migration that breaks it, and says which rule.
func TestEachClassRuleRefusesItsFixtures(t *testing.T) {
	for _, rule := range ClassRules() {
		dirs := fixtureDirs(t, "refuse-class", rule)
		if len(dirs) == 0 {
			t.Errorf("rule %s has no fixture that proves it refuses a violation", rule)
		}
		for _, dir := range dirs {
			t.Run(rule+"/"+filepath.Base(dir), func(t *testing.T) {
				files, err := data.Load(fixtureSource(t, dir))
				if err != nil {
					t.Fatal(err)
				}
				found := CheckClassification(files, classRules(t, dir))
				if got := rulesOf(found); !slices.Contains(got, rule) {
					t.Fatalf("the rule %s did not refuse its fixture (rules that did: %v)", rule, got)
				}
			})
		}
	}
}

// A refused fixture breaks one rule, the one it is filed under: a fixture that breaks others proves less than it says.
func TestAFixtureIsRefusedForItsOwnRuleAndNoOther(t *testing.T) {
	for _, rule := range ClassRules() {
		for _, dir := range fixtureDirs(t, "refuse-class", rule) {
			files, err := data.Load(fixtureSource(t, dir))
			if err != nil {
				t.Fatal(err)
			}
			if got := rulesOf(CheckClassification(files, classRules(t, dir))); !slices.Equal(got, []string{rule}) {
				t.Errorf("%s is refused by %v, want only %s", dir, got, rule)
			}
		}
	}
}

// What follows the rules passes them, and passes the rules about statements too: a control that no migration could be written as
// proves nothing.
func TestMigrationsThatFollowTheClassRulesPass(t *testing.T) {
	dirs := fixtureDirs(t, "accept-class", "")
	if len(dirs) < 3 {
		t.Fatalf("only %d controls", len(dirs))
	}
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			files, err := data.Load(fixtureSource(t, dir))
			if err != nil {
				t.Fatal(err)
			}
			rules := classRules(t, dir)
			for _, f := range CheckClassification(files, rules) {
				t.Error(f)
			}
			for _, f := range CheckStatements(files, rules) {
				t.Error(f)
			}
		})
	}
}

func TestADeclarationIsReadStrictly(t *testing.T) {
	good := map[string]Declaration{
		"class=operational":                                             {Class: ClassOperational},
		"class=public; note=shown to all":                               {Class: ClassPublic, Note: "shown to all"},
		"class=secret; enc=sealed":                                      {Class: ClassSecret, Enc: EncSealed},
		"class=personal; enc=sealed; purpose=signing in; retention=30d": {Class: ClassPersonal, Enc: EncSealed, Purpose: "signing in", Retention: "30d"},
	}
	for text, want := range good {
		got, err := ParseDeclaration(text)
		if err != nil || got != want {
			t.Errorf("%q: %+v, %v", text, got, err)
		}
	}
	bad := []string{"", "class", "class=", "class=nothing", "class=operational;note=x", "class=operational; class=public", "class=operational; note=a;b",
		"class=operational; colour=red", "class=operational; note=x ", "class=operational; note= x", "class=operational; note=<x>", "class=secret; enc=other",
		"class=operational; note=" + strings.Repeat("x", 301), "note=only"}
	for _, text := range bad {
		if _, err := ParseDeclaration(text); err == nil {
			t.Errorf("%q was accepted", text)
		}
	}
	for _, r := range []string{"1h", "30d", "7y", "org-lifetime", "row-lifetime"} {
		if !retentionText().MatchString(r) {
			t.Errorf("retention %s was refused", r)
		}
	}
	for _, r := range []string{"0d", "30", "d", "forever", "30 d", "30days"} {
		if retentionText().MatchString(r) {
			t.Errorf("retention %s was accepted", r)
		}
	}
}

func TestTheClassesAreOrderedAndEachSensitiveOneHasAWayToBeProtected(t *testing.T) {
	prev := 100
	for _, c := range Classes() {
		if c.rank() >= prev {
			t.Errorf("%s is not stricter than the one before it", c)
		}
		prev = c.rank()
		if c.sensitive() != (len(c.allowed()) > 0) {
			t.Errorf("%s: sensitive %v but %d ways to protect it", c, c.sensitive(), len(c.allowed()))
		}
	}
	if Class("nothing").rank() != -1 {
		t.Error("an unknown class has a rank")
	}
	for _, e := range Encs() {
		if e.suffix() == "" {
			t.Errorf("%s has no column suffix", e)
		}
	}
	if Enc("").suffix() != "" {
		t.Error("the clear has a suffix")
	}
}

func TestStoreKindsAreReadStrictly(t *testing.T) {
	kind := func(mods string) string {
		return `{"kinds":[{"name":"logs","class":"customer-content","encryption":"envelope-per-organization","key_custody":"platform","reason":"build logs"` + mods + `}]}`
	}
	if kinds, err := ParseStores("good", []byte(kind(""))); err != nil || len(kinds) != 1 || kinds[0].Name != "logs" {
		t.Fatalf("a good file: %v, %v", kinds, err)
	}
	cases := map[string]string{
		"not json":                          `{`,
		"an unknown field":                  kind(`,"safe":true`),
		"twice":                             `{"kinds":[{"name":"a","class":"public","encryption":"none","key_custody":"platform","reason":"x"},{"name":"a","class":"public","encryption":"none","key_custody":"platform","reason":"x"}]}`,
		"a bad name":                        `{"kinds":[{"name":"Logs","class":"public","encryption":"none","key_custody":"platform","reason":"x"}]}`,
		"a bad class":                       `{"kinds":[{"name":"a","class":"x","encryption":"none","key_custody":"platform","reason":"x"}]}`,
		"a bad encryption":                  `{"kinds":[{"name":"a","class":"public","encryption":"rot13","key_custody":"platform","reason":"x"}]}`,
		"secret content in clear":           `{"kinds":[{"name":"a","class":"` + string(ClassSecret) + `","encryption":"none","key_custody":"platform","reason":"x"}]}`,
		"personal under the operator's key": `{"kinds":[{"name":"a","class":"personal","encryption":"provider-managed","key_custody":"platform","reason":"x"}]}`,
		"a bad custody":                     `{"kinds":[{"name":"a","class":"public","encryption":"none","key_custody":"anyone","reason":"x"}]}`,
		"customer keys on a store the operator encrypts": `{"kinds":[{"name":"a","class":"customer-content","encryption":"provider-managed","key_custody":"customer-capable","reason":"x"}]}`,
		"customer content under the operator's key":      `{"kinds":[{"name":"a","class":"customer-content","encryption":"provider-managed","key_custody":"platform","reason":"x"}]}`,
		"no reason": `{"kinds":[{"name":"a","class":"public","encryption":"none","key_custody":"platform","reason":""}]}`,
	}
	for name, text := range cases {
		if _, err := ParseStores(name, []byte(text)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if kinds, err := LoadStores("testdata/no-such-stores.json"); err != nil || kinds != nil {
		t.Errorf("a missing file is an empty list: %v, %v", kinds, err)
	}
	if _, err := LoadStores("testdata"); err == nil {
		t.Error("a directory was read as a file of store kinds")
	}
}

func TestTheRepositoryStoreKindsAreRead(t *testing.T) {
	rules := repoRules(t)
	for _, k := range rules.Stores {
		if _, err := ParseStores(k.Name, []byte(`{"kinds":[]}`)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := LoadStores(filepath.Join("..", "..", "quality", "stores.json")); err != nil {
		t.Fatalf("quality/stores.json: %v", err)
	}
}

// The one list of tables that may hold wrapped keys is pinned.
func TestTheTablesOfWrappedKeysAreExactlyThese(t *testing.T) {
	var got []string
	for _, w := range repoRules(t).WrappedKeyTables {
		got = append(got, w.Table)
	}
	if want := []string{"kernel.org_keys", "kernel.directory_keys", "kernel.peer_keys"}; !slices.Equal(got, want) {
		t.Errorf("tables of wrapped keys changed: %v, was %v: a change here is a design decision", got, want)
	}
}

func TestAWrappedKeyTableNeedsItsNameAndAReason(t *testing.T) {
	for _, text := range []string{
		`{"scope_column":"org_id","wrapped_key_tables":[{"table":"x","reason":"y"}]}`,
		`{"scope_column":"org_id","wrapped_key_tables":[{"table":"a.b","reason":""}]}`,
	} {
		if _, err := ParseRules("x", []byte(`{"migrations": `+text+`}`)); err == nil {
			t.Errorf("%s was accepted", text)
		}
	}
}

// Moving a column to another way of protection is a change, and says what was done to the values.
func TestChangingTheWayAColumnIsProtectedNeedsItsReencryptionDeclared(t *testing.T) {
	w := &walker{m: &Model{byKey: map[string]*TableInfo{}}}
	old := Declaration{Class: ClassPersonal, Enc: EncRef}
	w.change("here", "t.c", old, Declaration{Class: ClassPersonal, Enc: EncSealed})
	if got := rulesOf(w.m.findings); !slices.Equal(got, []string{RuleClassChange}) {
		t.Fatalf("a move to another way with no reason: %v", got)
	}
	w.m.findings = nil
	w.change("here", "t.c", old, Declaration{Class: ClassPersonal, Enc: EncSealed, Reencrypt: "a job sealed every value"})
	w.change("here", "t.c", old, Declaration{Class: ClassSecret, Enc: EncRef})
	if len(w.m.findings) != 0 {
		t.Fatalf("a declared move, or a stricter class in the same way, was refused: %v", w.m.findings)
	}
}
