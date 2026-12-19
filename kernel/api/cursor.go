package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// CursorTTL is how long a cursor can be used after it was made.
const CursorTTL = 24 * time.Hour

// minCursorKey is the shortest key a CursorCodec takes.
const minCursorKey = 32

// ErrCursor means a cursor was changed, belongs to another list, sort, filter or Organization, or has expired.
var ErrCursor = errors.New("api: the cursor is not valid")

// CursorScope is what a cursor is bound to: it is refused anywhere else, so a cursor of one list cannot be replayed on another
// list of the same operation (another path), under a different sort or filter, or in another Organization. Path is every path
// parameter of the route, so the steps of one Flight cannot be paged with the cursor of another.
type CursorScope struct {
	Operation, Organization, Path, Sort, Filter string
}

// CursorCodec makes and checks the opaque cursors of lists. A cursor holds the position after the last row of a page (the
// values of the sort keys, ending in the id), the time it was made and a signature (HMAC-SHA256) over those and over its
// scope, so it cannot be forged, edited, moved to another list, or used after CursorTTL. The first key signs; every key
// verifies, so a key can be rotated without breaking the pages being read.
type CursorCodec struct {
	keys [][]byte
	clk  clock.Clock
}

// NewCursorCodec makes a codec from at least one key of at least 32 bytes.
func NewCursorCodec(clk clock.Clock, keys ...[]byte) (*CursorCodec, error) {
	if len(keys) == 0 {
		return nil, errors.New("api: a cursor codec needs a key")
	}
	for _, k := range keys {
		if len(k) < minCursorKey {
			return nil, fmt.Errorf("api: a cursor key needs at least %d bytes", minCursorKey)
		}
	}
	return &CursorCodec{keys: keys, clk: clk}, nil
}

type cursorBody struct {
	Position []string `json:"p"`
	Issued   int64    `json:"t"`
}

func mac(key []byte, scope CursorScope, payload []byte) []byte {
	m := hmac.New(sha256.New, key)
	for _, part := range []string{"launchway-cursor-v2", scope.Operation, scope.Organization, scope.Path, scope.Sort, scope.Filter} {
		m.Write([]byte(part))
		m.Write([]byte{0})
	}
	m.Write(payload)
	return m.Sum(nil)
}

// Encode makes the cursor for the position after a page.
func (c *CursorCodec) Encode(scope CursorScope, position []string) (string, error) {
	payload, err := json.Marshal(cursorBody{Position: position, Issued: c.clk.Now().Unix()})
	if err != nil {
		return "", fmt.Errorf("api: cursor: %w", err)
	}
	sig := mac(c.keys[0], scope, payload)
	return base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// Decode checks a cursor against its scope and returns the position it holds, or an error that wraps ErrCursor.
func (c *CursorCodec) Decode(scope CursorScope, token string) ([]string, error) {
	encPayload, encSig, ok := strings.Cut(token, ".")
	if !ok {
		return nil, ErrCursor
	}
	payload, errP := base64.RawURLEncoding.DecodeString(encPayload)
	sig, errS := base64.RawURLEncoding.DecodeString(encSig)
	if errP != nil || errS != nil {
		return nil, ErrCursor
	}
	signed := false
	for _, k := range c.keys {
		signed = signed || hmac.Equal(sig, mac(k, scope, payload))
	}
	if !signed {
		return nil, ErrCursor
	}
	var body cursorBody
	if err := decodeStrict(payload, &body); err != nil || len(body.Position) == 0 {
		return nil, ErrCursor
	}
	age := c.clk.Now().Sub(time.Unix(body.Issued, 0))
	if age < -time.Minute || age > CursorTTL {
		return nil, fmt.Errorf("%w: expired", ErrCursor)
	}
	return body.Position, nil
}

// PageRequest is what a list handler needs of the request: the size of the page, the sort, and the position after which to
// read. Use Fetch for the LIMIT of the query and Paginate to cut the rows and make the next cursor.
type PageRequest struct {
	// Limit is the number of items the page holds, within the contract's bounds.
	Limit int
	// Sort is one of the sorts the operation declares.
	Sort string
	// After is the position after the last row of the previous page: the values of the sort keys and then the id, as text.
	// It is nil for the first page.
	After []string

	scope CursorScope
	codec *CursorCodec
}

// Fetch is the number of rows to ask the query for: one more than the page holds, so the page can tell whether there is
// another after it without a count.
func (p PageRequest) Fetch() int32 { return clampInt32(p.Limit + 1) }

// clampInt32 converts a count that the contract bounds far below the limit; a larger one is held at the limit.
func clampInt32(n int) int32 {
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	if n < 0 {
		return 0
	}
	return int32(n)
}

// Page reads the list parameters of the request: limit, sort and cursor, as the operation's x-launchway-list declares them.
// An invalid or foreign cursor is answered as invalid_cursor. The cursor is bound to the operation, the Organization, the
// sort and every other query parameter (the filters), so changing any of them starts again from the first page.
func (c *Call) Page() (PageRequest, error) {
	spec := c.op.List
	if spec == nil {
		return PageRequest{}, internal()
	}
	limit, ok := c.QueryInt("limit")
	if !ok {
		limit = spec.DefaultLimit
	}
	sortName, ok := c.Query("sort")
	if !ok {
		sortName = spec.DefaultSort
	}
	p := PageRequest{Limit: limit, Sort: sortName, codec: c.codec}
	p.scope = CursorScope{Operation: c.op.ID, Organization: c.org, Path: pathOf(c.values), Sort: sortName, Filter: c.filter}
	token, has := c.Query("cursor")
	if !has {
		return p, nil
	}
	pos, err := p.codec.Decode(p.scope, token)
	if err != nil {
		return PageRequest{}, NewError("invalid_cursor", "The cursor is not valid for this list. Start again from the first page.").WithCause(err)
	}
	p.After = pos
	return p, nil
}

// Paginate cuts the rows a query returned (asked with Fetch) to the page, and returns the cursor of the next page, nil when
// this is the last. position returns the values that order a row: the sort keys and then the id, as text, in the order of the
// query's ORDER BY.
func Paginate[T any](p PageRequest, rows []T, position func(T) []string) ([]T, *string, error) {
	if len(rows) <= p.Limit {
		return rows, nil, nil
	}
	page := rows[:p.Limit]
	token, err := p.codec.Encode(p.scope, position(page[len(page)-1]))
	if err != nil {
		return nil, nil, internal().WithCause(err)
	}
	return page, &token, nil
}

// Next makes the cursor of the next page from the position after the last row the page read, for a list whose page may end before
// it is full (one that bounds how many rows a page looks at, not only how many it holds). Paginate does this for the usual list.
func (p PageRequest) Next(position []string) (*string, error) {
	token, err := p.codec.Encode(p.scope, position)
	if err != nil {
		return nil, internal().WithCause(err)
	}
	return &token, nil
}

// filterOf is the text a cursor binds the filters to: every query parameter except the paging ones, sorted, each name and value escaped so that no two sets of values make the same text.
func filterOf(query map[string]string) string {
	var parts []string
	for k, v := range query {
		if k == "limit" || k == "cursor" || k == "sort" {
			continue
		}
		parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
	}
	sort.Strings(parts)
	return strings.Join(parts, "&")
}

// pathOf is the text a cursor binds the path parameters to: every path parameter of the route, sorted by name, each name and value escaped so that no two sets of values make the same text. It costs one pass over
// the few parameters of the route and reads nothing else.
func pathOf(values map[string]string) string {
	var parts []string
	for k, v := range values {
		if name, ok := strings.CutPrefix(k, "path:"); ok {
			parts = append(parts, url.QueryEscape(name)+"="+url.QueryEscape(v))
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, "&")
}
