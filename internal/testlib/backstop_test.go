package testlib

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
)

const marker = "marker-ada-lovelace-1815"

// scanner makes a database with one table that has a sealed column and a clear column, and hands out the scan of it.
func scanner(t *testing.T) (*Backstop, func(stmt string, args ...any)) {
	t.Helper()
	url := DatabaseURL(t, fixture.Source())
	owner := OwnerHandle(t, url)
	exec := func(stmt string, args ...any) {
		t.Helper()
		if _, err := owner.Exec(t.Context(), stmt, args...); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	exec(`CREATE TABLE public.scan_probe (id int PRIMARY KEY, w_sealed bytea, note text, k_wrapped bytea)`)
	return NewBackstop(t, url, marker), exec
}

// A sealed column that holds an envelope passes; bytes that are not an envelope, a marker in a clear column, in text or as bytes, fail.
func TestTheBackstopFindsPlaintextWhereTheDeclarationSaysEnvelope(t *testing.T) {
	b, exec := scanner(t)
	envelope := make([]byte, crypt.MinSealedBytes)
	envelope[0], envelope[1] = crypt.FormatVersion, 1
	exec(`INSERT INTO public.scan_probe VALUES (1, $1, 'ordinary', $2)`, envelope, []byte{1, 2, 3})
	if got := b.Scan(t.Context()); len(got) != 0 {
		t.Fatalf("a clean database was refused: %v", got)
	}
	exec(`INSERT INTO public.scan_probe VALUES (2, $1, NULL, NULL)`, []byte(marker))
	exec(`INSERT INTO public.scan_probe VALUES (3, NULL, $1, NULL)`, "see "+marker+" here")
	exec(`INSERT INTO public.scan_probe VALUES (4, NULL, NULL, $1)`, []byte{})
	got := strings.Join(b.Scan(t.Context()), "\n")
	for _, want := range []string{"scan_probe.w_sealed (row 2) is a sealed column that holds bytes which are not an envelope", "scan_probe.note (row 3) holds a test marker", "scan_probe.k_wrapped (row 4) is a wrapped column that holds no bytes"} {
		if !strings.Contains(got, want) {
			t.Errorf("the scan does not say %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, marker) {
		t.Errorf("the report repeats the marker:\n%s", got)
	}
}

// A marker as the bytes of a clear bytea column is found too, and a marker that is too short is refused.
func TestTheBackstopLooksInsideClearBytesAndRefusesAShortMarker(t *testing.T) {
	url := DatabaseURL(t, fixture.Source())
	owner := OwnerHandle(t, url)
	if _, err := owner.Exec(t.Context(), `CREATE TABLE public.scan_bytes (id int PRIMARY KEY, blob bytea)`); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(t.Context(), `INSERT INTO public.scan_bytes VALUES (1, $1)`, []byte("xx "+marker)); err != nil {
		t.Fatal(err)
	}
	if got := NewBackstop(t, url, marker).Scan(t.Context()); len(got) != 1 || !strings.Contains(got[0], "scan_bytes.blob") {
		t.Fatalf("the marker in bytes was not found: %v", got)
	}
}

// collector is a test that records what is reported to it instead of failing.
type collector struct {
	testing.TB
	errors []string
	fatal  bool
}

func (r *collector) Helper() {}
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
