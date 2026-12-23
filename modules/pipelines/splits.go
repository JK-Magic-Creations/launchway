package pipelines

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/deal"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A step that is divided (split in the definition). Its parts are steps of the Flight from the moment it is planned (definition.Expand). What the
// items are is known when the first part ran the list: its Station sends the lines, and the division is made here, once for the Flight, by the
// times of earlier runs. Every other part, and every other attempt, sends its own list, which must name the same items, and is told its share. So
// each item is in exactly one part, whatever the Stations do. How long an item took is said by the Station with the result of the part.

const (
	// KindStepDivided is the entry of a step whose items were dealt to its parts.
	KindStepDivided entry.Kind = "pipelines.step_divided"
	// MaxSplitItems is how many items the list of a step has at most. The Station holds this and the next two bounds before it sends.
	MaxSplitItems = 10_000
	// MaxSplitBytes is how long such a list is at most.
	MaxSplitBytes = 512 << 10
	// MaxItemBytes is how long one line of it is at most.
	MaxItemBytes = 1000
	// MaxFlightSplitBytes is how long the lists of all divided steps of a Flight are together at most: sixteen of the longest ones.
	MaxFlightSplitBytes = 8 << 20
	// MaxItemTimes is how many items of one step have a time at most, the ones timed last: twice what a list holds, so that two branches with other
	// items do not push each other's out.
	MaxItemTimes = 2 * MaxSplitItems
	// itemTimesKept is how long the time of an item nobody lists any more is kept. As many are removed at once as one list can bring, so that what
	// is removed keeps up with what is added.
	itemTimesKept = 90 * 24 * time.Hour
	forgetBatch   = MaxSplitItems
	// differShown is how many items a Station is told of that are missing in its list, and as many that are new.
	differShown = 20
	// codeDealtByName is the code of what a Flight says of a step whose items were never timed.
	codeDealtByName definition.Code = "dealt_by_name"
)

// The ways the items of a step were dealt.
const (
	DealtByTime = "time"
	DealtByName = "name"
)

// ErrListsTooLong says a list cannot be taken because the lists of the divided steps of the Flight would be longer together than a Flight may hold.
var ErrListsTooLong = errors.New("pipelines: the lists of the divided steps of a Flight are too long together")

// Share is what a Station is answered for the list of a part: the items of the part, or how the list differs from the one that made the division.
type Share struct {
	Items      []string
	ExpectedMs int64
	Part       int
	Parts      int
	DealtBy    string
	// Differs says the list is not the one the step was divided by, and the part must not run. Missing are items it does not have, New those that
	// were not there; at most differShown of each, of MissingCount and NewCount.
	Differs                bool
	Missing, New           []string
	MissingCount, NewCount int
}

// tidyItems are the items of a list in the order of their names, each once, without empty lines. There is one at least: a list that names nothing
// is refused, because a command that fails unseen, in a pipe say, names nothing either, and the step would then succeed without having run.
func tidyItems(lines []string) ([]string, error) {
	items, size := make([]string, 0, len(lines)), 0
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if len(l) > MaxItemBytes || !utf8.ValidString(l) || plainText(l) != l || strings.ContainsRune(l, '\n') {
			return nil, refuse(ErrInvalid, fmt.Sprintf("an item is one line of text of at most %d bytes", MaxItemBytes))
		}
		size += len(l) + 1
		items = append(items, l)
	}
	if len(items) > MaxSplitItems || size > MaxSplitBytes {
		return nil, refuse(ErrInvalid, fmt.Sprintf("a list has at most %d items and %d bytes", MaxSplitItems, MaxSplitBytes))
	}
	if len(items) == 0 {
		return nil, refuse(ErrInvalid, "a list names one item at least")
	}
	slices.Sort(items)
	return slices.Compact(items), nil
}

// digestOf is the same for the same items.
func digestOf(items []string) string {
	h := sha256.New()
	for _, i := range items {
		h.Write([]byte(strconv.Itoa(len(i)) + ":" + i))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// itemKey is the same for the same item in every run.
func itemKey(item string) string {
	sum := sha256.Sum256([]byte(item))
	return hex.EncodeToString(sum[:16])
}

// DivideStep answers the Station that holds a part of a divided step, for the list it sends, what the part has to do. The first list of the Flight
// makes the division, under the row lock of the Flight. The same list sent again is answered the same.
func (f *Flights) DivideStep(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64, lines []string) (Share, error) {
	items, err := tidyItems(lines)
	if err != nil {
		return Share{}, err
	}
	held, err := f.units.HeldIn(ctx, u, u.Actor().Ref, item, fence)
	if err != nil {
		return Share{}, err
	}
	if held.Kind != KindStepItem {
		return Share{}, ErrNotHeld
	}
	s, err := loadStep(ctx, u, held.Subject)
	if err != nil {
		return Share{}, err
	}
	m := s.step().Member
	if m == nil || !s.heldBy(item, u.Actor().Ref) || flight.StepStatus(s.attempt.Status).Final() {
		return Share{}, ErrNotHeld
	}
	row, parts, err := splitOf(ctx, u, s.flight.ID, m.Of)
	if tenancy.IsNoRows(err) {
		row, parts, err = f.divide(ctx, u, s, m, items)
	}
	if err != nil {
		return Share{}, err
	}
	out := Share{Part: m.Part, Parts: m.Parts, DealtBy: row.DealtBy}
	if row.ItemsKey != digestOf(items) {
		out.Differs = true
		out.Missing, out.New, out.MissingCount, out.NewCount = differences(parts, items)
		return out, nil
	}
	if m.Part > len(parts) {
		return Share{}, fmt.Errorf("the step %q is divided into %d parts, and this is part %d", m.Of, len(parts), m.Part)
	}
	out.Items, out.ExpectedMs = parts[m.Part-1].Items, parts[m.Part-1].ExpectedMs
	return out, nil
}

// splitOf reads the division of a step in a Flight.
func splitOf(ctx context.Context, u *work.Unit, flightID uuid.UUID, step string) (row pipelinesdb.GetSplitRow, parts []deal.Part, err error) {
	db := pipelinesdb.New(u.Tx())
	if row, err = db.GetSplit(ctx, pipelinesdb.GetSplitParams{OrgID: u.Organization(), FlightID: flightID, Step: step}); err != nil {
		return row, nil, err
	}
	raw, err := db.SplitDealt(ctx, pipelinesdb.SplitDealtParams{OrgID: u.Organization(), FlightID: flightID, Step: step})
	if err != nil {
		return row, nil, err
	}
	parts, err = readParts(raw)
	return row, parts, err
}

func readParts(raw []byte) (parts []deal.Part, err error) {
	if err = json.Unmarshal(raw, &parts); err != nil {
		return nil, fmt.Errorf("the division of a step: %w", err)
	}
	return parts, nil
}

// divide deals the items of a step to its parts by the times of earlier runs, keeps the division and records it.
func (*Flights) divide(ctx context.Context, u *work.Unit, s stepOf, m *definition.Member, items []string) (row pipelinesdb.GetSplitRow, parts []deal.Part, err error) {
	db := pipelinesdb.New(u.Tx())
	timed, err := timesOf(ctx, u, s.pipe.ID, m.Of, items)
	if err != nil {
		return row, nil, err
	}
	size, err := roomForList(ctx, u, s.flight.ID, items)
	if err != nil {
		return row, nil, err
	}
	parts, byTime := deal.Deal(timed, m.Parts)
	raw, err := json.Marshal(parts)
	if err != nil {
		return row, nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return row, nil, err
	}
	row = pipelinesdb.GetSplitRow{ID: id, Step: m.Of, Parts: clampInt32(int64(m.Parts)), Items: clampInt32(int64(len(items))), Bytes: clampInt32(size), ItemsKey: digestOf(items), DealtBy: DealtByName}
	if byTime {
		row.DealtBy = DealtByTime
	}
	in := pipelinesdb.InsertSplitParams{
		OrgID: u.Organization(), ID: id, FlightID: s.flight.ID, Step: row.Step, Parts: row.Parts, Items: row.Items, Bytes: row.Bytes, ItemsKey: row.ItemsKey, DealtBy: row.DealtBy, Dealt: raw,
	}
	for _, p := range parts {
		in.PartItems, in.PartMs = append(in.PartItems, clampInt32(int64(len(p.Items)))), append(in.PartMs, p.ExpectedMs)
	}
	if err = db.InsertSplit(ctx, in); err != nil {
		return row, nil, err
	}
	if _, err = db.ForgetItemTimes(ctx, pipelinesdb.ForgetItemTimesParams{OrgID: u.Organization(), PipelineID: s.pipe.ID, Since: u.Now().Add(-itemTimesKept), Batch: forgetBatch}); err != nil {
		return row, nil, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindStepDivided, Target: flightTarget(s.flight.ID), Facts: map[string]any{
		"flight": s.flight.ID, "step": m.Of, "parts": int64(m.Parts), "items": int64(len(items)), "dealt_by": row.DealtBy,
	}}); err != nil || byTime {
		return row, parts, err
	}
	return row, parts, noteFlight(ctx, u, s.flight.ID, []definition.Problem{dealtByName(s.step())})
}

// roomForList is how long a list is, when the Flight may hold it beside those of its other divided steps. The Flight's row is locked, so two steps
// that are divided at once are counted one after the other.
func roomForList(ctx context.Context, u *work.Unit, flightID uuid.UUID, items []string) (size int64, err error) {
	for _, i := range items {
		size += int64(len(i)) + 1
	}
	held, err := pipelinesdb.New(u.Tx()).SplitBytes(ctx, pipelinesdb.SplitBytesParams{OrgID: u.Organization(), FlightID: flightID})
	if err != nil {
		return 0, err
	}
	if held+size > MaxFlightSplitBytes {
		return 0, refuse(ErrListsTooLong, fmt.Sprintf("the lists of the divided steps of a Flight are at most %d MiB together", MaxFlightSplitBytes>>20))
	}
	return size, nil
}

// dealtByName is what a Flight says of a step whose items were dealt with no times to go by.
func dealtByName(step definition.Step) definition.Problem {
	p := definition.Problem{Severity: definition.SeverityWarning, Code: codeDealtByName, Path: "steps." + step.Member.Of,
		Message:    fmt.Sprintf("No earlier run says how long the items of step %q take, so they were dealt to its parts evenly by name.", step.Member.Of),
		Suggestion: "nothing to do: the times of this run are used for the next one"}
	if step.Reports == nil || step.Reports.Tests == nil {
		p.Suggestion = "name the test result files of the step under reports.tests: the times in them say how long each item takes"
	}
	return p
}

// timesOf are the items with how long each took in the earlier runs of the step.
func timesOf(ctx context.Context, u *work.Unit, pipeline uuid.UUID, step string, items []string) ([]deal.Item, error) {
	out, keys := make([]deal.Item, 0, len(items)), make([]string, 0, len(items))
	for _, i := range items {
		out, keys = append(out, deal.Item{Name: i}), append(keys, itemKey(i))
	}
	rows, err := pipelinesdb.New(u.Tx()).ItemTimes(ctx, pipelinesdb.ItemTimesParams{OrgID: u.Organization(), PipelineID: pipeline, Step: step, ItemKeys: keys})
	if err != nil {
		return nil, err
	}
	took := make(map[string]int64, len(rows))
	for _, r := range rows {
		took[r.ItemKey] = r.MeanMs
	}
	for i := range out {
		out[i].Ms, out[i].Known = took[keys[i]], false
		if _, ok := took[keys[i]]; ok {
			out[i].Known = true
		}
	}
	return out, nil
}

// differences says what a list has less and more than the division holds.
func differences(parts []deal.Part, items []string) (missing, added []string, missingCount, addedCount int) {
	var all []string
	for _, p := range parts {
		all = append(all, p.Items...)
	}
	slices.Sort(all)
	missing, missingCount = without(all, items)
	added, addedCount = without(items, all)
	return missing, added, missingCount, addedCount
}

// without is the first of those of a that b, which is sorted, does not have, and how many there are.
func without(a, b []string) (some []string, count int) {
	for _, x := range a {
		if _, found := slices.BinarySearch(b, x); found {
			continue
		}
		if count++; len(some) < differShown {
			some = append(some, x)
		}
	}
	return some, count
}

// partsOf is how many parts a step has in a Flight that is planned: what the file says, or for one with a time, as many as the items of the last
// run need by the times known now. It is the most the file allows when nothing was timed yet.
func partsOf(ctx context.Context, u *work.Unit, pipeline uuid.UUID, step definition.Step) (int, error) {
	if step.Split.TimeSeconds == 0 {
		return step.Split.Parts, nil
	}
	raw, err := pipelinesdb.New(u.Tx()).LatestSplitDealt(ctx, pipelinesdb.LatestSplitDealtParams{OrgID: u.Organization(), PipelineID: pipeline, Step: step.Name})
	if tenancy.IsNoRows(err) {
		return step.Split.Max, nil
	}
	if err != nil {
		return 0, err
	}
	parts, err := readParts(raw)
	if err != nil {
		return 0, err
	}
	var items []string
	for _, p := range parts {
		items = append(items, p.Items...)
	}
	timed, err := timesOf(ctx, u, pipeline, step.Name, items)
	if err != nil {
		return 0, err
	}
	return deal.Parts(timed, int64(step.Split.TimeSeconds)*1000, step.Split.Max), nil
}

// withParts is the definition with the parts of every step that is divided, as a Flight of the pipeline runs it.
func withParts(ctx context.Context, u *work.Unit, pipeline uuid.UUID, def *definition.Definition) (*definition.Definition, error) {
	var failed error
	out := definition.Expand(def, func(step definition.Step) int {
		n, err := partsOf(ctx, u, pipeline, step)
		failed = errors.Join(failed, err)
		return n
	})
	return out, failed
}

// partOf is what the part of an attempt was given; ok is false for a step that is not divided and for a part that never had its items.
func partOf(ctx context.Context, u *work.Unit, s stepOf) (part deal.Part, ok bool, err error) {
	m := s.step().Member
	if m == nil {
		return part, false, nil
	}
	_, parts, err := splitOf(ctx, u, s.flight.ID, m.Of)
	if tenancy.IsNoRows(err) {
		return part, false, nil
	}
	if err != nil || m.Part > len(parts) {
		return part, false, err
	}
	return parts[m.Part-1], true, nil
}

// takePart reads what the attempt was given of a divided step, and refuses a success of a part that never asked for its items, and one that says it had
// none when it had: such a part would leave out what no other part does.
func (s *stepOf) takePart(ctx context.Context, u *work.Unit, in StepResult) (err error) {
	if s.part, s.hasPart, err = partOf(ctx, u, *s); err != nil || in.Outcome != stations.OutcomeSucceeded && !in.Idle {
		return err
	}
	switch {
	case s.step().Member != nil && !s.hasPart:
		return refuse(ErrInvalid, "a part of a divided step succeeds only after it was given its items")
	case in.Idle && (!s.hasPart || len(s.part.Items) > 0):
		return refuse(ErrInvalid, "the step has something to do")
	}
	return nil
}

// listProblem says on the Flight why a part of a divided step did not run.
func listProblem(s stepOf, in StepResult) (definition.Problem, bool) {
	m := s.step().Member
	if m == nil {
		return definition.Problem{}, false
	}
	p := definition.Problem{Severity: definition.SeverityError, Code: definition.Code(in.Code), Path: "steps." + m.Of + ".list"}
	switch in.Code {
	case CodeListFailed:
		p.Message = fmt.Sprintf("Part %d of the step %q did not run: its list did not end with 0, or printed something that is not lines of text.", m.Part, m.Of)
		p.Suggestion = "the log of the part shows what the list printed"
	case CodeListTooLong:
		p.Message = fmt.Sprintf("The list of the step %q is longer than a step can be divided by: at most %d items and %d KiB, %d bytes for an item, and %d MiB for the lists of all divided steps of a Flight together.",
			m.Of, MaxSplitItems, MaxSplitBytes>>10, MaxItemBytes, MaxFlightSplitBytes>>20)
		p.Suggestion = "list packages or files instead of single tests"
	case CodeListEmpty:
		p.Message = fmt.Sprintf("Part %d of the step %q did not run: its list ended with 0 and named nothing. A step with nothing to do is not taken for one that succeeded.", m.Part, m.Of)
		p.Suggestion = "check the command under list: in a pipe, only the last command says whether it failed; for a step that has nothing to do at times, use when"
	case CodeListDiffers:
		p.Message = fmt.Sprintf("Part %d of the step %q did not run: its list names other items than the one the step was divided by, so an item could be left out.", m.Part, m.Of)
		p.Suggestion = "write a list that gives the same lines each time; the log of the part names the items that differ"
	default:
		return p, false
	}
	return p, true
}

// keepItemTimes keeps how long the items of a part took, as its Station says: one number for each item of the part in the order it was given them,
// below zero for one the test results do not name. Only a part whose commands came to their end is a measure.
func keepItemTimes(ctx context.Context, u *work.Unit, s stepOf, in StepResult) error {
	if len(in.ItemTimes) == 0 || len(in.ItemTimes) != len(s.part.Items) || in.Code != CodeStepOk && in.Code != CodeScriptExit {
		return nil
	}
	params := pipelinesdb.KeepItemTimesParams{OrgID: u.Organization(), PipelineID: s.pipe.ID, Step: s.step().Member.Of, SeenAt: u.Now()}
	for i, ms := range in.ItemTimes {
		if ms < 0 {
			continue
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		params.Ids = append(params.Ids, id)
		params.ItemKeys, params.TookMs = append(params.ItemKeys, itemKey(s.part.Items[i])), append(params.TookMs, min(ms, int64(definition.DefaultLimits().MaxTimeout/time.Millisecond)))
	}
	if len(params.ItemKeys) == 0 {
		return nil
	}
	db := pipelinesdb.New(u.Tx())
	if _, err := db.KeepItemTimes(ctx, params); err != nil {
		return err
	}
	_, err := db.CapItemTimes(ctx, pipelinesdb.CapItemTimesParams{OrgID: params.OrgID, PipelineID: params.PipelineID, Step: params.Step, Kept: MaxItemTimes, Batch: forgetBatch})
	return err
}

// partVariables adds which part it is to the variables of a step that is one. LAUNCHWAY_STEP is the step of the file.
func partVariables(s stepOf, env map[string]string) {
	if m := s.step().Member; m != nil {
		env["LAUNCHWAY_STEP"], env["LAUNCHWAY_PART"], env["LAUNCHWAY_PARTS"] = m.Of, strconv.Itoa(m.Part), strconv.Itoa(m.Parts)
	}
}

// takeOverSplits gives a Flight that repeats another the divisions of its steps, so that each part does again what it did.
func takeOverSplits(ctx context.Context, u *work.Unit, flightID, source uuid.UUID) error {
	db := pipelinesdb.New(u.Tx())
	steps, err := db.SplitSteps(ctx, pipelinesdb.SplitStepsParams{OrgID: u.Organization(), FlightID: source})
	if err != nil {
		return err
	}
	for _, step := range steps {
		id, ierr := uuid.NewV7()
		if ierr != nil {
			return ierr
		}
		if _, err = db.TakeOverSplit(ctx, pipelinesdb.TakeOverSplitParams{OrgID: u.Organization(), ID: id, FlightID: flightID, SourceID: source, Step: step}); err != nil {
			return err
		}
	}
	return nil
}
