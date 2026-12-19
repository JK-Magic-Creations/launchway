package faces

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// maxColumns is the most columns a table has unless --columns says which.
const maxColumns = 6

// maxCell is the longest text a cell holds before it is cut.
const maxCell = 60

// columns is what the schema of an answer says about its table.
type columns struct {
	// list says the answer is a page: an object whose "items" are the rows.
	list bool
	// names are the default columns; all are every scalar property of a row.
	names, all []string
}

// columnsOf reads the success answer's schema: the rows are the items of a page, or the answer itself. The default columns are the
// required scalar properties of a row in the order the schema lists them as required, at most six; when it requires none, the first six
// scalar properties by name. (The contract is served as a JSON object whose keys have no order, so the order of the "required" list is
// the schema's order that survives.)
func columnsOf(doc *contract.Document, op contract.Operation) columns {
	r, ok := op.Responses[op.Success()]
	if !ok || r.Schema == nil {
		return columns{}
	}
	row := resolve(doc, r.Schema)
	var c columns
	if items, isPage := pageItems(doc, row); isPage {
		c.list, row = true, items
	}
	props, _ := row["properties"].(map[string]any)
	required := stringList(row["required"])
	for name, v := range props {
		if p, isMap := v.(map[string]any); isMap && scalarType(resolve(doc, p)) != "" {
			c.all = append(c.all, name)
		}
	}
	sort.Strings(c.all)
	for _, name := range required {
		if slices.Contains(c.all, name) && len(c.names) < maxColumns {
			c.names = append(c.names, name)
		}
	}
	if len(c.names) == 0 {
		c.names = slices.Clone(c.all[:min(maxColumns, len(c.all))])
	}
	return c
}

// pageItems returns the schema of the rows when the schema is a page: an object with an array "items".
func pageItems(doc *contract.Document, s map[string]any) (map[string]any, bool) {
	props, _ := s["properties"].(map[string]any)
	items, _ := props["items"].(map[string]any)
	items = resolve(doc, items)
	if items == nil || items["type"] != "array" {
		return nil, false
	}
	row, ok := items["items"].(map[string]any)
	if !ok {
		return nil, false
	}
	return resolve(doc, row), true
}

// Columns returns the default columns of the command's table.
func (c Command) Columns() []string { return slices.Clone(c.cols.names) }

// ErrColumn means --columns names a property the answer's rows do not have.
var ErrColumn = errors.New("faces: no such column")

// Table writes the answer of the command as a table. A page is one row per item, with the columns the schema gives (or chosen); any
// other object is two columns, the field and its value. It returns the cursor of the next page, "" when there is none.
func (c Command) Table(body []byte, chosen []string) (text, next string, err error) {
	var v any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err = dec.Decode(&v); err != nil {
		return "", "", fmt.Errorf("faces: the answer is not JSON: %w", err)
	}
	cols := c.cols.names
	if len(chosen) > 0 {
		for _, name := range chosen {
			if len(c.cols.all) > 0 && !slices.Contains(c.cols.all, name) {
				return "", "", fmt.Errorf("%w: %s", ErrColumn, name)
			}
		}
		cols = chosen
	}
	switch t := v.(type) {
	case map[string]any:
		if rows, ok := t["items"].([]any); ok && c.cols.list {
			next, _ = t["next_cursor"].(string)
			return grid(cols, rows), next, nil
		}
		return fields(t, chosen), "", nil
	case []any:
		return grid(cols, t), "", nil
	}
	return cell(v) + "\n", "", nil
}

// grid writes rows under the header of cols.
func grid(cols []string, rows []any) string {
	if len(cols) == 0 && len(rows) > 0 {
		cols = keysOf(rows[0])
	}
	table := [][]string{upper(cols)}
	for _, r := range rows {
		obj, _ := r.(map[string]any)
		line := make([]string, len(cols))
		for i, name := range cols {
			line[i] = cell(obj[name])
		}
		table = append(table, line)
	}
	return align(table)
}

func upper(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = strings.ToUpper(strings.ReplaceAll(n, "_", " "))
	}
	return out
}

func keysOf(row any) []string {
	obj, _ := row.(map[string]any)
	var out []string
	for k, v := range obj {
		switch v.(type) {
		case map[string]any, []any:
		default:
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out[:min(maxColumns, len(out))]
}

// fields writes one object as two columns, field and value: the chosen fields, or every field by name.
func fields(obj map[string]any, chosen []string) string {
	names := chosen
	if len(names) == 0 {
		for k := range obj {
			names = append(names, k)
		}
		sort.Strings(names)
	}
	table := [][]string{{"FIELD", "VALUE"}}
	for _, n := range names {
		table = append(table, []string{n, cell(obj[n])})
	}
	return align(table)
}

// cell is the text of one value: a scalar as it is, a missing value or null as a dash, an object or a list as compact JSON; cut when long.
func cell(v any) string {
	var s string
	switch t := v.(type) {
	case nil:
		return "-"
	case string:
		s = t
	case json.Number:
		s = t.String()
	case bool:
		s = strconv.FormatBool(t)
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return "-"
		}
		s = string(b)
	}
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	if utf8.RuneCountInString(s) > maxCell {
		return string([]rune(s)[:maxCell-1]) + "…"
	}
	return s
}

// align pads the columns of a table with two spaces between them, and ends each line without trailing space.
func align(table [][]string) string {
	if len(table) == 0 {
		return ""
	}
	width := make([]int, len(table[0]))
	for _, line := range table {
		for i, c := range line {
			width[i] = max(width[i], utf8.RuneCountInString(c))
		}
	}
	var b strings.Builder
	for _, line := range table {
		for i, c := range line {
			b.WriteString(c)
			if i < len(line)-1 {
				b.WriteString(strings.Repeat(" ", width[i]-utf8.RuneCountInString(c)+2))
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// YAML writes a JSON answer as YAML.
func YAML(body []byte) ([]byte, error) {
	var v any
	if err := yaml.Unmarshal(body, &v); err != nil {
		return nil, fmt.Errorf("faces: the answer is not JSON: %w", err)
	}
	return yaml.Marshal(v)
}
