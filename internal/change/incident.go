package change

import (
	"fmt"
	"sort"
	"time"
)

// Which change probably caused an incident (docs/guide/incidents.md). The link is a suggestion with a score, never silent: a
// guess by time alone is unreliable, so a person confirms it, unless the Organization has turned on confirming a strong one
// by itself. A change that was found by the incident's own verification or watch is linked at full score.

// The reach of a guess.
const (
	// StrongWithin is how close in time a change must be for a link to be strong: one candidate, on the same Repository, in the
	// same Environment, launched within this long before the incident opened.
	StrongWithin = 2 * time.Hour
	// CandidatesWithin is how far back a change is looked at at all.
	CandidatesWithin = 7 * 24 * time.Hour
	// StrongScore is the least score a strong link has.
	StrongScore = 80
)

// IncidentFacts are what is known of an incident when its cause is looked for.
type IncidentFacts struct {
	Repository   string
	Environment  string
	DeploymentID string // the Launch whose own verification or watch opened it, if one did
	OpenedAt     int64  // Unix milliseconds
}

// Candidate is a change that might have caused it.
type Candidate struct {
	ID           string
	Repository   string
	Environment  string
	DeploymentID string
	LaunchedAt   int64 // Unix milliseconds
	Failed       bool  // its verification failed, a watch found a fault, or it was rolled back
}

// Suggestion is a candidate with its score.
type Suggestion struct {
	ChangeID string `json:"change_id"`
	Score    int    `json:"score"`
	Strong   bool   `json:"strong"`
	Own      bool   `json:"own"` // the incident was opened by this change's own verification or watch
	Reason   string `json:"reason"`
}

// Suggest scores the candidates that could have caused the incident: on the same Repository, in the same Environment, launched
// before it opened and not more than a week before. Closer in time scores higher, and a change that already looks bad scores
// higher. A change whose own verification or watch opened the incident is linked at full score. At most one is strong: the
// only candidate within two hours.
func Suggest(inc IncidentFacts, cands []Candidate) []Suggestion {
	var out []Suggestion
	for _, c := range cands {
		if c.Repository != inc.Repository || c.Environment != inc.Environment || c.LaunchedAt > inc.OpenedAt {
			continue
		}
		age := time.Duration(inc.OpenedAt-c.LaunchedAt) * time.Millisecond
		if inc.DeploymentID != "" && c.DeploymentID == inc.DeploymentID {
			out = append(out, Suggestion{ChangeID: c.ID, Score: 100, Strong: true, Own: true, Reason: "its own verification or watch opened this incident"})
			continue
		}
		if age > CandidatesWithin {
			continue
		}
		score, why := 40, "the same Repository and Environment, launched before the incident"
		switch {
		case age <= StrongWithin:
			score, why = score+40, fmt.Sprintf("launched %s before it opened", age.Round(time.Minute))
		case age <= 24*time.Hour:
			score += 20
			why += fmt.Sprintf(", %s earlier", age.Round(time.Minute))
		default:
			score += 5
			why += fmt.Sprintf(", %s earlier", age.Round(time.Hour))
		}
		if c.Failed {
			score += 15
			why += "; it already looked bad (a failed verification, a fault found, or a rollback)"
		}
		out = append(out, Suggestion{ChangeID: c.ID, Score: min(score, 99), Reason: why})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].ChangeID < out[j].ChangeID
	})
	// Strong: exactly one candidate within two hours, and it scores high enough.
	near := 0
	for _, c := range cands {
		if c.Repository == inc.Repository && c.Environment == inc.Environment && c.LaunchedAt <= inc.OpenedAt &&
			time.Duration(inc.OpenedAt-c.LaunchedAt)*time.Millisecond <= StrongWithin {
			near++
		}
	}
	for i := range out {
		if !out[i].Own && out[i].Score >= StrongScore && near == 1 {
			out[i].Strong = true
		}
	}
	return out
}

// Restore is the time to restore of a set of resolved incidents.
type Restore struct {
	Incidents     int     `json:"incidents"`
	MeanMinutes   float64 `json:"mean_minutes"`
	MedianMinutes float64 `json:"median_minutes"`
	Available     bool    `json:"available"`
}

// TimeToRestore works the mean and the median out from how long each resolved incident took, in milliseconds. With none it
// says there is no figure rather than a good one.
func TimeToRestore(durations []int64) Restore {
	if len(durations) == 0 {
		return Restore{}
	}
	ds := append([]int64(nil), durations...)
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	var sum int64
	for _, d := range ds {
		sum += d
	}
	mid := float64(ds[len(ds)/2])
	if len(ds)%2 == 0 {
		mid = float64(ds[len(ds)/2-1]+ds[len(ds)/2]) / 2
	}
	const minute = float64(60 * 1000)
	return Restore{Incidents: len(ds), MeanMinutes: float64(sum) / float64(len(ds)) / minute, MedianMinutes: mid / minute, Available: true}
}
