package testlib

import (
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/walldb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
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

// Guard scans the database when the test and its sub-tests end, and finds nothing wrong in a database of this build that no test
// has written to.
func TestGuardScansTheDatabaseWhenTheTestEnds(t *testing.T) {
	Guard(t, DatabaseURL(t))
}

// With no marker the scan counts, in the database, the rows whose shape is wrong: of four rows it finds the one whose sealed bytes are
// too short and the one whose first byte is not the version (two rows of the sealed column), and the one whose wrapped bytes are
// empty, and not the right one.
func TestTheBackstopFindsTheMalformedRowsOfARealTableWithNoMarker(t *testing.T) {
	url := DatabaseURL(t, data.Source{Name: "probe", FS: os.DirFS("testdata/sealedprobe")})
	b := NewBackstop(t, url)
	got := strings.Join(b.Scan(t.Context()), "\n")
	for _, want := range []string{"probe.things.body_sealed is a sealed column that holds bytes which are not an envelope in 2 rows", "probe.things.key_wrapped is a wrapped column that holds no bytes in 1 rows"} {
		if !strings.Contains(got, want) {
			t.Errorf("the scan did not find %q in:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "\n") + 1; n != 2 {
		t.Errorf("the scan found %d things, want 2 (the sealed column, the wrapped column):\n%s", n, got)
	}
}

// A partitioned table is judged once, through its parent, whose statement reads every partition: a value of the wrong shape in one
// partition is found and named by the parent, and no partition is judged as a table of its own.
func TestTheBackstopJudgesAPartitionedTableThroughItsParent(t *testing.T) {
	url := DatabaseURL(t, data.Source{Name: "probe", FS: os.DirFS("testdata/sealedparts")})
	b := NewBackstop(t, url)
	counting := &countingHandle{DBTX: b.handle}
	b.handle = counting
	found := b.Scan(t.Context())
	sent := counting.n
	got := strings.Join(found, "\n")
	if want := "probe.parts.body_sealed is a sealed column that holds bytes which are not an envelope in 1 rows"; !strings.Contains(got, want) {
		t.Errorf("the scan did not find %q in:\n%s", want, got)
	}
	if strings.Contains(got, "probe.parts_") {
		t.Errorf("the scan judged a partition as a table of its own:\n%s", got)
	}
	columns, err := b.columns(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	tables := map[string]bool{}
	for _, c := range columns {
		if _, part := partitionOf[c.Schema+"."+c.Table]; part {
			t.Errorf("the catalogue lists the partition %s.%s", c.Schema, c.Table)
		}
		if sealed, wrapped := isProtected(c.Column); c.declaredKind() != "" || sealed || wrapped {
			tables[c.Schema+"."+c.Table] = true
		}
	}
	if !tables["probe.parts"] {
		t.Error("the catalogue does not list the partitioned table")
	}
	if want := 1 + len(tables); sent != want {
		t.Errorf("the scan sent %d statements for %d tables with protected columns, want %d", sent, len(tables), want)
	}
}

// partitionOf names the partitions of the partitioned probe table.
var partitionOf = map[string]string{"probe.parts_2027_01": "probe.parts", "probe.parts_2027_02": "probe.parts", "probe.parts_2027_03": "probe.parts"}

// countingHandle counts the statements sent through it.
type countingHandle struct {
	walldb.DBTX
	n int
}

func (c *countingHandle) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	c.n++
	return c.DBTX.Exec(ctx, sql, args...)
}

func (c *countingHandle) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.n++
	return c.DBTX.Query(ctx, sql, args...)
}

func (c *countingHandle) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	c.n++
	return c.DBTX.QueryRow(ctx, sql, args...)
}

// With no marker the scan judges the shape of every protected column of a table in one statement that counts what is wrong in the
// database: it does not read the table a range of blocks at a time, so its work does not grow with the size of the table in round
// trips or in what crosses the wire, and a table of a million rows is one aggregate.
func TestTheBackstopJudgesEachTableInOneStatementWithNoMarker(t *testing.T) {
	url := DatabaseURL(t, data.Source{Name: "probe", FS: os.DirFS("testdata/sealedprobe")})
	b := NewBackstop(t, url)
	columns, err := b.columns(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	tables := map[string]bool{}
	for _, c := range columns {
		if c.declaredKind() != "" {
			tables[c.Schema+"."+c.Table] = true
		}
	}
	counting := &countingHandle{DBTX: b.handle}
	b.handle = counting
	if got := b.Scan(t.Context()); len(got) == 0 {
		t.Fatal("the scan found nothing in a table that holds malformed rows")
	}
	if want := 1 + len(tables); counting.n != want {
		t.Fatalf("the scan sent %d statements for %d tables with protected columns, want %d: one for the catalogue and one for each table", counting.n, len(tables), want)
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
