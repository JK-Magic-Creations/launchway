package delivery

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// The built-in tiers. An Organization may define a tier of any of these keys to give it another meaning.
const (
	TierDev        = "dev"
	TierTest       = "test"
	TierStaging    = "staging"
	TierProduction = "production"
)

// BuiltInTier is a tier that exists without being defined.
type BuiltInTier struct {
	Key, Label     string
	ProductionLike bool
}

// BuiltInTiers lists the tiers every Organization has until it defines a tier of the same key, from the most open to the most
// protected.
func BuiltInTiers() []BuiltInTier {
	return []BuiltInTier{
		{TierDev, "Development", false},
		{TierTest, "Test", false},
		{TierStaging, "Staging", false},
		{TierProduction, "Production", true},
	}
}

func builtIn(key string) (BuiltInTier, bool) {
	for _, t := range BuiltInTiers() {
		if t.Key == key {
			return t, true
		}
	}
	return BuiltInTier{}, false
}

// Tier is a tier an Organization defined.
type Tier struct {
	ID             uuid.UUID
	Key            string
	Label          string
	ProductionLike bool
	Version        int64
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// TierOf reads the tier an environment is in from its name, when nobody said: production for production, prod and live; staging for
// staging, stage, stg, preprod and uat; test for test, qa and testing; dev for everything else. The word may be the whole name or
// one part of it split by dashes.
func TierOf(name string) string {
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
		return TierProduction
	case has("staging", "stage", "stg", "preprod", "uat"):
		return TierStaging
	case has("test", "qa", "testing"):
		return TierTest
	}
	return TierDev
}
