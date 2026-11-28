// Command launchway-load drives a Launchway server with fake Stations and a
// stream of runs, and reports what the server did with them. See
// docs/development/load-testing.md.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jk-magic-creations/launchway/test/load"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "launchway-load:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	presets := load.Presets()
	names := make([]string, 0, len(presets))
	for n := range presets {
		names = append(names, n)
	}
	sort.Strings(names)

	fs := flag.NewFlagSet("launchway-load", flag.ContinueOnError)
	scenario := fs.String("scenario", "burst", "one of: "+strings.Join(names, ", "))
	server := fs.String("server", "", "base URL of the server under test (not needed with --spawn)")
	token := fs.String("api-token", os.Getenv("LAUNCHWAY_LOAD_TOKEN"), "API token, if the server has sign-in (or LAUNCHWAY_LOAD_TOKEN)")
	project := fs.String("project", "load", "the project to start runs of; its pipeline needs steps step1, step2, ... as `make load-local` makes (see the guide)")
	ref := fs.String("ref", "main", "the branch to start runs at")
	stationToken := fs.String("station-token", os.Getenv("LAUNCHWAY_RUNNER_TOKEN"), "the shared Station token; empty makes Stations enrol with a join token")
	metrics := fs.String("metrics-url", "", "the server's metrics endpoint, such as http://127.0.0.1:9102/metrics")
	metricsToken := fs.String("metrics-token", os.Getenv("LAUNCHWAY_METRICS_TOKEN"), "bearer token of the metrics endpoint")
	pid := fs.Int("server-pid", 0, "process ID of a server on this machine, to measure its CPU and memory")
	spawn := fs.String("spawn", "", "path of a launchway executable: start a local server with it, on a temporary directory")
	postgres := fs.String("postgres", "", "with --spawn, a postgres:// address for the server's database; default SQLite")
	out := fs.String("out", "", "directory for report.json and summary.txt; default the current directory")
	startConc := fs.Int("start-concurrency", 64, "the most requests to start runs in flight at once")

	s := presets["burst"]
	fs.IntVar(&s.Stations, "stations", s.Stations, "fake Stations")
	fs.IntVar(&s.Runs, "runs", s.Runs, "runs to start (steady: at most; 0 no limit)")
	fs.IntVar(&s.Steps, "steps", s.Steps, "steps in the pipeline")
	fs.Float64Var(&s.Rate, "rate", s.Rate, "runs started per second; 0 starts them all at once")
	fs.IntVar(&s.Lines, "lines", s.Lines, "log lines per second from each running step")
	fs.DurationVar(&s.StepTime, "step-duration", s.StepTime, "how long a step runs")
	fs.DurationVar(&s.Duration, "duration", s.Duration, "idle-stations and steady: how long to hold the load")
	fs.DurationVar(&s.PollWait, "poll-wait", s.PollWait, "how long a lease call waits at the server")
	fs.DurationVar(&s.Timeout, "timeout", s.Timeout, "the longest to wait for runs to finish after the last start")
	fs.IntVar(&s.Images, "images", s.Images, "different images the steps use (0 or 1: one)")
	fs.DurationVar(&s.WarmEvery, "warm-every", s.WarmEvery, "how often each Station asks which images to keep ready (0: never; a Station with warm.images on asks every 30s)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	base, ok := presets[*scenario]
	if !ok {
		return fmt.Errorf("unknown scenario %q; the scenarios are %s", *scenario, strings.Join(names, ", "))
	}
	// A flag that was given replaces the scenario's value; the others keep it.
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	sc := base
	apply := func(name string, f func()) {
		if set[name] {
			f()
		}
	}
	apply("stations", func() { sc.Stations = s.Stations })
	apply("runs", func() { sc.Runs = s.Runs })
	apply("steps", func() { sc.Steps = s.Steps })
	apply("rate", func() { sc.Rate = s.Rate })
	apply("lines", func() { sc.Lines = s.Lines })
	apply("step-duration", func() { sc.StepTime = s.StepTime })
	apply("duration", func() { sc.Duration = s.Duration })
	apply("poll-wait", func() { sc.PollWait = s.PollWait })
	apply("timeout", func() { sc.Timeout = s.Timeout })
	apply("images", func() { sc.Images = s.Images })
	apply("warm-every", func() { sc.WarmEvery = s.WarmEvery })
	if err := sc.Validate(); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	opts := load.Options{Scenario: sc, Server: *server, Token: *token, Project: *project, Ref: *ref, StationToken: *stationToken,
		MetricsURL: *metrics, MetricsToken: *metricsToken, ServerPID: *pid, StartConcurrency: *startConc}
	if *spawn != "" {
		dir, err := os.MkdirTemp("", "launchway-load-server-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		bin, err := filepath.Abs(*spawn)
		if err != nil {
			return err
		}
		ls, err := load.Spawn(ctx, load.SpawnOptions{Binary: bin, Dir: dir, Pipeline: sc.Pipeline(), Postgres: *postgres})
		if err != nil {
			return err
		}
		defer ls.Close()
		opts.Server, opts.MetricsURL, opts.ServerPID, opts.Project, opts.Database = ls.URL, ls.MetricsURL, ls.PID, ls.Project, ls.Database
		opts.StationToken = "" // the local server makes its own Station token; Stations enrol instead
	}
	if opts.Server == "" {
		return fmt.Errorf("give --server, or --spawn with a launchway executable")
	}

	rep, err := load.Run(ctx, opts)
	if err != nil {
		return err
	}
	if err := writeReport(*out, rep); err != nil {
		return err
	}
	rep.Summary(os.Stdout)
	return nil
}

func writeReport(dir string, rep *load.Report) error {
	if dir == "" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	b, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "report.json"), append(b, '\n'), 0o640); err != nil {
		return err
	}
	f, err := os.Create(filepath.Join(dir, "summary.txt"))
	if err != nil {
		return err
	}
	defer f.Close()
	rep.Summary(f)
	return nil
}
