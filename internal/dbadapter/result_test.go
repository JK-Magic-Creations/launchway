package dbadapter

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func sampleResult() Result {
	return Result{
		Format:         Format,
		Verb:           VerbApply,
		OK:             true,
		RevisionBefore: []string{"a1b2c3"},
		RevisionAfter:  []string{"d4e5f6"},
		Target:         "heads",
		Changes: []Change{{
			ID: "d4e5f6", Parents: []string{"a1b2c3"}, File: "versions/d4e5f6_add_orders.py",
			Checksum: strings.Repeat("ab", 32), DurationMS: 120, Transactional: true,
		}},
		SQLFile:        "db-preview.sql",
		SQLSHA256:      strings.Repeat("cd", 32),
		EngineMessages: []string{"Running upgrade a1b2c3 -> d4e5f6, add orders"},
	}
}

func TestGoldenRoundTrip(t *testing.T) {
	r := sampleResult()
	b, err := Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "result_apply.golden.json")
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(golden, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != string(want) {
		t.Fatalf("result differs from the golden file:\n%s", b)
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "db-result.json")
	if err := WriteResult(p, r); err != nil {
		t.Fatal(err)
	}
	got, err := ReadResult(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, r) {
		t.Fatalf("round trip changed the result:\n got %+v\nwant %+v", got, r)
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Fatalf("a temporary file was left behind: %v", ents)
	}
}

func TestEmptyListsAreArrays(t *testing.T) {
	b, err := Marshal(Result{Format: Format, Verb: VerbCurrent, OK: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{`"revision_before": []`, `"revision_after": []`, `"changes": []`, `"engine_messages": []`} {
		if !strings.Contains(string(b), f) {
			t.Errorf("missing %s in %s", f, b)
		}
	}
}

func TestReaderRefusals(t *testing.T) {
	good := `{"format":"launchway-db/1","verb":"apply","ok":true,"revision_before":[],"revision_after":[],"changes":[],"engine_messages":[]}`
	if _, err := ParseResult([]byte(good)); err != nil {
		t.Fatalf("the base document must be accepted: %v", err)
	}
	failed := `{"format":"launchway-db/1","verb":"apply","ok":false,"revision_before":[],"revision_after":[],"changes":[],"engine_messages":[],"error":{"kind":%q,"message":"x"}}`
	manyChanges := `{"id":"x","parents":[],"checksum":"","file":"","duration_ms":0,"transactional":true},`
	cases := map[string]string{
		"unknown error kind": strings.Replace(failed, "%q", `"exploded"`, 1),
		"missing format":     strings.Replace(good, `"format":"launchway-db/1",`, "", 1),
		"wrong format":       strings.Replace(good, "launchway-db/1", "launchway-db/2", 1),
		"unknown verb":       strings.Replace(good, `"apply"`, `"drop"`, 1),
		"unknown field":      strings.Replace(good, `"ok":true`, `"ok":true,"extra":1`, 1),
		"trailing data":      good + `{}`,
		"not ok, no error":   strings.Replace(good, `"ok":true`, `"ok":false`, 1),
		"ok with error":      strings.Replace(good, `"engine_messages":[]`, `"engine_messages":[],"error":{"kind":"failed","message":"x"}`, 1),
		"bad checksum":       strings.Replace(good, `"changes":[]`, `"changes":[{"id":"x","parents":[],"checksum":"nothex","file":"f","duration_ms":0,"transactional":true}]`, 1),
		"too many changes":   strings.Replace(good, `"changes":[]`, `"changes":[`+strings.Repeat(manyChanges, MaxChanges+1)+`{"id":"y"}]`, 1),
		"oversize":           strings.Replace(good, `"engine_messages":[]`, `"engine_messages":["`+strings.Repeat("x", MaxResultBytes)+`"]`, 1),
		"too many messages":  strings.Replace(good, `"engine_messages":[]`, `"engine_messages":[`+strings.Repeat(`"m",`, MaxEngineMessages)+`"m"]`, 1),
	}
	for name, doc := range cases {
		if _, err := ParseResult([]byte(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestReadResultRefusesOversizeFileAndNonRegular(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "big.json")
	if err := os.WriteFile(big, []byte(strings.Repeat(" ", MaxResultBytes+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadResult(big); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("oversize file: %v", err)
	}
	if _, err := ReadResult(dir); err == nil {
		t.Fatal("a directory was read")
	}
}

func TestWriterRefusesInvalidAndOversize(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "r.json")
	bad := sampleResult()
	bad.Format = ""
	if err := WriteResult(p, bad); err == nil {
		t.Error("wrote a result without a format")
	}
	bad = sampleResult()
	bad.Changes = make([]Change, MaxChanges+1)
	for i := range bad.Changes {
		bad.Changes[i].ID = "x"
	}
	if err := WriteResult(p, bad); err == nil {
		t.Error("wrote too many changes")
	}
	if _, err := os.Stat(p); err == nil {
		t.Error("an invalid result left a file")
	}
	// Valid on every count, but larger than the file limit.
	big := sampleResult()
	big.Changes = nil
	for i := 0; i < MaxChanges; i++ {
		big.Changes = append(big.Changes, Change{ID: strings.Repeat("i", 200), File: strings.Repeat("f", 200)})
	}
	if err := WriteResult(p, big); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Errorf("oversize result: %v", err)
	}
}

func TestWriteResultReplacesAtomically(t *testing.T) {
	p := filepath.Join(t.TempDir(), "r.json")
	if err := os.WriteFile(p, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := sampleResult()
	bad.Verb = "nope"
	if err := WriteResult(p, bad); err == nil {
		t.Fatal("invalid result written")
	}
	if b, _ := os.ReadFile(p); string(b) != "old" {
		t.Fatalf("a failed write damaged the old file: %q", b)
	}
}

func TestSQLFileLimitAndChecksum(t *testing.T) {
	p := filepath.Join(t.TempDir(), "p.sql")
	sum, err := WriteSQL(p, []byte("select 1;\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !isSHA256(sum) {
		t.Fatalf("not a sha256: %q", sum)
	}
	if err := VerifySQL(p, sum); err != nil {
		t.Fatal(err)
	}
	if err := VerifySQL(p, strings.Repeat("0", 64)); err == nil {
		t.Fatal("a wrong checksum was accepted")
	}
	if _, err := WriteSQL(filepath.Join(t.TempDir(), "x.sql"), make([]byte, MaxSQLBytes+1)); err == nil {
		t.Fatal("oversize SQL written")
	}
	big := filepath.Join(t.TempDir(), "big.sql")
	if err := os.WriteFile(big, make([]byte, MaxSQLBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifySQL(big, sum); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("oversize SQL verified: %v", err)
	}
}
