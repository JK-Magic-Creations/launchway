package api

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
)

// lines is a log handler that keeps each line's message and attributes.
type lines struct {
	mu   *sync.Mutex
	kept *[]map[string]any
}

func (lines) Enabled(context.Context, slog.Level) bool { return true }

func (l lines) Handle(_ context.Context, r slog.Record) error {
	attrs := map[string]any{"level": r.Level}
	r.Attrs(func(a slog.Attr) bool { attrs[a.Key] = a.Value.Any(); return true })
	l.mu.Lock()
	defer l.mu.Unlock()
	*l.kept = append(*l.kept, attrs)
	return nil
}

func (l lines) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l lines) WithGroup(string) slog.Handler      { return l }

// Denials that are in no entry, dropped or refused, are counted and reported in one log line, not one line each; a report with
// nothing lost writes nothing.
func TestDenialsThatAreLostAreCountedAndReportedOnceAMinute(t *testing.T) {
	var mu sync.Mutex
	var kept []map[string]any
	d := &denials{cfg: Config{Logger: slog.New(lines{mu: &mu, kept: &kept}), Metrics: noMetrics{}}, queue: make(chan denial)}
	d.offer(denial{})
	refused := errors.New("the recorder refused")
	d.result(refused, DenialRecorded)
	d.result(refused, DenialRecorded)
	d.reportLost(t.Context())
	d.reportLost(t.Context())
	mu.Lock()
	defer mu.Unlock()
	if len(kept) != 1 || kept[0]["level"] != slog.LevelError || kept[0]["dropped"] != int64(1) || kept[0]["failed"] != int64(2) {
		t.Errorf("the lines logged: %v", kept)
	}
}
