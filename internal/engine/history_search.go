package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// Searching the logs of many runs at once, within bounds: a time window, a number of runs and a number of matches. The
// lines are handed to the caller as they are found, so a long search never builds its whole answer.

// Bounds of a cross-run log search.
const (
	DefaultSearchWindow = 7 * 24 * time.Hour
	MaxSearchWindow     = 30 * 24 * time.Hour
	DefaultSearchRuns   = 50
	MaxSearchRuns       = 200
	DefaultSearchHits   = 200
	MaxSearchHits       = 1000
	perRunHits          = 100
	// maxSearchBytes and maxSearchTime end a search however few matches it has: the text it hands out, and how long it
	// looks.
	maxSearchBytes = 4 << 20
	maxSearchTime  = 30 * time.Second
)

// LogSearch says what to look for and where.
type LogSearch struct {
	Query        string
	Project      string
	Branch       string
	Window       time.Duration // how far back runs were created; default 7 days, at most 30
	MaxRuns      int           // how many of the newest runs in the window are searched; default 50, at most 200
	MaxMatches   int           // default 200, at most 1000
	OnlyProjects []string      // the Flights the caller may read; nil is all of them
}

// LogHit is one matching line.
type LogHit struct {
	Run     string `json:"run"`
	Project string `json:"project"`
	Number  int    `json:"number"`
	Step    string `json:"step"`
	Attempt int    `json:"attempt"`
	Seq     int64  `json:"seq"`
	At      int64  `json:"at"`
	Stream  string `json:"stream"`
	Text    string `json:"text"`
}

// LogSearchResult says how far a search went.
type LogSearchResult struct {
	Runs      int  `json:"runs_searched"`
	Matches   int  `json:"matches"`
	Truncated bool `json:"truncated"` // it stopped at a bound: more may match
}

// SearchLogs searches the logs of the newest runs in the window and calls fn with each matching line.
func (e *Engine) SearchLogs(ctx context.Context, s LogSearch, fn func(LogHit) error) (LogSearchResult, error) {
	var res LogSearchResult
	s.Query = strings.TrimSpace(s.Query)
	if len(s.Query) < 2 || len(s.Query) > 200 {
		return res, fmt.Errorf("%w: the search text is from 2 to 200 bytes", ErrInvalid)
	}
	if s.Window <= 0 {
		s.Window = DefaultSearchWindow
	}
	s.Window = min(s.Window, MaxSearchWindow)
	if s.MaxRuns <= 0 {
		s.MaxRuns = DefaultSearchRuns
	}
	s.MaxRuns = min(s.MaxRuns, MaxSearchRuns)
	if s.MaxMatches <= 0 {
		s.MaxMatches = DefaultSearchHits
	}
	s.MaxMatches = min(s.MaxMatches, MaxSearchHits)
	ctx, cancel := context.WithTimeout(ctx, maxSearchTime)
	defer cancel()
	bytes := 0
	runs, err := e.ListRuns(RunFilter{Project: s.Project, Branch: s.Branch, OnlyProjects: s.OnlyProjects, Limit: s.MaxRuns,
		From: e.now().Add(-s.Window).UnixMilli()})
	if err != nil {
		return res, err
	}
	for _, r := range runs {
		if err := ctx.Err(); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				res.Truncated = true
				return res, nil
			}
			return res, err
		}
		res.Runs++
		err := store.SearchRunLogs(ctx, e.Database(), r.ID, s.Query, min(perRunHits, s.MaxMatches-res.Matches), func(l store.BundleLog) error {
			res.Matches++
			if bytes += len(l.Text); bytes > maxSearchBytes {
				res.Truncated = true
				return errSearchFull
			}
			return fn(LogHit{Run: r.ID, Project: r.Project, Number: r.Number, Step: l.Step, Attempt: l.Attempt, Seq: l.Seq, At: l.At,
				Stream: l.Stream, Text: l.Text})
		})
		if errors.Is(err, errSearchFull) {
			return res, nil
		}
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				res.Truncated = true
				return res, nil
			}
			return res, err
		}
		if res.Matches >= s.MaxMatches {
			res.Truncated = true
			break
		}
	}
	if len(runs) >= s.MaxRuns {
		res.Truncated = true
	}
	return res, nil
}

var errSearchFull = errors.New("the search holds as much text as it hands out")
