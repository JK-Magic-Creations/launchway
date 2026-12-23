// Package trail serves the reads of the records part: an Organization reads its own audit trail, and an operator reads the
// installation's trail. It is a module of the API: the contract is its own (contract.yaml), and every handler is a thin turn of
// the request into a read of kernel/records or of the installation's trail and of the answer back.
//
// What the reads guarantee, and where:
//
//   - The wall. A read of an Organization's trail runs in the read-only transaction the API door opens for the Organization of the
//     route, and every statement names that Organization (kernel/records). The contract names the permission (audit.read, and
//     audit.export to open private fields) and the Authorizer of the server decides; a caller who may not read is told the
//     Organization does not exist, like one that does not.
//   - The record of the reading. Every read of the trail and every opening of private fields is itself an entry of the trail
//     (x-launchway-recorded-read), written before the answer is sent; the catalogue of kinds is not. Every read of the
//     installation's trail is an entry of the installation's trail, written in the transaction of the read.
//   - The window. Thirteen months can be searched (records.SearchableMonths); a range that starts before them is refused as
//     archived, never answered as empty.
package trail

import (
	"context"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

//go:embed contract.yaml
var contractYAML []byte

// EntryTarget is the kind of thing a recorded read of one entry names as what it read.
const EntryTarget = "records.entry"

// ErrConfig means a module that was not given what it serves from.
var ErrConfig = errors.New("trail: the module needs the registry of kinds, the key service and the installation's trail")

// Config is what the module serves from.
type Config struct {
	// Registry is the catalogue of the kinds of the ledger (the one the Recorder was made with, so frozen).
	Registry *entry.Registry
	// Opener opens the sealed private fields of an entry: the key service.
	Opener records.Opener
	// Installation reads the installation's trail: the cell.
	Installation tenancy.InstallationTrail
	// InstallationKinds is the catalogue of the kinds of the installation's trail.
	InstallationKinds []tenancy.TrailKind
	// Searches says which indexes of the trails are valid now (records.SearchWatch.Searches, read again every
	// records.SearchCheckEvery). A read whose index is not valid is refused, never read month by month whole: a search by kind or
	// by request whose index the step after an upgrade has not built is trail_search_not_ready, any other trail_index_unavailable.
	Searches func() records.Searches
}

// Module is the module of the trail: hand it to the server's Config. Its zero value serves the contract only (to print it).
type Module struct{ cfg Config }

// New makes the module from its configuration.
func New(cfg Config) (Module, error) {
	if cfg.Registry == nil || cfg.Opener == nil || cfg.Installation == nil || cfg.Searches == nil {
		return Module{}, ErrConfig
	}
	return Module{cfg: cfg}, nil
}

// Name is the module's name.
func (Module) Name() string { return "trail" }

// Contract is the part of the contract the module owns.
func (Module) Contract() contract.Fragment {
	return contract.Fragment{Name: "trail", Data: contractYAML}
}

// Register binds the handlers to the operations of the contract. A module made without New serves nothing.
func (m Module) Register(r *api.Registry) error {
	if m.cfg.Registry == nil {
		return ErrConfig
	}
	return errors.Join(
		api.HandlePart(r, "listAuditTrail", m.list),
		api.HandlePart(r, "getAuditTrailEntry", m.get),
		api.HandlePart(r, "openAuditTrailEntryPrivate", m.openPrivate),
		api.HandleOrg(r, "listAuditKinds", m.kinds),
		api.Handle(r, "listInstallationTrail", m.listInstallation),
		api.Handle(r, "getInstallationTrailEntry", m.getInstallation),
		api.Handle(r, "listInstallationTrailKinds", m.installationKinds),
	)
}

// EntryPage is a page of the audit trail of an Organization.
type EntryPage struct {
	Items          []Entry   `json:"items"`
	NextCursor     *string   `json:"next_cursor,omitempty"`
	SearchableFrom time.Time `json:"searchable_from"`
	SettledBefore  time.Time `json:"settled_before"`
}

// Entry is one entry of the audit trail, without its private fields.
type Entry struct {
	ID         uuid.UUID `json:"id"`
	Time       time.Time `json:"time"`
	RecordedAt time.Time `json:"recorded_at"`
	Kind       string    `json:"kind"`
	Outcome    string    `json:"outcome"`
	Actor      Actor     `json:"actor"`
	Target     Target    `json:"target"`
	Operation  string    `json:"operation,omitempty"`
	Request    string    `json:"request,omitempty"`
	Facts      []Fact    `json:"facts"`
	HasPrivate bool      `json:"has_private"`
	Sum        string    `json:"sum"`
}

// Actor is who acted, by opaque ids.
type Actor struct {
	Kind       string     `json:"kind"`
	Ref        *uuid.UUID `json:"ref,omitempty"`
	OnBehalfOf *uuid.UUID `json:"on_behalf_of,omitempty"`
	Via        string     `json:"via"`
	Token      *uuid.UUID `json:"token,omitempty"`
	Delegation *uuid.UUID `json:"delegation,omitempty"`
}

// Target is what an entry is about.
type Target struct {
	Kind string    `json:"kind"`
	ID   uuid.UUID `json:"id"`
}

// Fact is one fact of an entry, or one private field.
type Fact struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Private is the private fields of one entry, opened.
type Private struct {
	Entry   uuid.UUID  `json:"entry"`
	Subject *uuid.UUID `json:"subject,omitempty"`
	Fields  []Fact     `json:"fields"`
}

// Kinds is the catalogue of kinds.
type Kinds struct {
	Items []Kind `json:"items"`
}

// Kind is one kind of entry.
type Kind struct {
	Kind    string     `json:"kind"`
	Explain string     `json:"explain"`
	Facts   []FactSpec `json:"facts"`
}

// FactSpec is one fact a kind declares.
type FactSpec struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// InstallationPage is a page of the installation's trail.
type InstallationPage struct {
	Items          []InstallationEntry `json:"items"`
	NextCursor     *string             `json:"next_cursor,omitempty"`
	SearchableFrom time.Time           `json:"searchable_from"`
	SettledBefore  time.Time           `json:"settled_before"`
}

// InstallationEntry is one entry of the installation's trail.
type InstallationEntry struct {
	ID           uuid.UUID         `json:"id"`
	Time         time.Time         `json:"time"`
	RecordedAt   time.Time         `json:"recorded_at"`
	Cell         string            `json:"cell"`
	Kind         string            `json:"kind"`
	Actor        InstallationActor `json:"actor"`
	Organization *uuid.UUID        `json:"organization,omitempty"`
	Facts        []Fact            `json:"facts"`
	Sum          string            `json:"sum"`
}

// InstallationActor is who did the work on the installation.
type InstallationActor struct {
	Kind string     `json:"kind"`
	Ref  *uuid.UUID `json:"ref,omitempty"`
}

func (m Module) list(ctx context.Context, call *api.PartCall, _ api.None) (EntryPage, error) {
	page, err := call.Page()
	if err != nil {
		return EntryPage{}, err
	}
	q, err := m.query(call.Call)
	if err != nil {
		return EntryPage{}, err
	}
	if q.From, q.Until, err = window(call.Call); err != nil {
		return EntryPage{}, err
	}
	if q.After, err = after(page); err != nil {
		return EntryPage{}, err
	}
	q.Limit = limitOf(page.Limit)
	call.SetReadFacts(searched(q))
	read, err := records.Read(ctx, call.Tx, call.Scope, q)
	if err != nil {
		return EntryPage{}, err
	}
	out := EntryPage{Items: make([]Entry, 0, len(read.Rows)), SearchableFrom: records.SearchableFrom(call.Now()), SettledBefore: read.SettledBefore}
	for _, r := range read.Rows {
		e, cerr := entryOf(r)
		if cerr != nil {
			return EntryPage{}, cerr
		}
		out.Items = append(out.Items, e)
	}
	if read.Next != nil {
		out.NextCursor, err = page.Next(positionOf(*read.Next))
	}
	return out, err
}

// trailMonths are the months of a read of the installation's trail, as the tenancy part takes them.
func trailMonths(months []records.Month) []tenancy.TrailMonth {
	out := make([]tenancy.TrailMonth, len(months))
	for i, m := range months {
		out[i] = tenancy.TrailMonth{From: m.From, Until: m.Until, CursorAt: m.Cursor.At, CursorID: m.Cursor.ID}
	}
	return out
}

// positionOf is what a cursor holds of the position a page ends at: the recording time, to the microsecond, and the id.
func positionOf(p records.Position) []string {
	return []string{p.At.UTC().Format(time.RFC3339Nano), p.ID.String()}
}

// searched is what a search asked for, as the facts of the entry that records it: the filter it named, its window and its page
// size. The request is the id the caller named, held by the contract to the characters of an id.
func searched(q records.Query) map[string]any {
	f := map[string]any{"from": q.From, "until": q.Until, "limit": int64(q.Limit)}
	switch {
	case q.Kind != "":
		f["filter_kind"] = string(q.Kind)
	case q.Actor != uuid.Nil:
		f["filter_actor"] = q.Actor
	case q.Target != uuid.Nil:
		f["filter_target"] = q.Target
	case q.Request != "":
		f["filter_request"] = uuid.MustParse(q.Request)
	}
	return f
}

// query reads the filters of a search: at most one of kind, actor, target and request.
func (m Module) query(call *api.Call) (records.Query, error) {
	var q records.Query
	named := 0
	if text, ok := call.Query("kind"); ok {
		named++
		k, declared := records.DeclaredKind(m.cfg.Registry, text)
		if !declared {
			return q, invalid("kind", "names no declared kind of entry")
		}
		q.Kind = k
	}
	for _, f := range []struct {
		name string
		to   *uuid.UUID
	}{{"actor", &q.Actor}, {"target", &q.Target}} {
		if text, ok := call.Query(f.name); ok {
			named++
			id, err := uuid.Parse(text)
			if err != nil || id == uuid.Nil {
				return q, invalid(f.name, "is not an id")
			}
			*f.to = id
		}
	}
	// A request is named by the id the server made for it (or a job's): nothing a caller chose is kept in the read's entry.
	if text, ok := call.Query("request"); ok {
		named++
		id, err := uuid.Parse(text)
		if err != nil || id == uuid.Nil {
			return q, invalid("request", "is not the id of a request")
		}
		if text != id.String() {
			return q, api.NewError("unprocessable", "A request id is written as the server writes it, in lower case.")
		}
		q.Request = id.String()
	}
	if named > 1 {
		return q, invalid("kind", "a search names at most one of kind, actor, target and request")
	}
	return q, m.ready(indexOf(q))
}

// indexOf is the filter a search of an Organization's trail names and the index its read walks.
func indexOf(q records.Query) (string, string) {
	switch {
	case q.Kind != "":
		return "kind", records.KindIndex
	case q.Request != "":
		return "request", records.RequestIndex
	case q.Actor != uuid.Nil:
		return "actor", records.ActorIndex
	case q.Target != uuid.Nil:
		return "target", records.TargetIndex
	}
	return "time", records.TimeIndex
}

// installationIndexOf is the filter a search of the installation's trail names and the index its read walks.
func installationIndexOf(q tenancy.TrailQuery) (string, string) {
	switch {
	case q.Kind != "":
		return "kind", records.InstallationKindIndex
	case q.Organization != uuid.Nil:
		return "organization", records.InstallationOrganizationIndex
	case q.Operator != uuid.Nil:
		return "operator", records.InstallationOperatorIndex
	}
	return "time", records.InstallationTimeIndex
}

// ready refuses a read whose index is not valid now: one the step after an upgrade builds (by kind or by request) is not
// ready yet; any other was dropped or left invalid while the server runs, and the read is refused until it is valid again.
func (m Module) ready(filter, index string) error {
	if m.cfg.Searches().Has(index) {
		return nil
	}
	switch index {
	case records.KindIndex, records.RequestIndex, records.InstallationKindIndex:
		return notReady(filter)
	}
	return api.NewError("trail_index_unavailable", "The index this read walks ("+index+") is not valid now; the read is refused rather than read the months whole. The operator rebuilds the index.")
}

// window reads the time range of a search and holds it to the months that can be searched.
func window(call *api.Call) (time.Time, time.Time, error) {
	var bound [2]time.Time
	for i, name := range []string{"from", "until"} {
		if text, ok := call.Query(name); ok {
			t, err := time.Parse(time.RFC3339Nano, text)
			if err != nil {
				return time.Time{}, time.Time{}, invalid(name, "is not a time")
			}
			bound[i] = t
		}
	}
	from, until, err := records.Window(call.Now(), bound[0], bound[1])
	switch {
	case errors.Is(err, records.ErrArchived):
		return time.Time{}, time.Time{}, archived(call.Now())
	case errors.Is(err, records.ErrBadWindow):
		return time.Time{}, time.Time{}, invalid("until", "the range ends where it starts or before")
	}
	return from, until, err
}

// after is the position after which the page starts: the one the cursor holds, or none on the first page.
func after(page api.PageRequest) (*records.Position, error) {
	if len(page.After) == 0 {
		return nil, nil
	}
	if len(page.After) == 2 {
		at, terr := time.Parse(time.RFC3339Nano, page.After[0])
		id, ierr := uuid.Parse(page.After[1])
		if terr == nil && ierr == nil {
			return &records.Position{At: at.UTC(), ID: id}, nil
		}
	}
	// The cursor's signature held, so this is a cursor this server never made: it is refused like a forged one.
	return nil, api.NewError("invalid_cursor", "The cursor is not valid for this list. Start again from the first page.")
}

func (Module) get(ctx context.Context, call *api.PartCall, _ api.None) (Entry, error) {
	row, err := entryRow(ctx, call)
	if err != nil {
		return Entry{}, err
	}
	call.SetReadTarget(EntryTarget, row.ID)
	return entryOf(row)
}

// entryRow reads the entry the path names, in the months it can be in.
func entryRow(ctx context.Context, call *api.PartCall) (entry.Row, error) {
	id, err := uuid.Parse(call.Path("entry"))
	if err != nil {
		return entry.Row{}, notFound()
	}
	from, until := records.SearchWindow(call.Now())
	row, err := records.Get(ctx, call.Tx, call.Scope, id, from, until)
	if errors.Is(err, records.ErrNoEntry) {
		return entry.Row{}, notFound()
	}
	return row, err
}

func (m Module) openPrivate(ctx context.Context, call *api.PartCall, _ api.None) (Private, error) {
	row, err := entryRow(ctx, call)
	if err != nil {
		return Private{}, err
	}
	opened, err := records.OpenPrivate(ctx, call.Tx, call.Scope, m.cfg.Opener, row)
	switch {
	case errors.Is(err, records.ErrNoPrivate):
		return Private{}, api.NewError("no_private_fields", "The entry has no private fields.")
	case errors.Is(err, records.ErrPrivateErased):
		return Private{}, api.NewError("private_fields_erased", "The private fields of the entry were erased.")
	case errors.Is(err, records.ErrPrivateUnreadable):
		return Private{}, api.NewError("private_fields_unreadable", "The key of the private fields was destroyed: they cannot be read.").WithCause(err)
	case err != nil:
		return Private{}, err
	}
	fields, err := factsOf(opened.Fields)
	clear(opened.Fields)
	if err != nil {
		return Private{}, err
	}
	call.SetReadTarget(EntryTarget, row.ID)
	out := Private{Entry: row.ID, Fields: fields}
	if opened.Subject != uuid.Nil {
		out.Subject = &opened.Subject
	}
	return out, nil
}

func (m Module) kinds(context.Context, *api.OrgCall, api.None) (Kinds, error) {
	specs := m.cfg.Registry.Kinds()
	out := Kinds{Items: make([]Kind, 0, len(specs))}
	for _, s := range specs {
		k := Kind{Kind: string(s.Kind), Explain: s.Explain, Facts: make([]FactSpec, 0, len(s.Fields))}
		for _, f := range s.Fields {
			k.Facts = append(k.Facts, FactSpec{Name: f.Name, Type: string(f.Type)})
		}
		out.Items = append(out.Items, k)
	}
	return out, nil
}

func (m Module) listInstallation(ctx context.Context, call *api.Call, _ api.None) (InstallationPage, error) {
	if err := operatorOnly(call); err != nil {
		return InstallationPage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return InstallationPage{}, err
	}
	q, err := m.installationFilter(call)
	if err != nil {
		return InstallationPage{}, err
	}
	q.Limit = limitOf(page.Limit)
	from, until, err := window(call)
	if err != nil {
		return InstallationPage{}, err
	}
	at, err := after(page)
	if err != nil {
		return InstallationPage{}, err
	}
	q.Months = trailMonths(records.Months(from, until, at))
	read, err := m.cfg.Installation.ReadTrail(ctx, q)
	if err != nil {
		return InstallationPage{}, err
	}
	out := InstallationPage{Items: make([]InstallationEntry, 0, len(read.Entries)), SearchableFrom: records.SearchableFrom(call.Now()), SettledBefore: read.SettledBefore}
	for _, e := range read.Entries {
		ie, cerr := installationEntryOf(e)
		if cerr != nil {
			return InstallationPage{}, cerr
		}
		out.Items = append(out.Items, ie)
	}
	if read.Next != nil {
		out.NextCursor, err = page.Next(positionOf(records.Position{At: read.Next.At, ID: read.Next.ID}))
	}
	return out, err
}

// installationFilter reads the one filter a read of the installation's trail may name: a kind, an Organization or an operator.
func (m Module) installationFilter(call *api.Call) (tenancy.TrailQuery, error) {
	var q tenancy.TrailQuery
	if text, ok := call.Query("kind"); ok {
		if !slices.ContainsFunc(m.cfg.InstallationKinds, func(k tenancy.TrailKind) bool { return k.Kind == text }) {
			return tenancy.TrailQuery{}, invalid("kind", "names no kind of entry of the installation's trail")
		}
		q.Kind = text
	}
	for _, f := range []struct {
		name string
		to   *uuid.UUID
	}{{"organization", &q.Organization}, {"operator", &q.Operator}} {
		if text, ok := call.Query(f.name); ok {
			id, perr := uuid.Parse(text)
			if perr != nil || id == uuid.Nil {
				return tenancy.TrailQuery{}, invalid(f.name, "is not an id")
			}
			*f.to = id
		}
	}
	if q.Kind != "" && q.Organization != uuid.Nil || q.Kind != "" && q.Operator != uuid.Nil || q.Organization != uuid.Nil && q.Operator != uuid.Nil {
		return tenancy.TrailQuery{}, invalid("kind", "a search names at most one of kind, organization and operator")
	}
	return q, m.ready(installationIndexOf(q))
}

func (m Module) getInstallation(ctx context.Context, call *api.Call, _ api.None) (InstallationEntry, error) {
	if err := operatorOnly(call); err != nil {
		return InstallationEntry{}, err
	}
	id, err := uuid.Parse(call.Path("entry"))
	if err != nil {
		return InstallationEntry{}, notFound()
	}
	from, until := records.SearchWindow(call.Now())
	e, err := m.cfg.Installation.TrailEntryByID(ctx, id, trailMonths(records.Months(from, until, nil)))
	if errors.Is(err, tenancy.ErrNotFound) {
		return InstallationEntry{}, notFound()
	}
	if err != nil {
		return InstallationEntry{}, err
	}
	return installationEntryOf(e)
}

func (m Module) installationKinds(_ context.Context, call *api.Call, _ api.None) (Kinds, error) {
	if err := operatorOnly(call); err != nil {
		return Kinds{}, err
	}
	list := slices.Clone(m.cfg.InstallationKinds)
	slices.SortFunc(list, func(a, b tenancy.TrailKind) int { return strings.Compare(a.Kind, b.Kind) })
	out := Kinds{Items: make([]Kind, 0, len(list))}
	for _, k := range list {
		out.Items = append(out.Items, Kind{Kind: k.Kind, Explain: k.Explain, Facts: []FactSpec{}})
	}
	return out, nil
}

// operatorOnly refuses a caller that is not an operator, whatever the Authorizer said: the installation's trail is an operator's
// alone. The reads themselves are refused by the tenancy part too (tenancy.ErrNotOperator).
func operatorOnly(call *api.Call) error {
	if !call.Principal.Operator() {
		return api.NewError("forbidden", "Only an operator of the installation may read its trail.")
	}
	return nil
}

// entryOf is an entry as the answer shows it.
func entryOf(r entry.Row) (Entry, error) {
	facts, err := factsOf(r.Facts)
	if err != nil {
		return Entry{}, err
	}
	return Entry{
		ID: r.ID, Time: r.At, RecordedAt: r.TxnAt, Kind: string(r.Kind), Outcome: string(r.Outcome.Resolved()),
		Actor:  Actor{Kind: string(r.Actor.Kind), Ref: present(r.Actor.Ref), OnBehalfOf: present(r.Actor.OnBehalfOf), Via: r.Actor.Via, Token: present(r.Actor.TokenRef), Delegation: present(r.Actor.Delegation)},
		Target: Target{Kind: r.Target.Kind, ID: r.Target.ID}, Operation: r.Operation, Request: r.Request,
		Facts: facts, HasPrivate: len(r.PrivateCommit) > 0, Sum: hex.EncodeToString(r.Sum),
	}, nil
}

func installationEntryOf(e tenancy.TrailEntry) (InstallationEntry, error) {
	facts, err := factsOf(e.Facts)
	if err != nil {
		return InstallationEntry{}, err
	}
	return InstallationEntry{
		ID: e.ID, Time: e.At, RecordedAt: e.TxnAt, Cell: e.Cell, Kind: e.Kind,
		Actor: InstallationActor{Kind: e.ActorKind, Ref: present(e.OperatorRef)}, Organization: present(e.SubjectOrg),
		Facts: facts, Sum: hex.EncodeToString(e.Sum),
	}, nil
}

// factsOf turns the canonical JSON object of facts into the list the answer shows, in the order of their names (the canonical
// order). A string is shown as it is; any other value (an integer, a boolean) as its canonical JSON text.
func factsOf(canonical []byte) ([]Fact, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(canonical, &obj); err != nil {
		return nil, fmt.Errorf("trail: facts that are not an object: %w", err)
	}
	out := make([]Fact, 0, len(obj))
	for name, v := range obj {
		text := string(v)
		if len(v) > 0 && v[0] == '"' {
			if err := json.Unmarshal(v, &text); err != nil {
				return nil, fmt.Errorf("trail: the fact %q: %w", name, err)
			}
		}
		out = append(out, Fact{Name: name, Value: text})
	}
	slices.SortFunc(out, func(a, b Fact) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// limitOf is the size of a page as the reads take it; the contract already bounds it.
func limitOf(n int) int32 {
	if n < 1 || n > records.MaxPageSize {
		return records.DefaultPageSize
	}
	return int32(n)
}

func present(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func notFound() *api.Error {
	return api.NewError("not_found", "There is no such entry, or the caller may not know that there is.")
}

func archived(now time.Time) *api.Error {
	return api.NewError("trail_archived", "Only the months from "+records.SearchableFrom(now).Format(time.RFC3339)+" on can be searched; older months are archived.")
}

func notReady(filter string) *api.Error {
	return api.NewError("trail_search_not_ready", "The search by "+filter+" is not ready: its index is built by the step after an upgrade, which has not finished. Search by time or by another filter.")
}

func invalid(field, message string) *api.Error {
	return api.NewError("invalid_request", "The search is not valid.").WithViolations([]contract.Violation{{Pointer: field, Message: message}})
}
