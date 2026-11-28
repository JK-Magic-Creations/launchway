package load

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/runner"
)

// Station is a fake Station: it leases steps, starts them, heartbeats, sends
// log lines and finishes them as succeeded, and executes nothing. It makes
// the calls the real Station makes, in the same order, with the same client.
type Station struct {
	Info    engine.RunnerInfo
	Client  *runner.Client
	Scn     Scenario
	Tracker *Tracker
}

// Loop asks for work until ctx ends.
func (s *Station) Loop(ctx context.Context) {
	if s.Scn.WarmEvery > 0 {
		go s.warm(ctx)
	}
	for ctx.Err() == nil {
		job, err := s.Client.Lease(ctx, s.Info, s.Scn.PollWait)
		if err != nil {
			select {
			case <-ctx.Done():
			case <-time.After(time.Second): // as the real Station, wait a little after an error
			}
			continue
		}
		if job != nil {
			s.work(ctx, job)
		}
	}
}

// work carries out one leased step.
func (s *Station) work(ctx context.Context, job *engine.Job) {
	s.Tracker.Leased(job.RunID, time.Now())
	cancelled, err := s.Client.Start(ctx, job.LeaseID)
	if errors.Is(err, runner.ErrLeaseLost) {
		s.Tracker.LeaseLost.Add(1)
		return
	}
	if err != nil {
		s.Tracker.StepFailures.Add(1)
		return
	}
	beat := time.Second
	if b := job.Beat.D(); b > 0 {
		beat = max(b, time.Second)
	} else if t := job.LeaseTTL.D() / 3; t > beat {
		beat = t
	}
	hb := time.NewTicker(beat)
	flush := time.NewTicker(150 * time.Millisecond) // the real Station's flush interval
	defer hb.Stop()
	defer flush.Stop()
	started := time.Now()
	end := started.Add(s.Scn.StepTime)
	done := time.NewTimer(s.Scn.StepTime)
	defer done.Stop()
	sent := 0
	send := func(upTo time.Time) error {
		want := int(upTo.Sub(started).Seconds() * float64(s.Scn.Lines))
		for sent < want {
			n := min(want-sent, engine.MaxLogBatch)
			if err := s.sendLines(ctx, job, sent, n); err != nil {
				return err
			}
			sent += n
		}
		return nil
	}
running:
	for !cancelled {
		select {
		case <-ctx.Done():
			return
		case <-hb.C:
			c, err := s.Client.Heartbeat(ctx, job.LeaseID)
			if errors.Is(err, runner.ErrLeaseLost) {
				s.Tracker.LeaseLost.Add(1)
				return
			}
			cancelled = cancelled || c
		case now := <-flush.C:
			if err := send(now); errors.Is(err, runner.ErrLeaseLost) {
				s.Tracker.LeaseLost.Add(1)
				return
			}
		case <-done.C:
			break running
		}
	}
	_ = send(end)
	zero := 0
	res := engine.Result{Outcome: "succeeded", ExitCode: &zero}
	if cancelled {
		res = engine.Result{Outcome: "canceled"}
	}
	if err := s.Client.Finish(ctx, job.LeaseID, res); err != nil {
		if errors.Is(err, runner.ErrLeaseLost) {
			s.Tracker.LeaseLost.Add(1)
		} else {
			s.Tracker.StepFailures.Add(1)
		}
		return
	}
	s.Tracker.Finished(job.RunID, time.Now())
}

// sendLines sends n lines that follow the first offset lines of the step.
func (s *Station) sendLines(ctx context.Context, job *engine.Job, offset, n int) error {
	lines := make([]engine.LogLine, n)
	now := time.Now().UnixMilli()
	for i := range lines {
		lines[i] = engine.LogLine{At: now, Stream: "stdout",
			Text: fmt.Sprintf("%s step %s line %d %s", job.RunID, job.StepID, offset+i+1, strings.Repeat("x", 40))}
	}
	start := time.Now()
	err := s.Client.LogsAt(ctx, job.LeaseID, offset, lines)
	s.Tracker.LogBatch.Add(time.Since(start))
	if err == nil {
		s.Tracker.LinesSent.Add(int64(n))
	}
	return err
}

// newClient makes a Station's client: the recorder counts what it sends.
func newClient(server string, hc *http.Client) *runner.Client {
	c := runner.NewClient(server, "")
	c.HTTP = hc
	return c
}

// warm asks for the images to keep ready, as a Station with warm.images on does, the recorder times the call.
func (s *Station) warm(ctx context.Context) {
	for {
		_, _ = s.Client.WarmImages(ctx, s.Info, 20) // the recorder times the call: it shows as v1/warm in the report
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.Scn.WarmEvery):
		}
	}
}
