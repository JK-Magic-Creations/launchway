package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// SettingRule says whether a value is one an Organization may be given for a setting of a module, and in which form it is kept.
// The tenancy part keeps the values and does not know the declarations: the program's set of modules does (module.Set), and
// the cell asks it before it writes a value. A value it refuses is not written.
type SettingRule interface {
	// CheckSetting returns the value in the form it is kept, or an error that says why the module, the name or the value is
	// refused.
	CheckSetting(module, name, value string) (string, error)
	// Declares says whether the module has the setting and an Organization may be given its own value for it.
	Declares(module, name string) bool
}

// ErrInvalidSetting means a value for a setting of a module that the declaration refuses: a module or a setting the program
// does not have, a setting an Organization may not be given, or a value not of its type or out of its bounds.
const ErrInvalidSetting Err = "tenancy: invalid setting of a module"

// ErrNoSettingRule means a cell made with no SettingRule was asked to write a setting of a module: it cannot check one.
const ErrNoSettingRule Err = "tenancy: the cell has no rule for the settings of modules"

// ModuleSetting reads the Organization's own value for a setting of a module, in the transaction the caller is already in (the
// one InOrg gave it), with one statement that walks the unique index of the table: the value and true if the operator gave one,
// else false. The caller (the unit of work of the module) checks the value against the declaration.
func ModuleSetting(ctx context.Context, tx Tx, scope Scope, module, name string) (string, bool, error) {
	if scope.IsZero() {
		return "", false, ErrNoScope
	}
	rows, err := tenancydb.New(tx).FindModuleSetting(ctx, tenancydb.FindModuleSettingParams{OrgID: scope.org.id, Module: module, Name: name})
	if err != nil || len(rows) == 0 {
		return "", false, err
	}
	return rows[0], true, nil
}

// SetModuleSetting gives an Organization of this cell its own value for a setting of a module: the operator's act, so it is a
// method of the cell and no module can reach it. The cell's SettingRule checks the value first; the value it returns is written,
// and the entry of the installation's trail by the same transaction, so the entry exists if and only if the value changed. It
// works on a suspended Organization and not on one that is being deleted. Errors: ErrNoSettingRule, ErrInvalidSetting,
// ErrNotFound, ErrGone.
func (c *Cell) SetModuleSetting(ctx context.Context, org Organization, module, name, value string) error {
	kept, err := c.checkSetting(module, name, value)
	if err != nil {
		return err
	}
	id, err := newOrganizationID()
	if err != nil {
		return err
	}
	return c.inOrg(ctx, org.id, Options{}, modeOperate, func(ctx context.Context, tx Tx) error {
		if _, err := tenancydb.New(tx).SetModuleSetting(ctx, tenancydb.SetModuleSettingParams{OrgID: org.id, ID: id, Module: module, Name: name, Value: kept}); err != nil {
			return err
		}
		e, err := cellEntryFor(ctx, c.entry(reasonSetModuleSetting, org.id, map[string]any{"module": module, "setting": name, "value": kept}))
		if err != nil {
			return err
		}
		return c.recorder.RecordCell(ctx, tx, e)
	})
}

// ClearModuleSetting takes an Organization's own value for a setting of a module away: the Organization has the cell's value
// again. It asks for no declaration: a value left behind by a build that no longer declares the setting (LeftoverSettings) can be
// cleared too. Clearing a setting that has no value of the Organization's writes nothing and records nothing. Errors:
// ErrNotFound, ErrGone.
func (c *Cell) ClearModuleSetting(ctx context.Context, org Organization, module, name string) error {
	return c.inOrg(ctx, org.id, Options{}, modeOperate, func(ctx context.Context, tx Tx) error {
		n, err := tenancydb.New(tx).ClearModuleSetting(ctx, tenancydb.ClearModuleSettingParams{OrgID: org.id, Module: module, Name: name})
		if err != nil || n == 0 {
			return err
		}
		e, err := cellEntryFor(ctx, c.entry(reasonClearModuleSetting, org.id, map[string]any{"module": module, "setting": name}))
		if err != nil {
			return err
		}
		return c.recorder.RecordCell(ctx, tx, e)
	})
}

// LeftoverSetting is a value an Organization was given for a setting that the rule of the cell does not take any more: the
// module is not in the build, or no longer declares the setting, or no longer lets an Organization have its own value.
type LeftoverSetting struct {
	Org    uuid.UUID
	Module string
	Name   string
}

// LeftoverScan is what LeftoverSettings found and whether it looked at everything.
type LeftoverScan struct {
	// Found are the values it found, by Organization, module and name; with an incomplete scan, those it found before it stopped.
	Found []LeftoverSetting
	// Complete is false when the scan stopped before it had looked at everything.
	Complete bool
}

// defaultScanPage is how many rows one statement of LeftoverSettings reads.
const defaultScanPage = 500

func (c *Cell) leftoverPage() int32 {
	if c.scanPage > 0 {
		return c.scanPage
	}
	return defaultScanPage
}

// LeftoverSettings finds the values Organizations of this cell hold for settings that the cell's rule does not declare. The table
// of values is behind the wall, and no work that is bound to none can read it, so the installation's trail says what to look at:
// a value is held when the last entry of its Organization, module and setting gave it (an entry that took it away after the last
// that gave it says it is not), and only an Organization with such a value for a setting the rule does not declare is read, and
// what is listed is what its table holds. The trail is read a page at a time, oldest first, and so is each Organization's table;
// the work is as large as the entries the operator has written and is advisory, so the caller bounds it with the time it gives ctx:
// when ctx ends or a statement fails, the scan returns what it had found, not Complete, with the error. A value written with no
// entry (which no act of the cell does) is not found. Errors: ErrNoSettingRule.
func (c *Cell) LeftoverSettings(ctx context.Context) (LeftoverScan, error) {
	if c.settings == nil {
		return LeftoverScan{}, ErrNoSettingRule
	}
	held, err := c.heldSettings(ctx)
	if err != nil {
		return LeftoverScan{}, err
	}
	var orgs []uuid.UUID
	for k := range held {
		if !c.settings.Declares(k.module, k.name) && !slices.Contains(orgs, k.org) {
			orgs = append(orgs, k.org)
		}
	}
	slices.SortFunc(orgs, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	scan := LeftoverScan{}
	for _, id := range orgs {
		found, err := c.leftoverOf(ctx, id)
		scan.Found = append(scan.Found, found...)
		if err != nil {
			return scan, err
		}
	}
	scan.Complete = true
	return scan, nil
}

// settingKey is one setting of a module of one Organization.
type settingKey struct {
	org          uuid.UUID
	module, name string
}

// trailPosition is where an entry is in the installation's trail: the time of its transaction, then its id.
type trailPosition struct {
	at time.Time
	id uuid.UUID
}

func (p trailPosition) before(q trailPosition) bool {
	if !p.at.Equal(q.at) {
		return p.at.Before(q.at)
	}
	return bytes.Compare(p.id[:], q.id[:]) < 0
}

// heldSettings is the settings of Organizations of this cell that the trail says hold a value: the last entry of each that gave one
// is after the last that took one away.
func (c *Cell) heldSettings(ctx context.Context) (map[settingKey]bool, error) {
	given, err := c.lastEntries(ctx, reasonSetModuleSetting)
	if err != nil {
		return nil, err
	}
	taken, err := c.lastEntries(ctx, reasonClearModuleSetting)
	if err != nil {
		return nil, err
	}
	held := map[settingKey]bool{}
	for k, at := range given {
		if away, ok := taken[k]; !ok || away.before(at) {
			held[k] = true
		}
	}
	return held, nil
}

// lastEntries reads the trail's entries of one kind a page at a time and returns the position of the last of each setting.
func (c *Cell) lastEntries(ctx context.Context, kind string) (map[settingKey]trailPosition, error) {
	last := map[settingKey]trailPosition{}
	var after trailPosition
	for {
		var rows []tenancydb.ListSettingEntriesRow
		err := c.unbound(ctx, true, func(ctx context.Context, q *tenancydb.Queries) (err error) {
			rows, err = q.ListSettingEntries(ctx, tenancydb.ListSettingEntriesParams{HomeCell: c.name, Topic: kind, AfterAt: after.at, AfterID: after.id, PageSize: c.leftoverPage()})
			return err
		})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			last[settingKey{org: r.OrgID, module: r.Module, name: r.Setting}] = trailPosition{at: r.TxnAt, id: r.ID}
		}
		if len(rows) < int(c.leftoverPage()) {
			return last, nil
		}
		after = trailPosition{at: rows[len(rows)-1].TxnAt, id: rows[len(rows)-1].ID}
	}
}

// leftoverOf reads the Organization's table, a page at a time, and returns the values the rule does not declare. An Organization
// whose deletion began since the trail was read, or that another cell took, has none to show.
func (c *Cell) leftoverOf(ctx context.Context, id uuid.UUID) ([]LeftoverSetting, error) {
	var out []LeftoverSetting
	var after tenancydb.ListModuleSettingsOfParams
	after.OrgID, after.PageSize = id, c.leftoverPage()
	for {
		var rows []tenancydb.ListModuleSettingsOfRow
		err := c.inOrg(ctx, id, Options{ReadOnly: true}, modeOperate, func(ctx context.Context, tx Tx) (err error) {
			rows, err = tenancydb.New(tx).ListModuleSettingsOf(ctx, after)
			return err
		})
		if errors.Is(err, ErrGone) || errors.Is(err, ErrNotHere) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		for _, r := range rows {
			if !c.settings.Declares(r.Module, r.Name) {
				out = append(out, LeftoverSetting{Org: id, Module: r.Module, Name: r.Name})
			}
		}
		if len(rows) < int(c.leftoverPage()) {
			return out, nil
		}
		after.AfterModule, after.AfterName = rows[len(rows)-1].Module, rows[len(rows)-1].Name
	}
}

func (c *Cell) checkSetting(module, name, value string) (string, error) {
	if c.settings == nil {
		return "", ErrNoSettingRule
	}
	kept, err := c.settings.CheckSetting(module, name, value)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidSetting, err)
	}
	return kept, nil
}
