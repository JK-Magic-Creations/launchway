package appconfig

import (
	"errors"
	"strings"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestValueValidation(t *testing.T) {
	cases := []struct {
		name string
		d    Def
		in   any
		ok   bool
		want any
	}{
		{"string pattern ok", Def{Type: String, Rules: Rules{Regex: `^[a-z]+$`}}, "abc", true, "abc"},
		{"string pattern bad", Def{Type: String, Rules: Rules{Regex: `^[a-z]+$`}}, "ABC", false, nil},
		{"enum", Def{Type: String, Rules: Rules{Enum: []string{"a", "b"}}}, "c", false, nil},
		{"length", Def{Type: String, Rules: Rules{MaxLength: ptr(3)}}, "abcd", false, nil},
		{"number text", Def{Type: Number}, "42", true, 42.0},
		{"number max", Def{Type: Number, Rules: Rules{Max: ptr(10.0)}}, 11.0, false, nil},
		{"number min", Def{Type: Number, Rules: Rules{Min: ptr(1.0)}}, 0.0, false, nil},
		{"bool text", Def{Type: Bool}, "yes", true, true},
		{"bool bad", Def{Type: Bool}, "maybe", false, nil},
		{"duration", Def{Type: Duration, Rules: Rules{MaxTime: "1m"}}, "30s", true, "30s"},
		{"duration high", Def{Type: Duration, Rules: Rules{MaxTime: "1m"}}, "2m", false, nil},
		{"duration junk", Def{Type: Duration}, "soon", false, nil},
		{"secret ref", Def{Type: Secret}, "vault://team/app#key", true, "vault://team/app#key"},
		{"secret value refused", Def{Type: Secret}, "hunter2", false, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.d.Name = "x"
			got, err := c.d.Value(c.in)
			if (err == nil) != c.ok {
				t.Fatalf("err = %v, want ok %v", err, c.ok)
			}
			if c.ok && !Same(got, c.want) {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
}

func TestJSONSchema(t *testing.T) {
	d := Def{Name: "limits", Type: JSON, Rules: Rules{Schema: []byte(`{"type":"object","required":["rps"],"properties":{"rps":{"type":"integer","minimum":1}}}`)}}
	if err := d.Check(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Value(`{"rps": 5}`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Value(map[string]any{"rps": 0.0}); err == nil {
		t.Fatal("a value below the minimum was accepted")
	}
	if _, err := d.Value(`{"other": 1}`); err == nil {
		t.Fatal("a value missing a required field was accepted")
	}
}

func TestDefCheck(t *testing.T) {
	bad := []Def{
		{Name: "1x", Type: String},
		{Name: "x", Type: "float"},
		{Name: "x", Type: Secret, Mode: Live},
		{Name: "x", Type: String, Rules: Rules{Regex: "("}},
		{Name: "x", Type: Number, Rules: Rules{Min: ptr(5.0), Max: ptr(1.0)}},
		{Name: "x", Type: Number, Rules: Rules{Max: ptr(5.0)}, Safe: 9.0},
		{Name: "x", Type: String, Rules: Rules{Schema: []byte(`{}`)}},
	}
	for i, d := range bad {
		if d.Check() == nil {
			t.Errorf("case %d was accepted", i)
		}
	}
}

func TestPrecedenceFollowsTheDesign(t *testing.T) {
	// The worked example: db.pool_size.
	layers := []Layer{
		{Owner: OwnerRepository, Value: 20.0},
		{Owner: OwnerApplication, Value: 10.0},
		{Owner: OwnerApplication, Environment: "prod", Value: 40.0},
	}
	for place, want := range map[Placement]float64{
		{Environment: "dev", Zone: "us-east"}:  10,
		{Environment: "prod", Zone: "us-east"}: 40,
	} {
		v, ok, err := Effective(layers, place)
		if err != nil || !ok || v != want {
			t.Fatalf("%v: got %v %v %v, want %v", place, v, ok, err, want)
		}
	}
	// A zone layer alone is fine; with the environment layer it is a conflict
	// for the place they share.
	withZone := append(layers, Layer{Owner: OwnerApplication, Zone: "eu-west", Value: 30.0})
	if err := CheckLayers(withZone); err == nil {
		t.Fatal("an environment layer and a zone layer that disagree were accepted")
	} else {
		var c *Conflict
		if !errors.As(err, &c) || c.Placement.Environment != "prod" || c.Placement.Zone != "eu-west" {
			t.Fatalf("conflict = %v", err)
		}
	}
	settled := append(withZone, Layer{Owner: OwnerApplication, Environment: "prod", Zone: "eu-west", Value: 35.0})
	if err := CheckLayers(settled); err != nil {
		t.Fatalf("a settling layer was not enough: %v", err)
	}
	if v, _, _ := Effective(settled, Placement{Environment: "prod", Zone: "eu-west"}); v != 35.0 {
		t.Fatalf("prod/eu-west = %v", v)
	}
	if v, _, _ := Effective(settled, Placement{Environment: "staging", Zone: "eu-west"}); v != 30.0 {
		t.Fatalf("staging/eu-west = %v", v)
	}
	// Agreeing layers are no conflict.
	if err := CheckLayers([]Layer{{Owner: OwnerApplication, Environment: "prod", Value: 1.0}, {Owner: OwnerApplication, Zone: "z", Value: 1.0}}); err != nil {
		t.Fatalf("layers that agree: %v", err)
	}
}

func TestEveryResolutionExplainsItselfInOneRule(t *testing.T) {
	layers := []Layer{{Owner: OwnerRepository, Value: "a"}, {Owner: OwnerApplication, Environment: "prod", Value: "b"}}
	for _, p := range []Placement{{Environment: "prod"}, {Environment: "dev"}, {Environment: "other", Zone: "z"}} {
		ex, err := Resolve(layers, p)
		if err != nil || ex.Rule == "" || strings.Contains(ex.Rule, "\n") {
			t.Fatalf("%v: %q %v", p, ex.Rule, err)
		}
	}
	ex, _ := Resolve(layers, Placement{Environment: "prod"})
	if ex.Winner.Value != "b" || len(ex.Shadowed) != 1 {
		t.Fatalf("explanation = %+v", ex)
	}
	if ex, _ := Resolve(nil, Placement{Environment: "prod"}); ex.Winner != nil {
		t.Fatal("no layer, but a winner")
	}
}

func TestRenderIsStable(t *testing.T) {
	v := Values{"db.pool": 10.0, "greeting": "hello world", "debug": true}
	env, _ := Render(v, FormatEnv)
	if string(env) != "DB_POOL=10\nDEBUG=true\nGREETING=\"hello world\"\n" {
		t.Fatalf("env = %q", env)
	}
	back, err := ParseEnvFile(string(env))
	if err != nil || len(back) != 3 || back[2].Value != "hello world" {
		t.Fatalf("round trip: %v %v", back, err)
	}
	for _, f := range Formats {
		a, err := Render(v, f)
		b, _ := Render(v, f)
		if err != nil || string(a) != string(b) {
			t.Fatalf("%s is not stable", f)
		}
	}
	if _, err := Render(v, "toml"); err == nil {
		t.Fatal("an unknown format was accepted")
	}
}

func TestImportReadsEnvFilesAndConfigMaps(t *testing.T) {
	es, err := ParseEnvFile("# c\nexport LOG_LEVEL=info\nTIMEOUT=30s # inline\nDB_PASSWORD='x y'\nRETRIES=3\nFLAG=true\n")
	if err != nil {
		t.Fatal(err)
	}
	plan := PlanImport(es)
	got := map[string]Proposed{}
	for _, p := range plan {
		got[p.Name] = p
	}
	if got["TIMEOUT"].Type != Duration || got["TIMEOUT"].Value != "30s" || got["RETRIES"].Type != Number || got["FLAG"].Type != Bool || got["LOG_LEVEL"].Type != String {
		t.Fatalf("types: %+v", plan)
	}
	if got["DB_PASSWORD"].Skip == "" || got["DB_PASSWORD"].Value != "" {
		t.Fatalf("a secret-looking entry was carried: %+v", got["DB_PASSWORD"])
	}
	cm, err := ParseConfigMap("apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: x\ndata:\n  a: \"1\"\n  b: two\n")
	if err != nil || len(cm) != 2 || cm[1].Value != "two" {
		t.Fatalf("configmap: %v %v", cm, err)
	}
	if _, err := ParseConfigMap("kind: Secret\ndata:\n  a: eA==\n"); err == nil {
		t.Fatal("a Secret was read")
	}
	if _, err := ParseEnvFile("nonsense"); err == nil {
		t.Fatal("a line without = was accepted")
	}
}

func TestDiffAndDrift(t *testing.T) {
	a := Values{"x": 1.0, "y": "a", "gone": true}
	b := Values{"x": 2.0, "y": "a", "new": "n"}
	d := Diff(a, b)
	if len(d) != 3 || d[0].Name != "gone" || d[0].Kind != "removed" || d[1].Kind != "added" || d[2].Kind != "changed" {
		t.Fatalf("diff = %+v", d)
	}
	held := map[string]string{"a": "1", "b": "2", "c": "3"}
	got := FindDrift(held, map[string]string{"a": "1", "b": "9", "z": "!"})
	kinds := ""
	for _, x := range got {
		kinds += x.Name + ":" + x.Kind + " "
	}
	if kinds != "b:changed c:missing z:extra " {
		t.Fatalf("drift = %s", kinds)
	}
	if Hash(held) != Hash(map[string]string{"c": "3", "b": "2", "a": "1"}) || Hash(held) == Hash(map[string]string{"a": "1"}) {
		t.Fatal("hash")
	}
}
