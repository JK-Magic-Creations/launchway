package module

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// SettingType is the type of the value of a setting, and so the form an operator writes one in.
type SettingType string

// The types of a setting.
const (
	// SettingInt is a whole number, written in decimal ("250", "-3"), between Min and Max.
	SettingInt SettingType = "int"
	// SettingBool is true or false, written "true" or "false".
	SettingBool SettingType = "bool"
	// SettingText is text of Min to Max characters, with no control characters.
	SettingText SettingType = "text"
)

// MaxSettingText is the most characters a value of a text setting may have: the bound of the table that keeps the values of
// Organizations. A declaration whose Max is above it is refused.
const MaxSettingText = 1024

// ErrSetting means a setting the module did not declare, a value not of its type or out of its bounds, a read of the other type
// than the declared one, or a unit of another module.
var ErrSetting = errors.New("module: the setting is not one the module declared, or the value is not one it takes")

// checkSetting refuses a declaration whose value cannot be stored in the clear, whose type is unknown, whose bounds are not ones
// its type takes or whose default is not a value it takes.
func checkSetting(s Setting) error {
	switch s.Class {
	case blob.ClassOperational, blob.ClassPublic:
	case blob.ClassSecret, blob.ClassPersonal, blob.ClassCustomerContent:
		return fmt.Errorf("the setting %s is of the class %q: a value is kept and shown in the clear, so only the operational and public classes are taken", s.Name, s.Class)
	default:
		return fmt.Errorf("the setting %s has the class %q, which is not one of the five", s.Name, s.Class)
	}
	switch s.Type {
	case SettingInt:
		if s.Min > s.Max {
			return fmt.Errorf("the setting %s has a Min above its Max", s.Name)
		}
	case SettingText:
		if s.Min < 0 || s.Max < 1 || s.Min > s.Max || s.Max > MaxSettingText {
			return fmt.Errorf("the setting %s bounds its length to %d..%d: a text takes 0 <= Min <= Max, 1 <= Max <= %d", s.Name, s.Min, s.Max, MaxSettingText)
		}
	case SettingBool:
		if s.Min != 0 || s.Max != 0 {
			return fmt.Errorf("the setting %s is a bool and has bounds", s.Name)
		}
	default:
		return fmt.Errorf("the setting %s has the type %q, which is not int, bool or text", s.Name, s.Type)
	}
	if _, err := s.parse(s.Default); err != nil {
		return fmt.Errorf("the default of the setting %s: %w", s.Name, err)
	}
	return nil
}

// parse checks a value as the operator writes it and returns it in the form it is kept: the form parse gives back unchanged.
func (s Setting) parse(text string) (string, error) {
	switch s.Type {
	case SettingInt:
		n, err := strconv.ParseInt(text, 10, 64)
		switch {
		case err != nil:
			return "", fmt.Errorf("%q is not a whole number", text)
		case n < s.Min || n > s.Max:
			return "", fmt.Errorf("%d is not between %d and %d", n, s.Min, s.Max)
		}
		return strconv.FormatInt(n, 10), nil
	case SettingBool:
		if text != "true" && text != "false" {
			return "", fmt.Errorf("%q is not true or false", text)
		}
		return text, nil
	case SettingText:
		n := int64(utf8.RuneCountInString(text))
		switch {
		case !utf8.ValidString(text) || strings.ContainsFunc(text, isControl):
			return "", errors.New("the text is not valid UTF-8 without control characters")
		case n < s.Min || n > s.Max:
			return "", fmt.Errorf("the text has %d characters, not between %d and %d", n, s.Min, s.Max)
		}
		return text, nil
	}
	return "", fmt.Errorf("the type %q is not one of the three", s.Type)
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) }

// Configure gives the set the cell's values for the settings of its modules: the server's configuration, each "module.name" with
// its value as the operator writes it. A setting with no value here has its declared default. It refuses (ErrSetting) a module
// the set does not have, a setting the module did not declare and a value its declaration does not take, so a server whose
// configuration names one does not start. It is called once, before Start; the values do not change while the server runs.
func (s *Set) Configure(values map[string]string) error {
	cell := map[string]map[string]string{}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, key := range keys {
		mod, name, ok := strings.Cut(key, ".")
		if !ok {
			return fmt.Errorf("%w: %q is not module.setting", ErrSetting, key)
		}
		decl, err := s.declaration(mod, name)
		if err != nil {
			return err
		}
		kept, err := decl.parse(values[key])
		if err != nil {
			return fmt.Errorf("%w: %s: %w", ErrSetting, key, err)
		}
		if cell[mod] == nil {
			cell[mod] = map[string]string{}
		}
		cell[mod][name] = kept
	}
	s.cell = cell
	return nil
}

// CheckSetting is the rule the tenancy part asks before it gives an Organization its own value (admin.SettingRule): the module
// and the setting must be declared, the declaration must allow an Organization's value, and the value must be one it takes. It
// returns the value in the form it is kept.
func (s *Set) CheckSetting(module, name, value string) (string, error) {
	decl, err := s.declaration(module, name)
	if err != nil {
		return "", err
	}
	if !decl.Organization {
		return "", fmt.Errorf("%w: %s.%s is the cell's alone: an Organization is not given its own value", ErrSetting, module, name)
	}
	kept, err := decl.parse(value)
	if err != nil {
		return "", fmt.Errorf("%w: %s.%s: %w", ErrSetting, module, name, err)
	}
	return kept, nil
}

// Declares says whether the module has the setting and an Organization may be given its own value for it.
func (s *Set) Declares(module, name string) bool {
	decl, err := s.declaration(module, name)
	return err == nil && decl.Organization
}

func (s *Set) declaration(module, name string) (Setting, error) {
	i := slices.IndexFunc(s.manifests, func(m Manifest) bool { return m.Name == module })
	if i < 0 {
		return Setting{}, fmt.Errorf("%w: the server has no module %q", ErrSetting, module)
	}
	j := slices.IndexFunc(s.manifests[i].Settings, func(d Setting) bool { return d.Name == name })
	if j < 0 {
		return Setting{}, fmt.Errorf("%w: module %s declares no setting %q", ErrSetting, module, name)
	}
	return s.manifests[i].Settings[j], nil
}

// Settings returns the settings of a module of the set, as its kit gives them (Kit.Settings), with the cell's values Configure
// gave; nil for a module the set does not have.
func (s *Set) Settings(module string) *Settings {
	i := slices.IndexFunc(s.manifests, func(m Manifest) bool { return m.Name == module })
	if i < 0 {
		return nil
	}
	return &Settings{module: module, decl: slices.Clone(s.manifests[i].Settings), cell: s.cell[module]}
}

// Settings are a module's settings as it reads them at run time: typed, checked, and of the Organization of the unit. A value is
// the Organization's own when the declaration allows one and the operator gave it (read in the unit's transaction, so a change
// is seen by the next unit, with no restart), else the cell's (the server's configuration, read at start), else the default.
type Settings struct {
	module string
	decl   []Setting
	cell   map[string]string
}

// Int reads a setting of the type int.
func (s *Settings) Int(ctx context.Context, u *work.Unit, name string) (int64, error) {
	v, err := s.value(ctx, u, name, SettingInt)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(v, 10, 64)
}

// Bool reads a setting of the type bool.
func (s *Settings) Bool(ctx context.Context, u *work.Unit, name string) (bool, error) {
	v, err := s.value(ctx, u, name, SettingBool)
	return v == "true", err
}

// Text reads a setting of the type text.
func (s *Settings) Text(ctx context.Context, u *work.Unit, name string) (string, error) {
	return s.value(ctx, u, name, SettingText)
}

// value reads a setting as a value of its kept form. A setting an Organization may be given costs one statement on a unique
// index of the Organization's rows; one that is the cell's alone costs none.
func (s *Settings) value(ctx context.Context, u *work.Unit, name string, typ SettingType) (string, error) {
	if s == nil {
		return "", fmt.Errorf("%w: no settings", ErrSetting)
	}
	i := slices.IndexFunc(s.decl, func(d Setting) bool { return d.Name == name })
	switch {
	case i < 0:
		return "", fmt.Errorf("%w: module %s declares no setting %q", ErrSetting, s.module, name)
	case s.decl[i].Type != typ:
		return "", fmt.Errorf("%w: %s.%s is of the type %s, read as %s", ErrSetting, s.module, name, s.decl[i].Type, typ)
	case u.Module() != s.module:
		return "", fmt.Errorf("%w: the settings of %s are read in a unit of %q", ErrSetting, s.module, u.Module())
	}
	decl := s.decl[i]
	if decl.Organization {
		own, ok, err := work.OrganizationSetting(ctx, u, name)
		if err != nil {
			return "", err
		}
		if ok {
			kept, err := decl.parse(own)
			if err != nil {
				return "", fmt.Errorf("%w: the Organization's value of %s.%s is no longer one it takes: %w", ErrSetting, s.module, name, err)
			}
			return kept, nil
		}
	}
	if v, ok := s.cell[name]; ok {
		return v, nil
	}
	return decl.parse(decl.Default)
}

// IntIn reads an integer setting of a module for the Organization of scope, in a transaction of the kernel's (a route of a kernel part
// that works for a module's kind of item, such as the objects a Station writes, bounds its work by the module's own setting). It is
// Settings.Int for a caller that has no unit of the module: the Organization's own value if the declaration allows one and the
// operator gave it, else the cell's, else the default.
func (s *Set) IntIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, module, name string) (int64, error) {
	decl, err := s.declaration(module, name)
	if err != nil {
		return 0, err
	}
	if decl.Type != SettingInt {
		return 0, fmt.Errorf("%w: %s.%s is of the type %s, read as %s", ErrSetting, module, name, decl.Type, SettingInt)
	}
	kept := ""
	if decl.Organization {
		own, ok, oerr := tenancy.ModuleSetting(ctx, tx, scope, module, name)
		if oerr != nil {
			return 0, oerr
		}
		if ok {
			if kept, err = decl.parse(own); err != nil {
				return 0, fmt.Errorf("%w: the Organization's value of %s.%s is no longer one it takes: %w", ErrSetting, module, name, err)
			}
			return strconv.ParseInt(kept, 10, 64)
		}
	}
	if v, ok := s.cell[module][name]; ok {
		return strconv.ParseInt(v, 10, 64)
	}
	if kept, err = decl.parse(decl.Default); err != nil {
		return 0, err
	}
	return strconv.ParseInt(kept, 10, 64)
}

// ItemWrites are the objects a Station may write for each kind of item the modules declare, by the name of the kind and the name of the
// object, with the module that owns the kind.
func (s *Set) ItemWrites() map[string]map[string]ItemWrite {
	out := map[string]map[string]ItemWrite{}
	for _, m := range s.manifests {
		for _, it := range m.Items {
			for _, w := range it.Writes {
				if out[it.Kind] == nil {
					out[it.Kind] = map[string]ItemWrite{}
				}
				out[it.Kind][w.Name] = ItemWrite{Module: m.Name, Write: w}
			}
		}
	}
	return out
}

// ItemWrite is a Write with the name of the module that declared it.
type ItemWrite struct {
	Module string
	Write
}
