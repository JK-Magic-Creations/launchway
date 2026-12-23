package agent

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// errNoLog is what a runtime says about the output of a service it kept none of.
var errNoLog = errors.New("no log")

// fakeServices answers for the services of a step as a test says.
type fakeServices struct {
	exec   func(ctx context.Context, service string, inside bool, command []string) (int, string, error)
	ended  map[string]string
	tail   map[string]string
	checks int
}

func (f *fakeServices) Check(ctx context.Context, service string, inside bool, command []string) (int, string, error) {
	f.checks++
	return f.exec(ctx, service, inside, command)
}

func (f *fakeServices) Ended(_ context.Context, service string) (bool, string, error) {
	how, over := f.ended[service]
	return over, how, nil
}

func (f *fakeServices) Tail(_ context.Context, service string, _ int) (string, error) {
	if text, ok := f.tail[service]; ok {
		return text, nil
	}
	return "", errNoLog
}

// sockets is a table as /proc/net/tcp has it: 5432 listens, and 6379 is the far end of a connection and a port in another state.
const sockets = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:1538 00000000:0000 0A 00000000:00000000 00:00000000 00000000    70        0 1 1 0 100 0 0 10 0
   1: 0100007F:D431 0100007F:18EB 01 00000000:00000000 00:00000000 00000000    70        0 2 1 0 100 0 0 10 0
   2: 0100007F:18EB 0100007F:D431 01 00000000:00000000 00:00000000 00000000    70        0 3 1 0 100 0 0 10 0
`

func TestAPortIsReadyOnlyWhenSomethingListensOnIt(t *testing.T) {
	for port, want := range map[int]bool{5432: true, 6379: false, 1538: false, 80: false} {
		if got := listens(sockets, port); got != want {
			t.Errorf("port %d: %v, want %v", port, got, want)
		}
	}
	v6 := "  sl  local_address remote_address st\n   0: 00000000000000000000000000000000:1F90 00000000000000000000000000000000:0000 0A 0\n"
	if !listens(v6, 8080) {
		t.Error("a port that listens on IPv6 only does not count")
	}
}

// A step waits for each of its services: a check that fails is made again after its pause, and the log says when each is ready.
func TestAStepWaitsUntilItsServicesAreReady(t *testing.T) {
	var log bytes.Buffer
	var err error
	var took time.Duration
	on := &fakeServices{}
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		on.exec = func(_ context.Context, service string, inside bool, command []string) (int, string, error) {
			if inside != (service == "db") {
				t.Errorf("the check of %s ran inside its container: %v", service, inside)
			}
			if service == "db" {
				if !slices.Equal(command, []string{"sh", "-c", "pg_isready"}) {
					t.Errorf("command %q", command)
				}
				if time.Since(began) < 9*time.Second {
					return 2, "starting", nil
				}
				return 0, "", nil
			}
			return 1, sockets, nil // cat ends with 1 when there is no IPv6, having written the table
		}
		err = AwaitServices(t.Context(), &log, []Service{
			{Name: "db", Ready: &Ready{Run: "pg_isready", Every: 3 * time.Second, Within: time.Minute}},
			{Name: "queue", Ready: &Ready{TCP: 5432, Every: time.Second, Within: time.Second}},
			{Name: "plain"},
		}, on)
		took = time.Since(began)
	})
	if err != nil || took != 9*time.Second || on.checks != 5 {
		t.Fatalf("%v after %s and %d checks: want ready after 9s and 5", err, took, on.checks)
	}
	for _, want := range []string{"service db is ready (its check exits 0)", "service queue is ready (it listens on port 5432)", "service plain is ready (it runs)"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the log lacks %q:\n%s", want, log.String())
		}
	}
}

// A service that is not ready in its time, or that ends first, is why the step does not run: the error says what was waited for, and the
// log has the service's last lines.
func TestAServiceThatDoesNotStartIsSaidWithItsLastLines(t *testing.T) {
	for name, c := range map[string]struct {
		ended map[string]string
		ready *Ready
		want  string
		after time.Duration
	}{
		"not in time":           {nil, &Ready{TCP: 80, Every: 2 * time.Second, Within: 7 * time.Second}, "was not ready within 7s (it listens on port 80): the last check said: nothing listens on port 80", 7 * time.Second},
		"a check that hangs":    {nil, &Ready{Run: "hang", Every: 2 * time.Second, Within: 5 * time.Second}, "was not ready within 5s", 10 * time.Second},
		"ended, with a check":   {map[string]string{"db": "exit 1"}, &Ready{TCP: 80, Every: time.Second, Within: time.Minute}, "ended before it was ready (exit 1)", 0},
		"ended, with no check":  {map[string]string{"db": "exit 3"}, nil, "ended before it was ready (exit 3)", 0},
		"http without programs": {nil, &Ready{HTTP: 80, Path: "/", Every: time.Second, Within: 2 * time.Second}, "neither curl nor wget", 2 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			var log bytes.Buffer
			var err error
			var took time.Duration
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				on := &fakeServices{ended: c.ended, tail: map[string]string{"db": "first\nno space left\n"},
					exec: func(ctx context.Context, _ string, _ bool, command []string) (int, string, error) {
						switch {
						case slices.Contains(command, "hang"):
							<-ctx.Done()
							return 0, "", ctx.Err()
						case command[0] == "sh":
							return 4, "the image has neither curl nor wget", nil
						}
						return 0, sockets, nil
					}}
				err = AwaitServices(t.Context(), &log, []Service{{Name: "db", Ready: c.ready}}, on)
				took = time.Since(began)
			})
			var not *ServiceError
			if !errors.Is(err, ErrService) || !errors.As(err, &not) || not.Service != "db" || !strings.Contains(not.Why, c.want) {
				t.Fatalf("%v: want %q", err, c.want)
			}
			if took != c.after {
				t.Errorf("said after %s, want %s", took, c.after)
			}
			if log.String() != "db | first\ndb | no space left\n" {
				t.Errorf("log %q", log.String())
			}
		})
	}
}

// A stop of the step ends the wait for its services at once, and is not a service that failed.
func TestAStopEndsTheWaitForServices(t *testing.T) {
	var err error
	var took time.Duration
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithTimeout(t.Context(), 4*time.Second)
		defer stop()
		began := time.Now()
		on := &fakeServices{exec: func(context.Context, string, bool, []string) (int, string, error) { return 1, "", nil }}
		err = AwaitServices(ctx, &bytes.Buffer{}, []Service{{Name: "db", Ready: &Ready{Run: "x", Every: time.Minute, Within: time.Hour}}}, on)
		took = time.Since(began)
	})
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrService) || took != 4*time.Second {
		t.Fatalf("%v after %s", err, took)
	}
}

// The log of a step that failed says what each service did, and an output that cannot be read is said, and why is
// lost output, which changes no result.
func TestAFailedStepSaysWhatItsServicesDid(t *testing.T) {
	on := &fakeServices{ended: map[string]string{"queue": "exit 137"}, tail: map[string]string{"db": "ready\nduplicate key\n"}}
	var log bytes.Buffer
	if err := SayAfter(t.Context(), &log, []Service{{Name: "db"}, {Name: "queue"}}, on, Outcome{Exit: 1}); !errors.Is(err, ErrOutput) || !errors.Is(err, errNoLog) {
		t.Fatal(err)
	}
	const want = `service db still ran when the step failed
db | ready
db | duplicate key
service queue had ended (exit 137) when the step failed
queue | its output could not be read
`
	if log.String() != want {
		t.Errorf("got\n%s\nwant\n%s", log.String(), want)
	}
}

// A step that asks for more than the operator allows is refused with the flag that allows it, and one at the limit is not.
func TestAStepIsHeldToTheMostTheOperatorAllows(t *testing.T) {
	most := Most{MemoryBytes: 1 << 30, CPUMillis: 2000, ServicesMemoryBytes: 1 << 30}
	for name, c := range map[string]struct {
		most Most
		step Step
		want string
	}{
		"nothing asked":            {most, Step{}, ""},
		"at the limit":             {most, Step{Size: Size{MemoryBytes: 1 << 30, CPUMillis: 1200}, Services: []Service{{CPUMillis: 750}, {}}}, ""},
		"memory":                   {most, Step{Size: Size{MemoryBytes: 1<<30 + 1<<20}}, "1025 MiB of memory, and the most is 1024 MiB (--step-memory-max-mib)"},
		"a memory limit":           {most, Step{Size: Size{MemoryBytes: 1, MemoryLimitBytes: 2 << 30}}, "--step-memory-max-mib"},
		"CPUs":                     {most, Step{Size: Size{CPUMillis: 2001}}, "2.001 CPUs, and the most is 2 (--step-cpus-max)"},
		"a CPU limit":              {most, Step{Size: Size{CPUMillis: 1, CPULimitMillis: 4000}}, "--step-cpus-max"},
		"services together":        {most, Step{Services: []Service{{}, {}, {}}}, "more than 1024 MiB of memory together (--services-memory-mib); one that does not say has 512 MiB"},
		"a service's memory":       {most, Step{Services: []Service{{MemoryBytes: 2 << 30}}}, "--services-memory-mib"},
		"a service's CPUs":         {most, Step{Services: []Service{{Name: "db", CPUMillis: 3000}}}, "ask for 3 CPUs together, and the most is 2 for all of them"},
		"CPUs together":            {most, Step{Size: Size{CPUMillis: 1000}, Services: []Service{{CPUMillis: 1001}}}, "ask for 2.001 CPUs together"},
		"none left for a service":  {most, Step{Size: Size{CPUMillis: 2000}, Services: []Service{{}}}, "with something left for each that asks for none (--step-cpus-max)"},
		"none left for the step":   {most, Step{Services: []Service{{CPUMillis: 2000}}}, "ask for 2 CPUs together"},
		"a Station of no services": {Most{ServicesMemoryBytes: -1}, Step{Services: []Service{{}}}, "it runs no services"},
	} {
		var much *TooLargeError
		err := c.most.Admit(c.step)
		if c.want == "" && err != nil || c.want != "" && (!errors.Is(err, ErrTooLarge) || !errors.As(err, &much) || !strings.Contains(much.Why, c.want)) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

// A step and its services never have more than the most together: what each names, it gets, and the rest is divided between the others.
func TestAStepAndItsServicesShareTheCPUs(t *testing.T) {
	for name, c := range map[string]struct {
		most, standard int64
		step           Step
		want           Share
	}{
		"no service":                    {4000, 2000, Step{}, Share{2000, []int64{}}},
		"nobody names any":              {2000, 2000, Step{Services: []Service{{}, {}}}, Share{1000, []int64{500, 500}}},
		"many services":                 {2000, 2000, Step{Services: make([]Service, 10)}, Share{1000, []int64{100, 100, 100, 100, 100, 100, 100, 100, 100, 100}}},
		"room for all":                  {8000, 2000, Step{Services: []Service{{}, {CPUMillis: 3000}}}, Share{2000, []int64{500, 3000}}},
		"the step names all but a rest": {2000, 1000, Step{Size: Size{CPUMillis: 100, CPULimitMillis: 1800}, Services: []Service{{}}}, Share{1800, []int64{200}}},
		"the service names its own":     {2000, 2000, Step{Services: []Service{{CPUMillis: 1500}}}, Share{500, []int64{1500}}},
	} {
		if got := (Most{CPUMillis: c.most}).Share(c.step, c.standard); got.Step != c.want.Step || !slices.Equal(got.Services, c.want.Services) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

// The images of the services are pulled and run at their digests, and the head of the log names them.
func TestAStepsServicesRunAtTheirDigests(t *testing.T) {
	ex := newFakeExecutor()
	h := stepHandler(t, ex)
	h.Plan = func(Work) (Step, error) {
		return Step{Image: "registry.example/tool:1", Commands: []string{"true"}, Services: []Service{{Name: "db", Image: "registry.example/postgres:17"}}}, nil
	}
	w := work()
	if _, err := h.Handle(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	ran := ex.steps[0]
	if len(ran.Services) != 1 || !strings.HasPrefix(ran.Services[0].Image, "registry.example/postgres@sha256:abc") {
		t.Fatalf("services %+v", ran.Services)
	}
	head, err := os.ReadFile(filepath.Join(h.LogDir, w.Item.String()+".log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(head), "service db image "+ran.Services[0].Image) {
		t.Errorf("the log does not name the service's image:\n%s", head)
	}
}
