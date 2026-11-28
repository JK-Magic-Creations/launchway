package settings

import (
	"fmt"
	"slices"
	"strings"
)

// Terms are the words Launchway shows for its own concepts: the
// single words an installation renamed. They are display labels only. API
// paths, JSON fields, pipeline keys, CLI commands, configuration kind names,
// audit actions and database columns keep their plain forms, so nothing a
// script depends on is ever a label.
//
// Every word lives in ONE table, vocabulary.go; the web app receives it in the overview and
// the command line and the sentences the server builds read it through Words.
type Terms struct {
	// Set is no longer used: there is one set of words. The values "aviation" and
	// "business" an older configuration file holds are accepted and ignored.
	Set string `yaml:"set,omitempty" json:"set,omitempty"`
	// Overrides rename single terms: the key is a term (see TermKeys), the
	// value its new singular label. A key followed by _plural renames the
	// plural, for the words that have one.
	Overrides map[string]string `yaml:"overrides" json:"overrides"`
}

// legacyTermSets are the values of the retired terms.set setting, accepted and ignored.
var legacyTermSets = []string{"aviation", "business"}

// termLevels are the four level words, from the table.
func termLevels() Levels {
	l := func(key string) LevelName {
		w, _ := VocabularyWord(key)
		return LevelName{Singular: w.Word.One, Plural: w.Word.plural()}
	}
	return Levels{Installation: l("installation"), Organisation: l("organization"), Unit: l("unit"), Project: l("project")}
}

// maxTermLen is the longest label.
const maxTermLen = 40

func (t Terms) check() error {
	if t.Set != "" && !slices.Contains(legacyTermSets, t.Set) {
		return fmt.Errorf("terms.set %q: no longer used (there is one set of words); remove it", t.Set)
	}
	for k, v := range t.Overrides {
		base := strings.TrimSuffix(k, "_plural")
		if !slices.Contains(TermKeys, base) {
			return fmt.Errorf("terms.overrides: %q is not a term that can be renamed (%s; add _plural for a plural)", k, strings.Join(TermKeys, ", "))
		}
		if v == "" || len(v) > maxTermLen || strings.ContainsAny(v, "<>&\n\r\t") {
			return fmt.Errorf("terms.overrides.%s: %q: 1 to %d characters, on one line, without < > or &", k, v, maxTermLen)
		}
	}
	return nil
}

// levelsFor resolves the level names: a legacy levels entry the installation
// set, else the override, else the word.
func (t Terms) levelsFor(explicit Levels) Levels {
	d := termLevels()
	pick := func(key string, ex, def LevelName) LevelName {
		out := def
		if ex.Singular != "" {
			out.Singular = ex.Singular
			out.Plural = pluralOf(ex.Singular)
		}
		if ex.Plural != "" {
			out.Plural = ex.Plural
		}
		if v := t.Overrides[key]; v != "" {
			out.Singular = v
			out.Plural = pluralOf(v)
		}
		if v := t.Overrides[key+"_plural"]; v != "" {
			out.Plural = v
		}
		return out
	}
	return Levels{
		Installation: pick("installation", explicit.Installation, d.Installation),
		Organisation: pick("organization", explicit.Organisation, d.Organisation),
		Unit:         pick("unit", explicit.Unit, d.Unit),
		Project:      pick("project", explicit.Project, d.Project),
	}
}

func pluralOf(s string) string {
	l := strings.ToLower(s)
	switch {
	case strings.HasSuffix(l, "y") && len(l) > 1 && !strings.ContainsRune("aeiou", rune(l[len(l)-2])):
		return s[:len(s)-1] + "ies"
	case strings.HasSuffix(l, "s"), strings.HasSuffix(l, "x"), strings.HasSuffix(l, "ch"), strings.HasSuffix(l, "sh"):
		return s + "es"
	}
	return s + "s"
}

// normal fills an empty map, so the overview always carries one.
func (t Terms) normal() Terms {
	t.Set = ""
	if t.Overrides == nil {
		t.Overrides = map[string]string{}
	}
	return t
}
