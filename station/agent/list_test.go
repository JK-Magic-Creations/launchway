package agent

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/mask"
)

// listed runs a step whose list prints out, and answers its result, what Take was given (nil when it was not asked) and the steps that ran.
func listed(t *testing.T, ex *fakeExecutor, take func(printed []byte) (nothing bool, code string, err error)) (res Result, given []byte, log string, err error) {
	t.Helper()
	h := stepHandler(t, ex)
	masker, err := mask.New("test-only-secret-value")
	if err != nil {
		t.Fatal(err)
	}
	s := Step{Commands: []string{"the commands"}, Services: []Service{{Name: "db"}}, List: &List{Commands: []string{"the list"},
		Take: func(_ context.Context, printed []byte, _ *slog.Logger) (bool, string, error) {
			given = append([]byte{}, printed...)
			return take(printed)
		}}}
	var out bytes.Buffer
	res, runs, err := h.list(t.Context(), work(), s, masker, &out, slog.New(slog.NewTextHandler(&out, nil)))
	if runs != (err == nil && res.Outcome == "") {
		t.Errorf("the commands follow: %v, with %+v and %v", runs, res, err)
	}
	return res, given, out.String(), err
}

func everything([]byte) (bool, string, error) { return false, "", nil }

// The list of a step runs before its commands, without its services, and what it prints to stdout is given on as it is; stderr goes to the log. The
// step's own commands follow only when the list leaves something to do.
func TestTheListOfAStepRunsFirstAndAlone(t *testing.T) {
	ex := newFakeExecutor()
	ex.output, ex.errOut = "a\nb\n", "looking for test-only-secret-value\n"
	res, given, log, err := listed(t, ex, everything)
	if err != nil || res.Outcome != "" || string(given) != "a\nb\n" {
		t.Errorf("%+v, %q, %v", res, given, err)
	}
	if len(ex.steps) != 1 || ex.steps[0].Commands[0] != "the list" || len(ex.steps[0].Services) != 0 || len(ex.cleanups) != 1 {
		t.Errorf("ran %+v, cleaned up %d", ex.steps, len(ex.cleanups))
	}
	if !strings.Contains(log, "looking for ***") || strings.Contains(log, "test-only") {
		t.Errorf("the log: %s", log)
	}
	if res, _, _, err = listed(t, newFakeExecutor(), func([]byte) (bool, string, error) { return true, "", nil }); err != nil || res != (Result{Outcome: "succeeded", Code: CodeNothing}) {
		t.Errorf("a list that leaves nothing: %+v, %v", res, err)
	}
	if res, _, _, err = listed(t, newFakeExecutor(), func([]byte) (bool, string, error) { return false, "list_differs", nil }); err != nil || res.Code != "list_differs" {
		t.Errorf("a list that is refused: %+v, %v", res, err)
	}
}

// A list that did not end well, printed too much, or printed a secret is not used at all, and the step fails with why.
func TestAListThatIsNotWholeIsNotUsed(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*fakeExecutor)
		want   string
	}{
		"it failed":      {func(ex *fakeExecutor) { ex.outcome.Exit = 2 }, CodeListFailed},
		"it took long":   {func(ex *fakeExecutor) { ex.outcome.TimedOut = true }, "timed_out"},
		"it was stopped": {func(ex *fakeExecutor) { ex.outcome.Canceled = true }, CodeCanceled},
		"too much":       {func(ex *fakeExecutor) { ex.output = strings.Repeat("a\n", MaxList/2) + "b" }, CodeListTooLong},
		"a secret":       {func(ex *fakeExecutor) { ex.output = "a\ntest-only-secret-value\n" }, CodeListFailed},
	} {
		ex := newFakeExecutor()
		ex.output = "a\n"
		c.change(ex)
		res, given, log, err := listed(t, ex, everything)
		if err != nil || res.Outcome != "failed" || res.Code != c.want || given != nil {
			t.Errorf("%s: %+v, given %d bytes, %v", name, res, len(given), err)
		}
		if strings.Contains(log, "test-only") {
			t.Errorf("%s: the log has the secret", name)
		}
	}
	ex := newFakeExecutor()
	ex.output = strings.Repeat("a\n", MaxList/2)
	if res, given, _, err := listed(t, ex, everything); err != nil || res.Outcome != "" || len(given) != MaxList {
		t.Errorf("a list of the full size: %+v, given %d bytes, %v", res, len(given), err)
	}
}

// Whatever went wrong with a list, the step's own commands had not begun: the step may run again, and output that was lost is a failure of the list.
func TestAListThatBreaksHasNotBegunTheStep(t *testing.T) {
	for name, broken := range map[string]error{"the container": ErrBegun, "its output": ErrOutput, "the disk": io.ErrShortWrite} {
		ex := newFakeExecutor()
		ex.runErr = broken
		_, given, _, err := listed(t, ex, everything)
		if err == nil || errors.Is(err, ErrBegun) || errors.Is(err, ErrOutput) || given != nil {
			t.Errorf("%s: given %q, %v", name, given, err)
		}
	}
}
