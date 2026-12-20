package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery/deliverydb"
)

// The kinds of entry the module records.
const (
	KindEnvironmentCreated    entry.Kind = "delivery.environment_created"
	KindEnvironmentChanged    entry.Kind = "delivery.environment_changed"
	KindEnvironmentArchived   entry.Kind = "delivery.environment_archived"
	KindEnvironmentUnarchived entry.Kind = "delivery.environment_unarchived"
	KindEnvironmentDeleted    entry.Kind = "delivery.environment_deleted"
	KindEnvironmentsOrdered   entry.Kind = "delivery.environments_ordered"
	KindProtectionChanged     entry.Kind = "delivery.protection_changed"
	KindDefaultsChanged       entry.Kind = "delivery.defaults_changed"
	KindStageCreated          entry.Kind = "delivery.tier_created"
	KindStageChanged          entry.Kind = "delivery.tier_changed"
	KindStageDeleted          entry.Kind = "delivery.tier_deleted"
	KindFreezeCreated         entry.Kind = "delivery.freeze_created"
	KindFreezeLifted          entry.Kind = "delivery.freeze_lifted"
)

// The kinds of target of the entries.
const (
	TargetEnvironment = "delivery.environment"
	TargetStage       = "delivery.tier"
	TargetDefaults    = "delivery.defaults"
	TargetFreeze      = "delivery.freeze"
)

// SignalEnvironmentChanged is the signal the module sends when an environment is made, changed, archived or removed, when its tier
// changes meaning, or when the order or the Organization's defaults change: a module that keeps state per environment (toggles)
// subscribes to it and reads the environment again. The payload carries the environment's id and name (a name can be used again after
// a removal), its tier, whether the tier was only guessed from the name, and what happened.
const SignalEnvironmentChanged = "delivery.environment_changed"

// The settings of the module: its limits, which an Organization may be given its own value of.
const (
	SettingMaxEnvironments = "max_environments_per_org"
	SettingMaxStages       = "max_tiers_per_org"
	SettingMaxFreezes      = "max_open_freezes_per_org"
)

func kinds() []entry.Spec {
	name := entry.Field{Name: "name", Type: entry.FieldString, Max: nameBound}
	field := entry.Field{Name: "field", Type: entry.FieldString, Max: 40}
	value := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldString, Max: 80} }
	return []entry.Spec{
		{Kind: KindEnvironmentCreated, Explain: "An environment was made in a tier; the entry records each setting given, whether the tier was read from the name, the tier asked when a stricter one applied, and whether a setting is looser than the default.",
			Fields: []entry.Field{name, value("tier"), {Name: "tier_guessed", Type: entry.FieldBool}, value("tier_asked"), {Name: "weaker", Type: entry.FieldBool},
				{Name: "weakened", Type: entry.FieldString, Max: 200}, value("change"), value("protection"), value("self_approval"), value("emergency_rollback"),
				{Name: "approvals", Type: entry.FieldInt}, value("window")}},
		{Kind: KindEnvironmentChanged, Explain: "The description of an environment was changed; the entry names the field, never its value.", Fields: []entry.Field{field}},
		{Kind: KindEnvironmentArchived, Explain: "An environment was archived: it keeps its record and its name and takes no launch."},
		{Kind: KindEnvironmentUnarchived, Explain: "An environment was taken out of the archive."},
		{Kind: KindEnvironmentDeleted, Explain: "An archived environment was removed for good; its freezes stay as history.", Fields: []entry.Field{name}},
		{Kind: KindEnvironmentsOrdered, Explain: "The order environments are promoted through was set; the entry holds the order before and after (cut short for a long one) and whether a production-like environment moved ahead of one that is not.",
			Fields: []entry.Field{{Name: "count", Type: entry.FieldInt}, {Name: "weaker", Type: entry.FieldBool},
				{Name: "before", Type: entry.FieldString, Max: 256}, {Name: "after", Type: entry.FieldString, Max: 256}}},
		{Kind: KindProtectionChanged, Explain: "A protection setting of an environment was changed: its tier (or the confirmation of it), change setting, approvals, self-approval, emergency rollback or window.",
			Fields: []entry.Field{field, value("from"), value("to"), {Name: "weaker", Type: entry.FieldBool}}},
		{Kind: KindStageCreated, Explain: "A tier was defined.", Fields: []entry.Field{value("key"), {Name: "production_like", Type: entry.FieldBool}}},
		{Kind: KindStageChanged, Explain: "A tier was changed; a change that makes environments less protected says how many and names the first of them.",
			Fields: []entry.Field{value("key"), field, {Name: "weaker", Type: entry.FieldBool}, {Name: "affected", Type: entry.FieldInt}, {Name: "names", Type: entry.FieldString, Max: 256}}},
		{Kind: KindDefaultsChanged, Explain: "A default of the whole Organization for production-like environments was set: the change setting, self-approval or the emergency rollback; one entry for each field changed.",
			Fields: []entry.Field{field, value("from"), value("to"), {Name: "weaker", Type: entry.FieldBool}}},
		{Kind: KindStageDeleted, Explain: "A tier that no environment named was removed.", Fields: []entry.Field{value("key")}},
		{Kind: KindFreezeCreated, Explain: "A freeze was set: no launch to the environment, or to any, in the period.",
			Fields: []entry.Field{value("environment"), {Name: "starts_at", Type: entry.FieldTime}, {Name: "ends_at", Type: entry.FieldTime}}},
		{Kind: KindFreezeLifted, Explain: "A freeze was lifted before its end.", Fields: []entry.Field{value("environment")}},
	}
}

// Records is the module's work, held to the module's settings.
type Records struct {
	settings *module.Settings
	signals  signaller
	authz    authorizer
}

// signaller is how the module sends its signal (module.Signals).
type signaller interface {
	Send(ctx context.Context, u *work.Unit, signal string, id uuid.UUID, payload any) error
}

// WithSignals gives the records another way to send the signal than the one New was given, for the code that composes the server and
// its tests, which read what is sent.
func (r *Records) WithSignals(s signaller) *Records {
	r.signals = s
	return r
}

// authorizer is how the module asks whether the one who acts holds a permission (module.Kit.Authorize). A change that makes a
// production-like environment weaker than its tier says is made only when the answer is yes.
type authorizer interface {
	Authorize(ctx context.Context, u *work.Unit, permission string) (bool, error)
}

// WithAuthorizer gives the records the way to ask whether the one who acts holds delivery.protect. Without it every change that
// loosens a protection is refused.
func (r *Records) WithAuthorizer(a authorizer) *Records {
	r.authz = a
	return r
}

// needProtect refuses a change that makes things weaker unless the one who acts holds delivery.protect. what says which setting it
// is, in the refusal. An actor that cannot be asked (a job) holds nothing, so the change is refused; any other failure is returned.
func (r *Records) needProtect(ctx context.Context, u *work.Unit, what string) error {
	refused := refuse(ErrForbidden, what+" makes an environment weaker than its tier says, which needs the permission "+PermissionProtect)
	if r.authz == nil {
		return refused
	}
	held, err := r.authz.Authorize(ctx, u, PermissionProtect)
	switch {
	case errors.Is(err, module.ErrAuthorize):
		return refused
	case err != nil:
		return err
	case !held:
		return refused
	}
	return nil
}

// New makes the module's work with its settings and the signals it may send (nil to send none).
func New(settings *module.Settings, signals *module.Signals) *Records {
	r := &Records{settings: settings}
	if signals != nil {
		r.signals = signals // a nil *module.Signals in the interface would not be nil
	}
	return r
}

// Environment is an environment as the module keeps it. ChangeMode is empty and Protected nil while they follow the tier.
// StageGuessed says the tier was read from the name and no person has confirmed it; WindowUnreadable says the stored window cannot be
// read, which Admit treats as closed.
type Environment struct {
	ID                uuid.UUID
	Name              string
	Description       string
	Stage             string
	StageGuessed      bool
	StageAsked        string // set on the answer of an ensure that applied a stricter tier than the one asked; never stored
	WindowUnreadable  bool
	rawWindow         []byte // the stored window that could not be read, written back untouched by any save that does not set the window
	Place             int
	ChangeMode        string
	Protected         *bool
	MinApprovals      int
	SelfApproval      string
	EmergencyRollback string
	Window            *Window
	Archived          bool
	Version           int64
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func fromRow(r deliverydb.DeliveryEnvironment) Environment {
	e := Environment{
		ID: r.ID, Name: r.Name, Description: r.Description, Stage: r.Stage, StageGuessed: r.IsStageGuessed, Place: int(r.Place), MinApprovals: int(r.MinApprovals),
		SelfApproval: r.SelfApproval, EmergencyRollback: r.EmergencyRollback, Archived: r.IsArchived, Version: r.Version,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.ChangeMode != nil {
		e.ChangeMode = *r.ChangeMode
	}
	if p, err := protectionOf(r.Protection); err == nil {
		e.Protected = p
	}
	if len(r.WindowSpec) > 0 {
		var w Window
		if json.Unmarshal(r.WindowSpec, &w) != nil || func() bool { _, err := w.compile(); return err != nil }() {
			// A window that cannot be read is not "no window": nothing says when launches may go, so none does. The stored text is kept.
			e.WindowUnreadable = true
			e.rawWindow = r.WindowSpec
		} else {
			e.Window = &w
		}
	}
	return e
}

func targetOf(kind string, id uuid.UUID) entry.Ref { return entry.Ref{Kind: kind, ID: id} }

// int32Of is a number the module has bounded, as the column's type.
func int32Of(n int) int32 { return int32(min(max(n, 0), 1<<30)) }

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func windowColumn(w *Window) ([]byte, error) {
	if w == nil {
		return nil, nil
	}
	return json.Marshal(w)
}

// notify sends the signal that an environment changed, to the modules that subscribed.
func (r *Records) notify(ctx context.Context, u *work.Unit, e Environment, change string) error {
	return r.send(ctx, u, map[string]string{
		"id": e.ID.String(), "name": e.Name, "tier": e.Stage, "tier_guessed": fmt.Sprint(e.StageGuessed), "change": change,
	})
}

// notifyOrganization sends the signal for a change that is not one environment's: the order, or the Organization's defaults.
func (r *Records) notifyOrganization(ctx context.Context, u *work.Unit, change string) error {
	return r.send(ctx, u, map[string]string{"change": change})
}

func (r *Records) send(ctx context.Context, u *work.Unit, payload map[string]string) error {
	if r.signals == nil {
		return nil
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return r.signals.Send(ctx, u, SignalEnvironmentChanged, id, payload)
}

// lockQuota locks the Organization's limit of a kind and gives the most it may hold.
func (r *Records) lockQuota(ctx context.Context, u *work.Unit, q *deliverydb.Queries, kind, setting string) (int64, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return 0, err
	}
	if err = lockKind(ctx, q, u.Organization(), id, kind); err != nil {
		return 0, err
	}
	return r.settings.Int(ctx, u, setting)
}

// lockKind makes the lock row of a kind of limit when it is missing and locks it until the transaction ends.
func lockKind(ctx context.Context, q *deliverydb.Queries, org, id uuid.UUID, kind string) error {
	if _, err := q.EnsureQuotaLock(ctx, deliverydb.EnsureQuotaLockParams{OrgID: org, ID: id, Kind: kind}); err != nil {
		return err
	}
	_, err := q.LockQuota(ctx, deliverydb.LockQuotaParams{OrgID: org, Kind: kind})
	return err
}

// tierMeaning is whether a tier is production-like: the Organization's own tier of the key, else the built-in one. ok is false when
// there is no such tier.
func stageMeaning(ctx context.Context, q *deliverydb.Queries, org uuid.UUID, key string) (productionLike, ok bool, err error) {
	if key == StageProduction {
		// Production is production-like in every Organization, whatever tier of that key it defined.
		return true, true, nil
	}
	row, err := q.StageByKey(ctx, deliverydb.StageByKeyParams{OrgID: org, Key: key})
	switch {
	case err == nil:
		return row.IsProductionLike, true, nil
	case !tenancy.IsNoRows(err):
		return false, false, err
	}
	if b, found := builtIn(key); found {
		return b.ProductionLike, true, nil
	}
	return false, false, nil
}

// NewEnvironment is what an environment is made with. An empty Stage is read from the name (StageGuess) and marked as guessed. The
// change setting and protection follow the tier unless given; a setting given that is looser than the tier's default, or a tier less
// strict than the name reads as, is made only by one who holds delivery.protect.
type NewEnvironment struct {
	Name              string
	Description       string
	Stage             string
	ChangeMode        string
	Protected         *bool
	MinApprovals      int
	SelfApproval      string
	EmergencyRollback string
	Window            *Window
}

// given says which settings the caller gave, to be recorded as they were given.
type given struct {
	change, protection, selfApproval, emergency, window string
	approvals                                           int
}

func (in *NewEnvironment) defaults() given {
	g := given{change: in.ChangeMode, selfApproval: in.SelfApproval, emergency: in.EmergencyRollback, approvals: in.MinApprovals}
	if in.Protected != nil {
		g.protection = protectionText(in.Protected)
	}
	if in.Window != nil {
		g.window = windowText(in.Window)
	}
	if in.MinApprovals == 0 {
		in.MinApprovals = 1
	}
	if in.SelfApproval == "" {
		in.SelfApproval = Inherit
	}
	if in.EmergencyRollback == "" {
		in.EmergencyRollback = Inherit
	}
	return g
}

func validSettings(mode string, approvals int, self, emergency string) error {
	switch mode {
	case "", ModeNone, ModeRecord, ModeRequired:
	default:
		return refuse(ErrInvalid, "the change setting is none, record or required, or empty to follow the tier")
	}
	if approvals < 1 || approvals > MaxApprovals {
		return refuse(ErrInvalid, fmt.Sprintf("approvals is 1 to %d", MaxApprovals))
	}
	switch self {
	case Inherit, Allow, Deny:
	default:
		return refuse(ErrInvalid, "self-approval is inherit, allow or deny")
	}
	switch emergency {
	case Inherit, Allow, RequireApproval:
	default:
		return refuse(ErrInvalid, "an emergency rollback is inherit, allow or require_approval")
	}
	return nil
}

// looser lists the settings of a new environment that are looser than the tier's default, which only one who holds delivery.protect may
// give: a tier less strict than a name the module can read, and, in a production-like tier, no protection, a change setting below the
// default, self-approval or an emergency rollback below what the Organization defaults to. Settings below a production-like tier are not asked: they
// guard nothing.
func looser(in NewEnvironment, productionLike, nameProductionLike, nameKnown bool, org Defaults) []string {
	var out []string
	if nameKnown && nameProductionLike && !productionLike {
		out = append(out, "a tier that is not production-like for a name that reads as production")
	}
	if !productionLike {
		return out
	}
	if in.Protected != nil && !*in.Protected {
		out = append(out, "protection open")
	}
	if in.ChangeMode != "" && modeRank(in.ChangeMode) < modeRank(org.ChangeMode) {
		out = append(out, "change "+in.ChangeMode)
	}
	org = org.filled()
	if in.SelfApproval != "" && in.SelfApproval != Inherit && ladder(in.SelfApproval) < ladder(org.SelfApproval) {
		out = append(out, "self_approval allow")
	}
	if in.EmergencyRollback != "" && in.EmergencyRollback != Inherit && ladder(in.EmergencyRollback) < ladder(org.EmergencyRollback) {
		out = append(out, "emergency_rollback allow")
	}
	return out
}

// Create makes an environment of the unit's Organization at the end of the order and records it. The Organization's creations run one
// at a time, so the limit is never passed by two at once.
func (r *Records) Create(ctx context.Context, u *work.Unit, in NewEnvironment) (Environment, error) {
	was := in.defaults()
	nameStage, nameKnown := StageGuess(in.Name)
	guessed := in.Stage == ""
	if guessed {
		in.Stage = nameStage
	}
	if err := firstError(validName(in.Name), validDescription(in.Description), validStageKey(in.Stage),
		validSettings(in.ChangeMode, in.MinApprovals, in.SelfApproval, in.EmergencyRollback), in.Window.Check()); err != nil {
		return Environment{}, err
	}
	q, org := deliverydb.New(u.Tx()), u.Organization()
	pl, err := definedMeaning(ctx, q, org, in.Stage)
	if err != nil {
		return Environment{}, err
	}
	namePL, _, err := stageMeaning(ctx, q, org, nameStage)
	if err != nil {
		return Environment{}, err
	}
	orgChange, err := r.orgDefaults(ctx, q, org)
	if err != nil {
		return Environment{}, err
	}
	weakened := looser(in, pl, namePL, nameKnown, orgChange)
	if len(weakened) > 0 {
		if err = r.needProtect(ctx, u, strings.Join(weakened, ", ")); err != nil {
			return Environment{}, err
		}
	}
	if _, err = q.EnvironmentByKey(ctx, deliverydb.EnvironmentByKeyParams{OrgID: org, NameKey: nameKey(in.Name)}); err == nil {
		return Environment{}, refuse(ErrTaken, fmt.Sprintf("another environment is named %q", in.Name))
	} else if !tenancy.IsNoRows(err) {
		return Environment{}, err
	}
	if err = r.underLimit(ctx, u, q, ""); err != nil {
		return Environment{}, err
	}
	e, _, err := r.insert(ctx, u, q, in, madeWith{given: was, guessed: guessed, weakened: weakened}, false)
	return e, err
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// madeWith is what the entry of a new environment records beyond its name and tier.
type madeWith struct {
	given    given
	guessed  bool
	asked    string // the tier an ensure was asked for when a stricter one was applied
	weakened []string
}

// insert makes the row, records it and sends the signal. With ensure it does nothing when another environment holds the name (made at the
// same moment by another request) and says so with made false; the caller reads the one that is there.
func (r *Records) insert(ctx context.Context, u *work.Unit, q *deliverydb.Queries, in NewEnvironment, with madeWith, ensure bool) (e Environment, made bool, err error) {
	org := u.Organization()
	place, err := q.NextPlace(ctx, org)
	if err != nil {
		return Environment{}, false, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Environment{}, false, err
	}
	spec, err := windowColumn(in.Window)
	if err != nil {
		return Environment{}, false, err
	}
	var row deliverydb.DeliveryEnvironment
	if ensure {
		row, err = q.EnsureEnvironment(ctx, deliverydb.EnsureEnvironmentParams{
			OrgID: org, ID: id, Name: in.Name, NameKey: nameKey(in.Name), Description: in.Description, Stage: in.Stage, IsStageGuessed: with.guessed, Place: place,
			ChangeMode: nullable(in.ChangeMode), Protection: protectionText(in.Protected), MinApprovals: int32Of(in.MinApprovals),
			SelfApproval: in.SelfApproval, EmergencyRollback: in.EmergencyRollback, WindowSpec: spec,
		})
		if tenancy.IsNoRows(err) {
			return Environment{}, false, nil
		}
	} else {
		row, err = q.CreateEnvironment(ctx, deliverydb.CreateEnvironmentParams{
			OrgID: org, ID: id, Name: in.Name, NameKey: nameKey(in.Name), Description: in.Description, Stage: in.Stage, IsStageGuessed: with.guessed, Place: place,
			ChangeMode: nullable(in.ChangeMode), Protection: protectionText(in.Protected), MinApprovals: int32Of(in.MinApprovals),
			SelfApproval: in.SelfApproval, EmergencyRollback: in.EmergencyRollback, WindowSpec: spec,
		})
	}
	if err != nil {
		if tenancy.IsDuplicate(err) {
			return Environment{}, false, refuse(ErrTaken, fmt.Sprintf("another environment is named %q", in.Name))
		}
		return Environment{}, false, err
	}
	facts := map[string]any{"name": in.Name, "tier": in.Stage, "tier_guessed": with.guessed, "weaker": len(with.weakened) > 0}
	if with.asked != "" {
		facts["tier_asked"] = with.asked
	}
	if len(with.weakened) > 0 {
		facts["weakened"] = clipTo(strings.Join(with.weakened, ", "), 200)
	}
	for k, v := range map[string]string{"change": with.given.change, "protection": with.given.protection, "self_approval": with.given.selfApproval,
		"emergency_rollback": with.given.emergency, "window": with.given.window} {
		if v != "" {
			facts[k] = clipTo(v, 80)
		}
	}
	if with.given.approvals != 0 {
		facts["approvals"] = int64(with.given.approvals)
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindEnvironmentCreated, Target: targetOf(TargetEnvironment, id), Facts: facts}); err != nil {
		return Environment{}, false, err
	}
	e = fromRow(row)
	e.StageAsked = with.asked
	return e, true, r.notify(ctx, u, e, "created")
}

// clipTo cuts a string to at most n bytes, at a character.
func clipTo(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

// Ensure finds the environment of a name, or makes it when there is none, in the tier read from its name. A tier given is taken only when
// it is as strict as the one the name reads as (and a name that reads as nothing is read as production): the stricter of the two is
// used, and the environment is marked as guessed until a person confirms its tier. created says it was made. Two requests for one name at
// the same moment both get the environment. A caller that may only read does not call it: making an environment is the caller's to do.
func (r *Records) Ensure(ctx context.Context, u *work.Unit, name, stage string) (e Environment, created bool, err error) {
	if found, ferr := r.Find(ctx, u, name); ferr == nil {
		if stage != "" && stage != found.Stage {
			found.StageAsked = stage
		}
		return found, false, nil
	} else if !isNotFound(ferr) {
		return Environment{}, false, ferr
	}
	if err = validName(name); err != nil {
		return Environment{}, false, err
	}
	q := deliverydb.New(u.Tx())
	asked := stage
	stage, guessed, err := ensureStage(ctx, q, u.Organization(), name, asked)
	if err != nil {
		return Environment{}, false, err
	}
	in := NewEnvironment{Name: name, Stage: stage}
	in.defaults()
	// The creations of the Organization run one at a time: another request for this name that held the lock has committed by now.
	if err = r.underLimit(ctx, u, q, name); errors.Is(err, errFound) {
		e, err = r.Find(ctx, u, name)
		return e, false, err
	} else if err != nil {
		return Environment{}, false, err
	}
	with := madeWith{guessed: guessed}
	if asked != "" && asked != stage {
		with.asked = asked
	}
	e, made, err := r.insert(ctx, u, q, in, with, true)
	if err != nil || made {
		return e, made, err
	}
	e, err = r.Find(ctx, u, name)
	return e, false, err
}

// ensureStage is the tier an ensured environment is made in: the one given when it is as strict as the one the name reads as, else the
// name's, which is a guess. Without a tier given it is the name's. The tier given must be defined.
func ensureStage(ctx context.Context, q *deliverydb.Queries, org uuid.UUID, name, given string) (stage string, guessed bool, err error) {
	nameStage, _ := StageGuess(name)
	if given == "" {
		return nameStage, true, nil
	}
	if err = validStageKey(given); err != nil {
		return "", false, err
	}
	givenPL, err := definedMeaning(ctx, q, org, given)
	if err != nil {
		return "", false, err
	}
	namePL, err := definedMeaning(ctx, q, org, nameStage)
	if err != nil {
		return "", false, err
	}
	if namePL && !givenPL {
		return nameStage, true, nil
	}
	return given, false, nil
}

// definedMeaning is whether a tier is production-like, and refuses a tier nobody defined.
func definedMeaning(ctx context.Context, q *deliverydb.Queries, org uuid.UUID, key string) (bool, error) {
	pl, ok, err := stageMeaning(ctx, q, org, key)
	if err == nil && !ok {
		return false, refuse(ErrInvalid, fmt.Sprintf("there is no tier %q: define it, or use dev, test, staging or production", key))
	}
	return pl, err
}

// errFound says the name was taken by a request that ran at the same moment.
var errFound = errors.New("delivery: found")

// underLimit locks the Organization's limit of environments, then refuses when it is held. With a name it also looks for it once more
// and answers errFound when it is there: it may have been made while this request waited for the lock.
func (r *Records) underLimit(ctx context.Context, u *work.Unit, q *deliverydb.Queries, name string) error {
	most, err := r.lockQuota(ctx, u, q, "environments", SettingMaxEnvironments)
	if err != nil {
		return err
	}
	if name != "" {
		if _, err = q.EnvironmentByKey(ctx, deliverydb.EnvironmentByKeyParams{OrgID: u.Organization(), NameKey: nameKey(name)}); err == nil {
			return errFound
		} else if !tenancy.IsNoRows(err) {
			return err
		}
	}
	held, err := q.CountEnvironments(ctx, u.Organization())
	if err != nil {
		return err
	}
	if held >= most {
		return refuse(ErrLimit, fmt.Sprintf("this Organization holds its limit of %d environments, the archived ones included", most))
	}
	return nil
}

// Find finds an environment of the unit's Organization by its name, in any case, archived or not.
func (*Records) Find(ctx context.Context, u *work.Unit, name string) (Environment, error) {
	if validName(name) != nil {
		return Environment{}, ErrNotFound
	}
	row, err := deliverydb.New(u.Tx()).EnvironmentByKey(ctx, deliverydb.EnvironmentByKeyParams{OrgID: u.Organization(), NameKey: nameKey(name)})
	if tenancy.IsNoRows(err) {
		return Environment{}, ErrNotFound
	}
	if err != nil {
		return Environment{}, err
	}
	return fromRow(row), nil
}

// List reads a page of the environments in promotion order, after the place and name key given (place -1 and an empty key for the
// first page), at most size of them.
func (*Records) List(ctx context.Context, u *work.Unit, afterPlace int32, afterKey []byte, size int32) ([]Environment, error) {
	if afterKey == nil {
		afterKey = []byte{}
	}
	rows, err := deliverydb.New(u.Tx()).ListEnvironments(ctx, deliverydb.ListEnvironmentsParams{
		OrgID: u.Organization(), AfterPlace: afterPlace, AfterKey: afterKey, PageSize: size,
	})
	out := make([]Environment, 0, len(rows))
	for _, row := range rows {
		out = append(out, fromRow(row))
	}
	return out, err
}

// Meaning is whether the environment's tier is production-like.
func (*Records) Meaning(ctx context.Context, u *work.Unit, e Environment) (bool, error) {
	pl, ok, err := stageMeaning(ctx, deliverydb.New(u.Tx()), u.Organization(), e.Stage)
	if err != nil {
		return false, err
	}
	// A tier that was removed while an environment named it cannot happen (a tier in use is not removed); if it does, the environment is
	// treated as production-like, so that a missing definition never loosens a rule.
	return pl || !ok, nil
}

func lock(ctx context.Context, q *deliverydb.Queries, org, id uuid.UUID, version int64) (deliverydb.DeliveryEnvironment, error) {
	row, err := q.LockEnvironment(ctx, deliverydb.LockEnvironmentParams{OrgID: org, ID: id})
	switch {
	case tenancy.IsNoRows(err):
		return row, ErrNotFound
	case err != nil:
		return row, err
	case row.Version != version:
		return row, ErrVersion
	}
	return row, nil
}

// save writes an environment as it now is, at the version it was read at.
func save(ctx context.Context, q *deliverydb.Queries, org uuid.UUID, version int64, e Environment) (Environment, error) {
	spec, err := windowColumn(e.Window)
	if err != nil {
		return Environment{}, err
	}
	if e.Window == nil && e.WindowUnreadable {
		spec = e.rawWindow // never turn a window nobody can read into "always open"
	}
	row, err := q.UpdateEnvironment(ctx, deliverydb.UpdateEnvironmentParams{
		OrgID: org, ID: e.ID, Version: version, Description: e.Description, Stage: e.Stage, IsStageGuessed: e.StageGuessed, ChangeMode: nullable(e.ChangeMode),
		Protection: protectionText(e.Protected), MinApprovals: int32Of(e.MinApprovals),
		SelfApproval: e.SelfApproval, EmergencyRollback: e.EmergencyRollback, WindowSpec: spec, IsArchived: e.Archived,
	})
	if tenancy.IsNoRows(err) {
		return Environment{}, ErrVersion
	}
	return fromRow(row), err
}

// Change is a change of what an environment is: each field that is not nil is the new value.
type Change struct {
	Description *string
	Archived    *bool
}

// Update changes the description or the archive mark of an environment, made against version, and records each change. A change to the
// values it has changes nothing and records nothing.
func (r *Records) Update(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, c Change) (Environment, error) {
	q, org := deliverydb.New(u.Tx()), u.Organization()
	row, err := lock(ctx, q, org, id, version)
	if err != nil {
		return Environment{}, err
	}
	cur := fromRow(row)
	next, entries, err := applyChange(cur, c)
	if err != nil || len(entries) == 0 {
		return cur, err
	}
	if next.Archived && !cur.Archived {
		pl, merr := r.Meaning(ctx, u, cur)
		if merr != nil {
			return Environment{}, merr
		}
		if pl {
			if err = r.needProtect(ctx, u, "archiving a production-like environment"); err != nil {
				return Environment{}, err
			}
		}
	}
	saved, err := save(ctx, q, org, version, next)
	if err != nil {
		return Environment{}, err
	}
	for _, e := range entries {
		e.Target = targetOf(TargetEnvironment, id)
		if err = u.Record(ctx, e); err != nil {
			return Environment{}, err
		}
	}
	return saved, r.notify(ctx, u, saved, "changed")
}

func applyChange(e Environment, c Change) (Environment, []entry.Entry, error) {
	var out []entry.Entry
	if c.Description != nil && *c.Description != e.Description {
		if err := validDescription(*c.Description); err != nil {
			return e, nil, err
		}
		e.Description = *c.Description
		out = append(out, entry.Entry{Kind: KindEnvironmentChanged, Facts: map[string]any{"field": "description"}})
	}
	if c.Archived != nil && *c.Archived != e.Archived {
		e.Archived = *c.Archived
		kind := KindEnvironmentUnarchived
		if e.Archived {
			kind = KindEnvironmentArchived
		}
		out = append(out, entry.Entry{Kind: kind})
	}
	return e, out, nil
}

// Delete removes an archived environment for good when confirm is its name. Its name is free from then on. Its freezes stay as history,
// with the name it had, and hold nothing any more.
func (r *Records) Delete(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, confirm string) error {
	q, org := deliverydb.New(u.Tx()), u.Organization()
	row, err := lock(ctx, q, org, id, version)
	if err != nil {
		return err
	}
	switch {
	case !row.IsArchived:
		return refuse(ErrInUse, "only an archived environment is removed for good: archive it first")
	case confirm != row.Name:
		return ErrConfirm
	}
	if _, err = q.CloseFreezesOfEnvironment(ctx, deliverydb.CloseFreezesOfEnvironmentParams{At: u.Now(), OrgID: org, EnvironmentID: &id}); err != nil {
		return err
	}
	if _, err = q.DeleteEnvironment(ctx, deliverydb.DeleteEnvironmentParams{OrgID: org, ID: id}); err != nil {
		return err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindEnvironmentDeleted, Target: targetOf(TargetEnvironment, id), Facts: map[string]any{"name": row.Name}}); err != nil {
		return err
	}
	return r.notify(ctx, u, fromRow(row), "deleted")
}

// Order sets the order environments are promoted through: names lists every environment of the Organization once, first to last. A
// list that leaves one out, repeats one or names one that does not exist is refused, so that the order is never partly set. Moving a
// production-like environment ahead of one that is not makes the promotion path weaker, and is made only by one who holds delivery.protect;
// the entry holds the order before and after.
func (r *Records) Order(ctx context.Context, u *work.Unit, names []string) error {
	q, org := deliverydb.New(u.Tx()), u.Organization()
	most, err := r.lockQuota(ctx, u, q, "environments", SettingMaxEnvironments)
	if err != nil {
		return err
	}
	all, err := q.AllEnvironments(ctx, deliverydb.AllEnvironmentsParams{OrgID: org, Most: int32Of(int(min(most, 100000)))})
	if err != nil {
		return err
	}
	byKey := make(map[string]deliverydb.DeliveryEnvironment, len(all))
	for _, e := range all {
		byKey[string(e.NameKey)] = e
	}
	if len(names) != len(all) {
		return refuse(ErrInvalid, fmt.Sprintf("the order lists every environment once: it has %d names and the Organization has %d environments", len(names), len(all)))
	}
	seen := make(map[string]bool, len(names))
	next := make([]deliverydb.DeliveryEnvironment, 0, len(names))
	for _, name := range names {
		e, ok := byKey[string(nameKey(name))]
		if !ok || seen[string(e.NameKey)] {
			return refuse(ErrInvalid, fmt.Sprintf("the order names %q, which is not an environment of the Organization or is named twice", clip(name)))
		}
		seen[string(e.NameKey)] = true
		next = append(next, e)
	}
	weaker, err := movesProductionEarlier(ctx, q, org, all, next)
	if err != nil {
		return err
	}
	if weaker {
		if err = r.needProtect(ctx, u, "moving a production-like environment ahead of one that is not"); err != nil {
			return err
		}
	}
	for place, e := range next {
		if int(e.Place) == place {
			continue
		}
		if _, err = q.SetPlace(ctx, deliverydb.SetPlaceParams{OrgID: org, ID: e.ID, Place: int32Of(place)}); err != nil {
			return err
		}
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindEnvironmentsOrdered, Target: entry.Ref{Kind: "organization", ID: org}, Facts: map[string]any{
		"count": int64(len(names)), "weaker": weaker, "before": clipTo(namesOf(all), 256), "after": clipTo(namesOf(next), 256),
	}}); err != nil {
		return err
	}
	return r.notifyOrganization(ctx, u, "ordered")
}

func namesOf(es []deliverydb.DeliveryEnvironment) string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.Name
	}
	return strings.Join(out, ",")
}

// movesProductionEarlier says whether the new order puts a production-like environment ahead of one that is not and was behind it.
func movesProductionEarlier(ctx context.Context, q *deliverydb.Queries, org uuid.UUID, before, after []deliverydb.DeliveryEnvironment) (bool, error) {
	like := map[string]bool{}
	for _, e := range before {
		if _, seen := like[e.Stage]; seen {
			continue
		}
		// The tier is held while the order is judged, so that a change of its meaning waits for this move.
		if _, err := q.ShareStage(ctx, deliverydb.ShareStageParams{OrgID: org, Key: e.Stage}); err != nil && !tenancy.IsNoRows(err) {
			return false, err
		}
		pl, ok, err := stageMeaning(ctx, q, org, e.Stage)
		if err != nil {
			return false, err
		}
		like[e.Stage] = pl || !ok // a tier nobody defined is read as production-like, as Meaning does
	}
	was := make(map[uuid.UUID]int, len(before))
	for i, e := range before {
		was[e.ID] = i
	}
	for i, p := range after {
		if !like[p.Stage] {
			continue
		}
		for _, n := range after[i+1:] {
			// n is behind p now; p was behind n before: p moved ahead of n.
			if !like[n.Stage] && was[n.ID] < was[p.ID] {
				return true, nil
			}
		}
	}
	return false, nil
}

func parseUUID(s string) (uuid.UUID, error) { return uuid.Parse(s) }
