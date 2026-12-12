package testlib

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/cleanup"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/walldb"
)

// The run-time backstop of the classification. The migration check proves what the declarations and the queries say; this looks at what
// the tests left in the database, as the superuser, which sees every row: a column named *_sealed or *_wrapped must hold, in every
// row, bytes that are an envelope (or a wrapped key), and the text a test put in as plaintext must be in no other column. It cannot find
// what a test did not write, and it finds nothing about a value that is derived from the marker, but it catches the code that wrote
// plaintext where the declaration says an envelope, which no static check sees.

// scanLimit bounds the scan of one test's database. It is far above what the scan takes (one aggregate a table with no marker), so
// that a loaded machine does not reach it; it still ends a scan that hangs.
const scanLimit = 15 * time.Minute

// MinMarker is the shortest marker the scan accepts: a shorter one is found in ordinary text and proves nothing.
const MinMarker = 8

// Backstop is the scan of one test database. It is made by Guard, or by NewBackstop to be run by hand.
type Backstop struct {
	t       testing.TB
	handle  walldb.DBTX
	markers []string
}

// Guard scans the database at appURL when the test and its sub-tests have ended, and fails the test with what it found. Call it after
// the database is made, so that the scan runs before the database is dropped. Each marker is text the test wrote as a secret or
// personal value (a password, an address): none may appear in any column that is not sealed, and a marker shorter than MinMarker
// fails the test at once.
func Guard(t testing.TB, appURL string, markers ...string) {
	t.Helper()
	b := NewBackstop(t, appURL, markers...)
	t.Cleanup(func() {
		ctx, cancel := cleanup.ContextFor(scanLimit)
		defer cancel()
		for _, f := range b.Scan(ctx) {
			t.Errorf("backstop: %s", f)
		}
	})
}

// NewBackstop is a scan of the database at appURL for the markers.
func NewBackstop(t testing.TB, appURL string, markers ...string) *Backstop {
	t.Helper()
	for _, m := range markers {
		if len(m) < MinMarker {
			t.Fatalf("backstop: the marker %q is shorter than %d bytes, which is found in ordinary text and proves nothing", m, MinMarker)
		}
	}
	return &Backstop{t: t, handle: administratorHandle(t, appURL), markers: markers}
}

type columnRow struct {
	Schema string `json:"schema"`
	Table  string `json:"table"`
	Column string `json:"column"`
	Type   string `json:"type"`
	// Comment is the classification the migrations declared for the column.
	Comment string `json:"comment"`
}

// declaredKind says how the declaration protects the column: "sealed" or "wrapped", or "" when it says neither.
func (c columnRow) declaredKind() string {
	for _, kind := range []string{"sealed", "wrapped"} {
		if strings.Contains(c.Comment, "enc="+kind) {
			return kind
		}
	}
	return ""
}

// Scan reads every table and returns what is wrong: one line for each cell that breaks the rules, naming the table, the column and the
// row's place, never the value; with no marker, one line for each protected column whose shape is broken in some rows, with how many.
func (b *Backstop) Scan(ctx context.Context) []string {
	b.t.Helper()
	columns, err := b.columns(ctx)
	if err != nil {
		b.t.Fatalf("backstop: read the catalogue: %v", err)
	}
	byTable := map[string][]columnRow{}
	var order []string
	for _, c := range columns {
		table := c.Schema + "." + c.Table
		if byTable[table] == nil {
			order = append(order, table)
		}
		byTable[table] = append(byTable[table], c)
	}
	var out []string
	for _, table := range order {
		declared := map[string]string{}
		types := map[string]string{}
		for _, c := range byTable[table] {
			if kind := c.declaredKind(); kind != "" {
				declared[c.Column] = kind
			}
			if sealed, wrapped := isProtected(c.Column); sealed || wrapped {
				declared[c.Column] = map[bool]string{true: "sealed", false: "wrapped"}[sealed]
			}
			types[c.Column] = c.Type
		}
		first := byTable[table][0]
		switch {
		case len(b.markers) == 0 && len(declared) == 0:
			// With no marker only the shape of protected columns is judged: a table without one is not read.
		case len(b.markers) == 0:
			faults, ferr := b.shapeFaults(ctx, first.Schema, first.Table, declared, types)
			if ferr != nil {
				b.t.Fatalf("backstop: judge %s: %v", table, ferr)
			}
			out = append(out, faults...)
		default:
			err := b.eachPage(ctx, first.Schema, first.Table, func(rows []map[string]any) {
				out = append(out, b.judge(table, rows, declared)...)
			})
			if err != nil {
				b.t.Fatalf("backstop: read %s: %v", table, err)
			}
		}
	}
	return out
}

func (b *Backstop) columns(ctx context.Context) ([]columnRow, error) {
	doc, err := walldb.New(b.handle).ProtectedTables(ctx)
	if err != nil {
		return nil, err
	}
	text, err := xmlField(doc, "columns")
	if err != nil {
		return nil, err
	}
	var out []columnRow
	return out, json.Unmarshal([]byte(text), &out)
}

// shapeFaults counts, in the database and in one statement, the rows of a table whose protected columns do not have the shape their
// declaration says, and says which columns and how many rows.
func (b *Backstop) shapeFaults(ctx context.Context, schema, table string, declared, types map[string]string) ([]string, error) {
	// An empty list, never a NULL one: the numbering of the counts adds the lengths of the lists before.
	byKind := map[string][]string{"sealed": {}, "wrapped": {}, "other": {}}
	for _, c := range slices.Sorted(maps.Keys(declared)) {
		kind := declared[c]
		if types[c] != "bytea" {
			kind = "other"
		}
		byKind[kind] = append(byKind[kind], c)
	}
	doc, err := walldb.New(b.handle).ShapeFaults(ctx, walldb.ShapeFaultsParams{SchemaName: schema, TableName: table,
		SealedColumns: byKind["sealed"], WrappedColumns: byKind["wrapped"], OtherColumns: byKind["other"]})
	if err != nil {
		return nil, err
	}
	var out []string
	field := 0
	for _, kind := range []struct{ name, what string }{
		{"sealed", "is a sealed column that holds bytes which are not an envelope"},
		{"wrapped", "is a wrapped column that holds no bytes"},
		{"other", "is a protected column that is not bytes"},
	} {
		for _, c := range byKind[kind.name] {
			field++
			text, err := xmlField(doc, "f"+strconv.Itoa(field))
			if err != nil {
				return nil, err
			}
			n, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				out = append(out, fmt.Sprintf("%s.%s.%s %s in %d rows", schema, table, c, kind.what, n))
			}
		}
	}
	return out, nil
}

// eachPage reads every column of a table a range of blocks at a time, for the markers.
func (b *Backstop) eachPage(ctx context.Context, schema, table string, each func([]map[string]any)) error {
	q := walldb.New(b.handle)
	doc, err := q.RelationBlocks(ctx, walldb.RelationBlocksParams{SchemaName: schema, TableName: table})
	if err != nil {
		return err
	}
	text, err := xmlField(doc, "blocks")
	if err != nil {
		return err
	}
	blocks, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return err
	}
	for from := int64(0); from <= blocks; from += scanBlocks {
		doc, err = q.DumpPage(ctx, walldb.DumpPageParams{SchemaName: schema, TableName: table, FromBlock: from, ToBlock: from + scanBlocks})
		if err != nil {
			return err
		}
		if text, err = xmlField(doc, "dump"); err != nil {
			return err
		}
		var page []map[string]any
		if err = json.Unmarshal([]byte(text), &page); err != nil {
			return err
		}
		each(page)
	}
	return nil
}

// scanBlocks is how many blocks of a table the scan reads at once.
const scanBlocks = 2000

func xmlField(doc, name string) (string, error) {
	var row struct {
		Fields []struct {
			XMLName xml.Name
			Text    string `xml:",chardata"`
		} `xml:",any"`
	}
	if err := xml.Unmarshal([]byte(doc), &row); err != nil {
		return "", err
	}
	for _, f := range row.Fields {
		if f.XMLName.Local == name {
			return f.Text, nil
		}
	}
	return "", fmt.Errorf("no field %s in the document", name)
}

func isProtected(column string) (sealed, wrapped bool) {
	return strings.HasSuffix(column, "_sealed"), strings.HasSuffix(column, "_wrapped")
}

// judge reads the rows of one table. A value of a protected column must be NULL or an envelope; any other value must not hold a marker,
// as text or as the hex of its bytes.
func (b *Backstop) judge(table string, rows []map[string]any, declared map[string]string) []string {
	var out []string
	for i, row := range rows {
		for column, value := range row {
			where := fmt.Sprintf("%s.%s (row %d)", table, column, i+1)
			sealed, wrapped := declared[column] == "sealed", declared[column] == "wrapped"
			switch {
			case sealed || wrapped:
				if value == nil {
					continue
				}
				raw, ok := bytesOf(value)
				if !ok {
					out = append(out, where+" is not bytes")
				} else if sealed && !isEnvelope(raw) {
					out = append(out, where+" is a sealed column that holds bytes which are not an envelope")
				} else if wrapped && len(raw) == 0 {
					out = append(out, where+" is a wrapped column that holds no bytes")
				}
			default:
				text := fmt.Sprint(value)
				if raw, ok := bytesOf(value); ok {
					text += "\x00" + string(raw)
				}
				if b.holdsMarker(text) {
					out = append(out, where+" holds a test marker in the clear: a column that is not sealed holds a protected value")
				}
			}
		}
	}
	return out
}

func (b *Backstop) holdsMarker(text string) bool {
	for _, m := range b.markers {
		if strings.Contains(text, m) {
			return true
		}
	}
	return false
}

// bytesOf decodes the text form of a bytea value, `\x` and hex, which is how the database writes bytes into JSON.
func bytesOf(v any) ([]byte, bool) {
	s, ok := v.(string)
	if !ok || !strings.HasPrefix(s, `\x`) {
		return nil, false
	}
	raw, err := hex.DecodeString(s[2:])
	return raw, err == nil
}

// The shape of an envelope as the database check holds it: the version byte and the shortest length. They are written here and not
// taken from kernel/crypt, which the tests of the tenancy part could not then use this package beside (an import cycle); a test in
// kernel/crypt pins that they agree.
const (
	envelopeVersion = 1
	envelopeMin     = 62
)

func isEnvelope(raw []byte) bool {
	return len(raw) >= envelopeMin && raw[0] == envelopeVersion
}

// ScanText fails the test when the text (a captured log, the body of a response) holds a marker, without saying where the marker is
// beyond its position, so the failure does not repeat the value.
func ScanText(t testing.TB, what, text string, markers ...string) {
	t.Helper()
	for _, m := range markers {
		if len(m) < MinMarker {
			t.Fatalf("backstop: the marker %q is shorter than %d bytes, which is found in ordinary text and proves nothing", m, MinMarker)
		}
		if i := strings.Index(text, m); i >= 0 {
			t.Errorf("backstop: %s holds a test marker in the clear at byte %d", what, i)
		}
	}
}
