package devices

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices/devicesdb"
)

// The sources a person may name for a fact they write. Any other source is a channel of the device itself (the agent, a
// protocol), and only a caller that is not a person may report under it, so a fact that says "the agent saw this" was said by
// the agent's side.
const (
	SourceManual = "manual"
	SourceImport = "import"
)

// MaxFactsPerReport is the most facts one report holds; the contract says the same, and a report over it is refused before the
// device is looked up or any fact is read.
const MaxFactsPerReport = 100

// Fact is one fact about a device from one source.
type Fact struct {
	Name   string
	Source string
	Value  json.RawMessage
	// SeenAt is the time the source saw the value, not the time it was recorded.
	SeenAt     time.Time
	RecordedAt time.Time
}

// FactIn is a fact in a report: its name, its value and the time it was seen.
type FactIn struct {
	Name   string
	Value  json.RawMessage
	SeenAt time.Time
}

// Report is what ReportFacts did.
type Report struct {
	// Stored is how many facts the report wrote.
	Stored int
	// Stale is how many it left as they were because the device already held a newer fact of the name from the source.
	Stale int
}

// protectedName is a fact name as the namespaces below are matched: in lower case, with an underscore or a dash read as a dot, so
// location_latitude and location-latitude are the namespace location.latitude.
func protectedName(name string) string {
	return strings.NewReplacer("_", ".", "-", ".").Replace(strings.ToLower(name))
}

func inNamespace(name, space string) bool { return name == space || strings.HasPrefix(name, space+".") }

// collectable says whether a fact of the name may be written for a device of the ownership. Location is off for every device until
// the Organization can turn it on; the apps outside the work part of a personal device are never listed, whatever its control
// level. This holds the NAME of a fact and nothing else: what a value holds is not looked at, so a value can carry what the name
// of its fact does not allow, and the module promises nothing about it.
func collectable(ownership Ownership, name string) error {
	n := protectedName(name)
	switch {
	case inNamespace(n, "location"):
		return refuse(ErrInvalid, "location is not collected: it is off until the Organization turns it on")
	case ownership == Personal && inNamespace(n, "apps") && !inNamespace(n, "apps.work"):
		return refuse(ErrInvalid, "a personal device lists only the apps of its work part (apps.work.*), not %s", name)
	}
	return nil
}

func checkFact(ownership Ownership, f FactIn, now time.Time) error {
	if !factPattern.MatchString(f.Name) {
		return refuse(ErrInvalid, "a fact name is lower-case words joined by dots, such as os.version")
	}
	if err := collectable(ownership, f.Name); err != nil {
		return err
	}
	if f.SeenAt.IsZero() {
		return refuse(ErrInvalid, "the fact %s has no time it was seen", f.Name)
	}
	if f.SeenAt.After(now) {
		return refuse(ErrInvalid, "the fact %s was seen in the future", f.Name)
	}
	if len(f.Value) == 0 || len(f.Value) > factValueBound || !json.Valid(f.Value) || strings.TrimSpace(string(f.Value)) == "null" {
		return refuse(ErrInvalid, "the value of the fact %s is JSON, not null, of at most %d bytes", f.Name, factValueBound)
	}
	return nil
}

// checkReport holds a report to the rules of the device it is for: who may report under the source, what may be collected for its
// ownership, and the time of each fact. It returns the newest time seen.
func checkReport(actor entry.ActorKind, ownership Ownership, source string, facts []FactIn, now time.Time) (time.Time, error) {
	if !wordPattern.MatchString(source) {
		return time.Time{}, refuse(ErrInvalid, "the source is a lower-case word")
	}
	if source != SourceManual && source != SourceImport && actor == entry.ActorPerson {
		return time.Time{}, refuse(ErrSource, "a person writes facts as %s or %s, not as %s", SourceManual, SourceImport, source)
	}
	if len(facts) == 0 || len(facts) > MaxFactsPerReport {
		return time.Time{}, refuse(ErrInvalid, "a report holds between one and %d facts", MaxFactsPerReport)
	}
	var newest time.Time
	seen := map[string]bool{}
	for _, f := range facts {
		if err := checkFact(ownership, f, now); err != nil {
			return time.Time{}, err
		}
		if seen[f.Name] {
			return time.Time{}, refuse(ErrInvalid, "the fact %s is in the report twice", f.Name)
		}
		seen[f.Name] = true
		if f.SeenAt.After(newest) {
			newest = f.SeenAt
		}
	}
	return newest, nil
}

// storeFacts writes the facts of a checked report and counts what it wrote and what it left as it was.
func storeFacts(ctx context.Context, u *work.Unit, q *devicesdb.Queries, device uuid.UUID, source string, facts []FactIn) (Report, error) {
	var out Report
	for _, f := range facts {
		id, err := uuid.NewV7()
		if err != nil {
			return Report{}, err
		}
		n, err := q.UpsertFact(ctx, devicesdb.UpsertFactParams{
			OrgID: u.Organization(), ID: id, DeviceID: device, Name: f.Name, Source: source, Value: f.Value, SeenAt: f.SeenAt.UTC(),
		})
		if err != nil {
			return Report{}, err
		}
		if n == 0 {
			out.Stale++
		} else {
			out.Stored++
		}
	}
	return out, nil
}

// ReportFacts writes facts about a device of the unit's Organization from a source, each with the time it was seen, and moves the
// device's time of latest report forward. A fact older than the one the device holds from the source is left out and counted. The
// whole report is refused when one fact is not allowed, so a report is never half taken. One entry records the report, naming the
// source and the counts, not the values.
func (r *Records) ReportFacts(ctx context.Context, u *work.Unit, device uuid.UUID, source string, facts []FactIn) (Report, error) {
	if len(facts) > MaxFactsPerReport {
		return Report{}, refuse(ErrInvalid, "a report holds between one and %d facts", MaxFactsPerReport)
	}
	q, org := devicesdb.New(u.Tx()), u.Organization()
	row, err := q.LockDevice(ctx, devicesdb.LockDeviceParams{OrgID: org, ID: device})
	if err != nil {
		return Report{}, notFound(err)
	}
	if State(row.State) == Retired {
		return Report{}, refuse(ErrRetired, "a retired device takes no facts")
	}
	newest, err := checkReport(u.Actor().Kind, Ownership(row.Ownership), source, facts, u.Now())
	if err != nil {
		return Report{}, err
	}
	most, err := r.settings.Int(ctx, u, SettingMaxFacts)
	if err != nil {
		return Report{}, err
	}
	held, err := q.CountFacts(ctx, devicesdb.CountFactsParams{OrgID: org, DeviceID: device})
	if err != nil {
		return Report{}, err
	}
	out, err := storeFacts(ctx, u, q, device, source, facts)
	if err != nil {
		return Report{}, err
	}
	// The cap counts rows after the write, so a report that only updates facts the device already holds is never refused for it.
	after, err := q.CountFacts(ctx, devicesdb.CountFactsParams{OrgID: org, DeviceID: device})
	if err != nil {
		return Report{}, err
	}
	if after > most && after > held {
		return Report{}, refuse(ErrInvalid, "a device holds at most %d facts", most)
	}
	if out.Stored > 0 {
		if _, err = q.NoteReport(ctx, devicesdb.NoteReportParams{OrgID: org, ID: device, SeenAt: newest.UTC()}); err != nil {
			return Report{}, err
		}
	}
	err = u.Record(ctx, entry.Entry{Kind: KindFactsReported, Target: target(TargetDevice, device), Facts: map[string]any{
		"source": source, "stored": int64(out.Stored), "stale": int64(out.Stale),
	}})
	return out, err
}

// ListFacts reads a page of the facts of a device of the unit's Organization in the order of their names and sources, after the
// fact named by afterName and afterSource (both empty for the first page).
func (*Records) ListFacts(ctx context.Context, u *work.Unit, device uuid.UUID, afterName, afterSource string, size int32) ([]Fact, error) {
	q, org := devicesdb.New(u.Tx()), u.Organization()
	if _, err := q.GetDevice(ctx, devicesdb.GetDeviceParams{OrgID: org, ID: device}); err != nil {
		return nil, notFound(err)
	}
	rows, err := q.ListFacts(ctx, devicesdb.ListFactsParams{OrgID: org, DeviceID: device, AfterName: afterName, AfterSource: afterSource, PageSize: size})
	out := make([]Fact, 0, len(rows))
	for _, r := range rows {
		out = append(out, Fact{Name: r.Name, Source: r.Source, Value: r.Value, SeenAt: r.SeenAt, RecordedAt: r.RecordedAt})
	}
	return out, err
}

// window is how long a device may stay silent before it is not counted as reporting: the Organization's setting.
func (r *Records) window(ctx context.Context, u *work.Unit) (time.Duration, error) {
	hours, err := r.settings.Int(ctx, u, SettingReportWindow)
	if err != nil {
		return 0, fmt.Errorf("devices: the report window: %w", err)
	}
	return time.Duration(hours) * time.Hour, nil
}
