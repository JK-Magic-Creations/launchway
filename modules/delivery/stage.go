package delivery

import (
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

// StageOf reads the tier an environment is in from its name, when nobody said: production for production, prod and live; staging for
// staging, stage, stg, preprod and uat; test for test, qa and testing; dev for everything else. The word may be the whole name or
// one part of it split by dashes.
func StageOf(name string) string {
	n := strings.ToLower(name)
	has := func(words ...string) bool {
		for _, w := range words {
			if n == w || strings.HasPrefix(n, w+"-") || strings.HasSuffix(n, "-"+w) || strings.Contains(n, "-"+w+"-") {
				return true
			}
		}
		return false
	}
	switch {
	case has("production", "prod", "live"):
		return StageProduction
	case has("staging", "stage", "stg", "preprod", "uat"):
		return StageStaging
	case has("test", "qa", "testing"):
		return StageTest
	}
	return StageDev
}
