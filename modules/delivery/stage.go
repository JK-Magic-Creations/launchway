package delivery

import (
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// The built-in tiers. An Organization may define a tier of any of these keys to give it another meaning.
const (
	StageDev        = "dev"
	StageTest       = "test"
	StageStaging    = "staging"
	StageProduction = "production"
)

// BuiltInStage is a tier that exists without being defined.
type BuiltInStage struct {
	Key, Label     string
	ProductionLike bool
}

// BuiltInStages lists the tiers every Organization has until it defines a tier of the same key, from the most open to the most
// protected.
func BuiltInStages() []BuiltInStage {
	return []BuiltInStage{
		{StageDev, "Development", false},
		{StageTest, "Test", false},
		{StageStaging, "Staging", false},
		{StageProduction, "Production", true},
	}
}

func builtIn(key string) (BuiltInStage, bool) {
	for _, t := range BuiltInStages() {
		if t.Key == key {
			return t, true
		}
	}
	return BuiltInStage{}, false
}

// Stage is a tier an Organization defined: a name it chose with the one meaning that matters, production-like or not.
type Stage struct {
	ID             uuid.UUID
	Key            string
	Label          string
	ProductionLike bool
	Version        int64
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// stageWords are the words of a name that say its tier, from the most protected tier to the least. A word may carry digits after it
// (prod2, production3).
func stageWords() []struct {
	key   string
	words []string
} {
	return []struct {
		key   string
		words []string
	}{
		{StageProduction, []string{"production", "prod", "prd", "live"}},
		{StageStaging, []string{"staging", "stage", "stg", "preprod", "uat"}},
		{StageTest, []string{"test", "testing", "tst", "qa"}},
		{StageDev, []string{"dev", "devel", "develop", "development", "sandbox", "local"}},
	}
}

// nameParts splits a name into its words: on dash, dot and underscore, in lower case, with the digits at the end of a word dropped.
func nameParts(name string) []string {
	parts := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return r == '-' || r == '.' || r == '_' })
	for i, p := range parts {
		parts[i] = strings.TrimRight(p, "0123456789")
	}
	return parts
}

// StageGuess reads the tier an environment is in from its name, when nobody said. The name is split on dash, dot and underscore, the
// digits at the end of a part are ignored, and the most protected tier any part names wins (a part that starts with prod, prd, production or live is production too, as in prodeu; prod, prd, production and live are
// production; staging, stage, stg, preprod and uat are staging; test, testing, tst and qa are test; dev, development and sandbox are
// dev). known is false when no part names a tier: the guess is then production, so that a name nobody can read is never taken to be
// less protected than it is, until a person sets its tier.
func StageGuess(name string) (key string, known bool) {
	parts := nameParts(name)
	for i, group := range stageWords() {
		for _, p := range parts {
			// The words of production also match as the start of a part (prodeu, prod1a): reading too much as production is safe.
			if slices.Contains(group.words, p) || (i == 0 && startsWithAny(p, group.words)) {
				return group.key, true
			}
		}
	}
	return StageProduction, false
}

func startsWithAny(p string, words []string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return strings.HasPrefix(p, w) })
}

// StageOf is the tier StageGuess reads from the name.
func StageOf(name string) string {
	key, _ := StageGuess(name)
	return key
}
