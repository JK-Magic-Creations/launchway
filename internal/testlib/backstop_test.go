package testlib

import (
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/organizationsfix"
)

const marker = "marker-ada-lovelace-1815"

// rowOf is a row as the database writes it into JSON, with bytes in their text form.
func rowOf(pairs ...any) map[string]any {
	row := map[string]any{}
	for i := 0; i+1 < len(pairs); i += 2 {
		name := fmt.Sprint(pairs[i])
		if raw, ok := pairs[i+1].([]byte); ok {
			row[name] = `\x` + hex.EncodeToString(raw)
			continue
		}
		row[name] = pairs[i+1]
	}
	return row
}

// A sealed column that holds an envelope passes; bytes that are not an envelope, a marker in a clear column, in text or as bytes, fail.
func TestTheBackstopFindsPlaintextWhereTheDeclarationSaysEnvelope(t *testing.T) {
	b := &Backstop{t: t, markers: []string{marker}}
	declared := map[string]string{"w_sealed": "sealed", "w2_sealed": "sealed", "k_wrapped": "wrapped", "payload": "sealed"}
	envelope := make([]byte, envelopeMin)
	envelope[0], envelope[1] = envelopeVersion, 1
	clean := []map[string]any{rowOf("w_sealed", envelope, "note", "ordinary", "k_wrapped", []byte{1, 2, 3}, "w2_sealed", nil)}
	if got := b.judge("public.scan_probe", clean, declared); len(got) != 0 {
		t.Fatalf("a clean table was refused: %v", got)
	}
	dirty := []map[string]any{
		rowOf("w_sealed", []byte(marker)),
		rowOf("note", "see "+marker+" here"),
		rowOf("k_wrapped", []byte{}),
		rowOf("blob", []byte("xx "+marker)),
		rowOf("w_sealed", "plain text"),
		rowOf("payload", []byte("not an envelope")), // protected by its declaration, not by its name
	}
	got := strings.Join(b.judge("public.scan_probe", dirty, declared), "\n")
	for _, want := range []string{
		"scan_probe.w_sealed (row 1) is a sealed column that holds bytes which are not an envelope",
		"scan_probe.note (row 2) holds a test marker",
		"scan_probe.k_wrapped (row 3) is a wrapped column that holds no bytes",
		"scan_probe.blob (row 4) holds a test marker",
		"scan_probe.w_sealed (row 5) is not bytes",
		"scan_probe.payload (row 6) is a sealed column that holds bytes which are not an envelope",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the scan does not say %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, marker) {
		t.Errorf("the report repeats the marker:\n%s", got)
	}
}

// The scan reads the real catalogue and every table of a migrated database, finds the protected columns of the kernel, and finds nothing wrong
// in a database that no test has written to; a marker that is too short is refused.
func TestTheBackstopReadsARealDatabaseAndRefusesAShortMarker(t *testing.T) {
	url := DatabaseURL(t, fixture.Source())
	b := NewBackstop(t, url, marker)
	columns, err := b.columns(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range columns {
		found = found || (c.Schema == "kernel" && c.Table == "org_keys" && c.Column == "key_wrapped")
	}
	if !found {
		t.Fatalf("the catalogue read does not hold kernel.org_keys.key_wrapped: %d columns", len(columns))
	}
	if got := b.Scan(t.Context()); len(got) != 0 {
		t.Fatalf("an untouched database was refused: %v", got)
	}
	short := &collector{TB: t}
	NewBackstop(short, url, "short")
	if !short.fatal {
		t.Fatal("a marker that is too short was accepted")
	}
}

// With no marker the scan reads only the rows whose shape is wrong: it must still find a wrapped column that holds no bytes, in a
// database a test really wrote, and must find nothing once the database holds only what the store writes.
func TestTheBackstopFindsAnEmptyKeyInARealDatabaseWithNoMarker(t *testing.T) {
	url := DatabaseURL(t, fixture.Source())
	b := NewBackstop(t, url)
	if got := b.Scan(t.Context()); len(got) != 0 {
		t.Fatalf("an untouched database was refused: %v", got)
	}
	err := organizationsfix.New(OwnerHandle(t, url)).PlantEmptyKey(t.Context(), organizationsfix.PlantEmptyKeyParams{OrgID: uuid.NewString(), ID: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(b.Scan(t.Context()), "\n")
	if !strings.Contains(got, "kernel.org_keys.key_wrapped") || !strings.Contains(got, "holds no bytes") {
		t.Errorf("the scan did not find the empty key: %q", got)
	}
}

// collector is a test that records what is reported to it instead of failing.
type collector struct {
	testing.TB
	errors []string
	fatal  bool
}

func (*collector) Helper() {}
func (r *collector) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}
func (r *collector) Fatalf(format string, args ...any) {
	r.fatal = true
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func TestAMarkerIsFoundInLogTextWithoutRepeatingIt(t *testing.T) {
	ScanText(t, "the log", "nothing to see", marker)
	r := &collector{TB: t}
	ScanText(r, "the log", "a line with "+marker+" in it", marker)
	if len(r.errors) != 1 || strings.Contains(r.errors[0], marker) || !strings.Contains(r.errors[0], "at byte 12") {
		t.Fatalf("the finding: %v", r.errors)
	}
	short := &collector{TB: t}
	ScanText(short, "the log", "x", "short")
	if !short.fatal {
		t.Fatal("a marker that is too short was accepted")
	}
}
