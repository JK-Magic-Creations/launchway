package core

import (
	"context"
	"fmt"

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
// again. Clearing a setting that has no value of the Organization's writes nothing and records nothing. Errors as
// SetModuleSetting's.
func (c *Cell) ClearModuleSetting(ctx context.Context, org Organization, module, name string) error {
	if c.settings == nil {
		return ErrNoSettingRule
	}
	if !c.settings.Declares(module, name) {
		return fmt.Errorf("%w: module %q has no setting %q an Organization may be given", ErrInvalidSetting, module, name)
	}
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
