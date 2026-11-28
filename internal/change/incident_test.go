package change

import (
	"testing"
	"time"
)

const hour = int64(time.Hour / time.Millisecond)

func TestOneChangeJustBeforeIsAStrongSuggestion(t *testing.T) {
	inc := IncidentFacts{Repository: "shop", Environment: "prod", OpenedAt: 100 * hour}
	got := Suggest(inc, []Candidate{
		{ID: "chg_near", Repository: "shop", Environment: "prod", LaunchedAt: 99 * hour},
		{ID: "chg_old", Repository: "shop", Environment: "prod", LaunchedAt: 60 * hour},
		{ID: "chg_other_env", Repository: "shop", Environment: "staging", LaunchedAt: 99 * hour},
		{ID: "chg_other_repo", Repository: "web", Environment: "prod", LaunchedAt: 99 * hour},
		{ID: "chg_after", Repository: "shop", Environment: "prod", LaunchedAt: 101 * hour},
	})
	if len(got) != 2 || got[0].ChangeID != "chg_near" || !got[0].Strong || got[0].Score < StrongScore || got[1].ChangeID != "chg_old" || got[1].Strong {
		t.Fatalf("%+v", got)
	}
}

func TestTwoChangesWithinTwoHoursAreNeverStrong(t *testing.T) {
	inc := IncidentFacts{Repository: "shop", Environment: "prod", OpenedAt: 100 * hour}
	got := Suggest(inc, []Candidate{
		{ID: "chg_a", Repository: "shop", Environment: "prod", LaunchedAt: 99 * hour},
		{ID: "chg_b", Repository: "shop", Environment: "prod", LaunchedAt: 99*hour - 1000},
	})
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	for _, s := range got {
		if s.Strong {
			t.Fatalf("a guess between two was strong: %+v", got)
		}
	}
}

func TestAFailedChangeScoresHigherAndAnOldOneNeverIsStrong(t *testing.T) {
	inc := IncidentFacts{Repository: "shop", Environment: "prod", OpenedAt: 100 * hour}
	got := Suggest(inc, []Candidate{
		{ID: "chg_day", Repository: "shop", Environment: "prod", LaunchedAt: 90 * hour},
		{ID: "chg_day_bad", Repository: "shop", Environment: "prod", LaunchedAt: 91 * hour, Failed: true},
		{ID: "chg_week", Repository: "shop", Environment: "prod", LaunchedAt: 100*hour - 6*24*hour},
		{ID: "chg_ancient", Repository: "shop", Environment: "prod", LaunchedAt: 100*hour - 30*24*hour},
	})
	if len(got) != 3 || got[0].ChangeID != "chg_day_bad" || got[1].ChangeID != "chg_day" || got[2].ChangeID != "chg_week" {
		t.Fatalf("%+v", got)
	}
	for _, s := range got {
		if s.Strong {
			t.Fatalf("a change launched hours before was strong: %+v", s)
		}
	}
}

func TestTheChangeWhoseOwnVerificationOpenedItIsLinkedAtFullScore(t *testing.T) {
	inc := IncidentFacts{Repository: "shop", Environment: "prod", DeploymentID: "dep_1", OpenedAt: 100 * hour}
	got := Suggest(inc, []Candidate{
		{ID: "chg_own", Repository: "shop", Environment: "prod", DeploymentID: "dep_1", LaunchedAt: 99 * hour},
		{ID: "chg_other", Repository: "shop", Environment: "prod", DeploymentID: "dep_0", LaunchedAt: 99*hour + 10},
	})
	if len(got) != 2 || got[0].ChangeID != "chg_own" || !got[0].Own || got[0].Score != 100 || !got[0].Strong || got[1].Own || got[1].Strong {
		t.Fatalf("%+v", got)
	}
}

func TestTimeToRestore(t *testing.T) {
	if r := TimeToRestore(nil); r.Available {
		t.Fatalf("no incidents, and still a figure: %+v", r)
	}
	min := int64(time.Minute / time.Millisecond)
	r := TimeToRestore([]int64{10 * min, 50 * min, 30 * min})
	if !r.Available || r.Incidents != 3 || r.MeanMinutes != 30 || r.MedianMinutes != 30 {
		t.Fatalf("%+v", r)
	}
	if r := TimeToRestore([]int64{10 * min, 30 * min}); r.MedianMinutes != 20 {
		t.Fatalf("%+v", r)
	}
}
