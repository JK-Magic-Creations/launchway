package cli_test

import (
	"bytes"
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces/cli"
)

// localRun runs the program with one local command of the git area, signed in as the world is.
func localRun(w *world, run func(context.Context, *cli.Session, []string) int, args ...string) (code int, out, errOut string) {
	w.t.Helper()
	var o, e bytes.Buffer
	code = cli.Run(w.t.Context(), cli.Env{
		Stdin: strings.NewReader(""), Stdout: &o, Stderr: &e, ConfigDir: w.config, CacheDir: w.cache, Version: "test",
		Local: []cli.Local{{Area: "git", Verb: "bring-over", Summary: "Brings a repository over.", Usage: "launchway git bring-over NAME\n", Run: run}},
	}, args)
	return code, o.String(), e.String()
}

// A command that works on the person's machine is given the signed-in server: its address, the Organization, the token and the
// operations of its area, which it calls as the person.
func TestALocalCommandCallsItsAreaAsThePersonSignedIn(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	code, out, errOut := localRun(w, func(ctx context.Context, s *cli.Session, args []string) int {
		wantSession(t, s, f, args)
		s.Log().Info("bringing over", "name", args[0])
		listed, err := s.Call(ctx, "list-repositories", faces.Input{})
		if err != nil || listed.Status != http.StatusOK || !strings.Contains(string(listed.Body), "payments") {
			t.Errorf("list: %d %q %v", listed.Status, listed.Body, err)
		}
		made, err := s.Call(ctx, "create-repository", faces.Input{Body: []byte(`{"name":"billing"}`)})
		if err != nil || made.Status != http.StatusCreated {
			t.Errorf("create: %d %q %v", made.Status, made.Body, err)
		}
		if got := f.last(); got.method != http.MethodPost || got.auth != "Bearer "+f.token || got.body != `{"name":"billing"}` {
			t.Errorf("the request that makes something: %+v", got)
		}
		if _, err := s.Call(ctx, "no-such-verb", faces.Input{}); err == nil {
			t.Error("an operation there is none of was called")
		}
		return s.Say("brought over " + args[0] + "\n")
	}, "git", "bring-over", "billing")
	if code != cli.ExitOK || out != "brought over billing\n" || !strings.Contains(errOut, "bringing over") {
		t.Errorf("%d %q %q", code, out, errOut)
	}
}

// wantSession holds the session to the server, the Organization, the token and the command's arguments.
func wantSession(t *testing.T, s *cli.Session, f *fake, args []string) {
	t.Helper()
	if s.Server() != f.srv.URL || s.Organization() != "acme" || s.Token() != f.token || !slices.Equal(args, []string{"billing"}) {
		t.Errorf("the session: %q %q, args %v", s.Server(), s.Organization(), args)
	}
}

// What the server refuses is said as every command says it, and ends the command with the code of a refusal.
func TestALocalCommandSaysWhyTheServerRefused(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	f.answer = func(rw http.ResponseWriter, _ *http.Request) {
		f.problem(rw, http.StatusForbidden, "forbidden", "Not allowed")
	}
	code, out, errOut := localRun(w, func(ctx context.Context, s *cli.Session, _ []string) int {
		a, err := s.Call(ctx, "list-repositories", faces.Input{})
		if err != nil {
			t.Fatal(err)
		}
		return s.Refused(a)
	}, "git", "bring-over")
	if code != cli.ExitRefused || out != "" || !strings.Contains(errOut, "forbidden") {
		t.Errorf("%d %q %q", code, out, errOut)
	}
}

// A local command takes the global flags and nothing else, says its usage on --help without a server, and needs a sign-in to run.
func TestALocalCommandIsHeldToTheCommandLineAndTheSignIn(t *testing.T) {
	never := func(context.Context, *cli.Session, []string) int {
		t.Error("the command ran")
		return cli.ExitFailure
	}
	w := newWorld(t)
	if code, out, _ := localRun(w, never, "git", "bring-over", "--help"); code != cli.ExitOK || out != "launchway git bring-over NAME\n" {
		t.Errorf("help: %d %q", code, out)
	}
	if code, _, errOut := localRun(w, never, "git", "bring-over", "--nonsense"); code != cli.ExitUsage || errOut == "" {
		t.Errorf("an unknown flag: %d %q", code, errOut)
	}
	if code, _, errOut := localRun(w, never, "git", "bring-over"); code == cli.ExitOK || errOut == "" {
		t.Errorf("signed in nowhere: %d %q", code, errOut)
	}
}
