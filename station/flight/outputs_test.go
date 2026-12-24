package flight

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

func distOutput(w *stepWork) {
	w.Outputs = []outputWork{{Name: "dist", Type: "directory", Path: "out/dist"}, {Name: "version", Type: "file", Path: "version.txt"}}
}

// handed runs a step that writes files and hands on what distOutput names, and answers what the server saw.
func handed(t *testing.T, files map[string]string, change func(*rig, *fakeObjects)) (*rig, *fakeObjects, stepResult) {
	t.Helper()
	r := newRig(t, distOutput, func(_ io.Writer, s agent.Step) (agent.Outcome, error) {
		writeWorkspace(t, s.Workspace, files)
		if _, ok := files["out/dist/run.sh"]; ok {
			root, err := os.OpenRoot(s.Workspace)
			if err != nil {
				return agent.Outcome{}, err
			}
			return agent.Outcome{}, errors.Join(root.Chmod("out/dist/run.sh", 0o755), root.Close())
		}
		return agent.Outcome{}, nil
	})
	objs := newFakeObjects()
	r.withObjects(objs)
	if change != nil {
		change(r, objs)
	}
	res, report, err := r.handle(work(t, 4))
	if err != nil || !res.Reported {
		t.Fatalf("%+v, %+v, %v", res, report, err)
	}
	return r, objs, report
}

// site is a directory as a build leaves it: a program, a link beside it, one to a directory, and a file in a directory of its own.
func site() map[string]string {
	return map[string]string{
		"out/dist/run.sh": "#!/bin/sh\n", "out/dist/bin/run": "link:../run.sh", "out/dist/latest": "link:v2", "out/dist/v2/app": strings.Repeat("app", 700),
		"version.txt": "2.1\n", "out/other": "not handed on\n",
	}
}

// What a step hands on arrives in the workspace of a step on another Station at the same place, with its modes and its links, in the place of
// what the checkout had there. The result names each output with its number of files and the digest of what was sent.
func TestFilesPassFromOneStepToAnother(t *testing.T) {
	_, objs, report := handed(t, site(), nil)
	dist, version := objs.object("output-1"), objs.object("output-2")
	if report.Outcome != "succeeded" || len(report.Outputs) != 2 || report.Outputs[0] != (outputResult{Name: "dist", Files: 4, SHA256: sumHex(dist)}) || report.Outputs[1] != (outputResult{Name: "version", Files: 1, SHA256: sumHex(version)}) {
		t.Fatalf("the result: %+v", report)
	}
	var seen agent.Step
	r := newRig(t, func(w *stepWork) {
		w.Inputs = []inputWork{
			{ID: "one", Step: "build", Name: "dist", Type: "directory", Path: "out/dist", Files: 4, Bytes: int64(len(dist)), SHA256: sumHex(dist)},
			{ID: "two", Step: "build", Name: "version", Type: "file", Path: "version.txt", Files: 1, Bytes: int64(len(version)), SHA256: sumHex(version)},
		}
	}, func(_ io.Writer, s agent.Step) (agent.Outcome, error) {
		seen = s
		return agent.Outcome{}, checkSite(s.Workspace)
	})
	r.m.files = map[string][]byte{"one": dist, "two": version}
	w := work(t, 9)
	r.g.cloning = func(context.Context) error { // the checkout has files of its own there
		writeWorkspace(t, filepath.Join(r.dirs.ws, w.Item.String()), map[string]string{"out/dist/run.sh": "an old one\n", "out/dist/stale": "old\n", "version.txt": "1.0\n"})
		return nil
	}
	if _, got, err := r.handle(w); err != nil || got.Outcome != "succeeded" || seen.Workspace == "" {
		t.Fatalf("the step that needs them: %+v, %v", got, err)
	}
	if !strings.Contains(r.m.allBodies(), "/inputs/one fence 9, ") {
		t.Errorf("the reads: %s", r.m.allBodies())
	}
	if left, err := filepath.Glob(filepath.Join(r.dirs.logs, "*.tar")); err != nil || len(left) != 0 {
		t.Errorf("the Station kept %v, %v", left, err)
	}
}

// checkSite says what of the site is not as the first step left it.
func checkSite(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	info, err := root.Stat("out/dist/run.sh")
	if err != nil {
		return errors.Join(err, root.Close())
	}
	link, err := root.Readlink("out/dist/bin/run")
	app, aerr := root.ReadFile("out/dist/latest/app")
	version, verr := root.ReadFile("version.txt")
	if err = errors.Join(err, aerr, verr, root.Close()); err != nil {
		return err
	}
	if info.Mode().Perm() != 0o755 || link != "../run.sh" || len(app) != 2100 || string(version) != "2.1\n" {
		return errors.New("the files are not as they were: " + info.Mode().String() + " " + link + " " + string(version))
	}
	for _, name := range []string{"out/other", "out/dist/stale"} {
		if _, err = os.Stat(filepath.Join(dir, name)); err == nil {
			return errors.New("a file that was not handed on is there: " + name)
		}
	}
	return nil
}

// An output that cannot be handed on fails the step with a code, its name, and a line in the log of the step that says why; nothing of the
// outputs is in the result.
func TestAStepWhoseFilesCannotBeHandedOnFails(t *testing.T) {
	refuse := func(status int, code string) func(*rig, *fakeObjects) {
		return func(_ *rig, o *fakeObjects) {
			o.failFor = func(c sent) error {
				if c.name == "output-1" && c.kind == "start" {
					return &client.Error{Status: status, Code: code}
				}
				return nil
			}
		}
	}
	with := func(name, text string) map[string]string {
		files := site()
		files[name] = text
		return files
	}
	for name, tc := range map[string]struct {
		files        map[string]string
		change       func(*rig, *fakeObjects)
		code, output string
		says         string
	}{
		"it was not written":          {files: map[string]string{"out/dist/a": "a"}, code: stepOutputMissing, output: "version", says: "there is nothing at version.txt"},
		"a file and not a directory":  {files: map[string]string{"out/dist": "a", "version.txt": "1"}, code: stepOutputMissing, output: "dist", says: "out/dist is not a directory"},
		"a link out of it":            {files: with("out/dist/up", "link:../other"), code: stepOutputUnusable, output: "dist", says: "the link out/dist/up leads out of it"},
		"a link to the whole machine": {files: with("out/dist/up", "link:/etc"), code: stepOutputUnusable, output: "dist", says: "leads out of it"},
		"a link on the way to it":     {files: map[string]string{"real/dist/a": "a", "out": "link:real", "version.txt": "1"}, code: stepOutputUnusable, output: "dist", says: "out, on the way to it, is a link"},
		"too many files":              {files: site(), change: func(r *rig, _ *fakeObjects) { r.h.ArtifactFiles = 3 }, code: stepOutputTooLarge, output: "dist", says: "more than 3 files"},
		"too many bytes":              {files: site(), change: func(r *rig, _ *fakeObjects) { r.h.ArtifactMax = 5000 }, code: stepOutputTooLarge, output: "dist", says: "more than 5000 bytes"},
		"the server finds it large":   {files: site(), change: refuse(http.StatusUnprocessableEntity, "unprocessable"), code: stepOutputTooLarge, output: "dist", says: "not handed on"},
		"the server has no room":      {files: site(), change: refuse(http.StatusUnprocessableEntity, "storage_full"), code: stepOutputTooLarge, output: "dist", says: "pass a limit: the storage of the Organization is used up"},
		"the server allows less":      {files: site(), change: refuse(http.StatusUnprocessableEntity, "object_too_large"), code: stepOutputTooLarge, output: "dist", says: "pass a limit: larger than the server allows"},
		"the server does not take it": {files: site(), change: refuse(http.StatusNotFound, "not_found"), code: stepOutputNotKept, output: "dist", says: "not handed on"},
	} {
		t.Run(name, func(t *testing.T) {
			_, objs, report := handed(t, tc.files, tc.change)
			if report.Outcome != "failed" || report.Code != tc.code || report.Output != tc.output || len(report.Outputs) != 0 {
				t.Errorf("the result: %+v, want %s for %s", report, tc.code, tc.output)
			}
			if log := string(objs.object("log")); !strings.Contains(log, "its output "+tc.output+" was not handed on") || !strings.Contains(log, tc.says) {
				t.Errorf("the log says %q, want %q", log, tc.says)
			}
		})
	}
}

// A step that failed hands nothing on: its files may be half of what they should be.
func TestAStepThatFailedHandsNothingOn(t *testing.T) {
	r := newRig(t, distOutput, func(_ io.Writer, s agent.Step) (agent.Outcome, error) {
		writeWorkspace(t, s.Workspace, site())
		return agent.Outcome{Exit: 3}, nil
	})
	objs := newFakeObjects()
	r.withObjects(objs)
	if _, report, err := r.handle(work(t, 4)); err != nil || report.Code != stepScriptExit || len(report.Outputs) != 0 || len(objs.callsOf("start")) != 0 {
		t.Errorf("%+v, %v, %+v", report, err, objs.callsOf("start"))
	}
}

// made is a tar file of the headers, each file holding the bytes its size says.
func made(t *testing.T, headers ...tar.Header) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	for _, h := range headers {
		h.Mode = 0o644
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(bytes.Repeat([]byte("x"), int(h.Size))); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A step does not run without the files it needs: when the server has them no more, when they are not what was stored, and when a file in them
// would be written outside the place of the output. Nothing is written there.
func TestAStepDoesNotRunWithoutTheFilesItNeeds(t *testing.T) {
	good := made(t, tar.Header{Name: "dist/a", Size: 3})
	for name, tc := range map[string]struct {
		data   []byte
		change func(*inputWork)
	}{
		"they are gone":               {},
		"other bytes than stored":     {data: good, change: func(in *inputWork) { in.SHA256 = sumHex([]byte("another")) }},
		"fewer bytes than said":       {data: good, change: func(in *inputWork) { in.Bytes++ }},
		"a path out of the output":    {data: made(t, tar.Header{Name: "outside", Size: 3})},
		"a path out of all":           {data: made(t, tar.Header{Name: "dist/../../outside", Size: 3})},
		"a path from the root":        {data: made(t, tar.Header{Name: "/dist/a", Size: 3})},
		"a link out of the output":    {data: made(t, tar.Header{Name: "dist/up", Typeflag: tar.TypeSymlink, Linkname: "../README"})},
		"a file through a link":       {data: made(t, tar.Header{Name: "dist/up", Typeflag: tar.TypeSymlink, Linkname: "../.."}, tar.Header{Name: "dist/up/outside", Size: 3})},
		"a link to another file":      {data: made(t, tar.Header{Name: "dist/hard", Typeflag: tar.TypeLink, Linkname: "README"})},
		"a device":                    {data: made(t, tar.Header{Name: "dist/null", Typeflag: tar.TypeChar, Devmajor: 1, Devminor: 3})},
		"more files than were said":   {data: made(t, tar.Header{Name: "dist/a", Size: 3}, tar.Header{Name: "dist/b", Size: 3})},
		"a file through a link in it": {data: made(t, tar.Header{Name: "dist/up", Typeflag: tar.TypeSymlink, Linkname: "sub"}, tar.Header{Name: "dist/sub", Typeflag: tar.TypeDir}, tar.Header{Name: "dist/up/a", Size: 3}), change: func(in *inputWork) { in.Files = 2 }},
		"a directory on a link":       {data: made(t, tar.Header{Name: "dist/sub", Typeflag: tar.TypeDir}, tar.Header{Name: "dist/up", Typeflag: tar.TypeSymlink, Linkname: "sub"}, tar.Header{Name: "dist/up", Typeflag: tar.TypeDir})},
		"the history of the clone":    {data: good, change: func(in *inputWork) { in.Path = ".git/hooks" }},
	} {
		t.Run(name, func(t *testing.T) {
			in := inputWork{ID: "one", Step: "build", Name: "dist", Type: "directory", Path: "dist", Files: 1, Bytes: max(int64(len(tc.data)), 1), SHA256: sumHex(tc.data)}
			if tc.change != nil {
				tc.change(&in)
			}
			r := newRig(t, func(w *stepWork) { w.Inputs = []inputWork{in} }, nil)
			if tc.data != nil {
				r.m.files = map[string][]byte{"one": tc.data}
			}
			if _, report, err := r.handle(work(t, 1)); err != nil || report.Code != stepInputUnavailable || len(r.e.steps) != 0 {
				t.Errorf("%+v, %v; %d steps ran", report, err, len(r.e.steps))
			}
			if _, err := os.Stat(filepath.Join(r.dirs.ws, "outside")); err == nil {
				t.Error("a file was written outside the workspace")
			}
		})
	}
}

// A connection that breaks while the files are read costs one part, which is asked for again.
func TestFilesAreReadAgainWhenTheServerDoesNotAnswer(t *testing.T) {
	data := made(t, tar.Header{Name: "dist/a", Size: inputPart + 100})
	r := newRig(t, func(w *stepWork) {
		w.Inputs = []inputWork{{ID: "one", Step: "build", Name: "dist", Type: "directory", Path: "dist", Files: 1, Bytes: int64(len(data)), SHA256: sumHex(data)}}
	}, nil)
	r.m.files, r.m.partFails = map[string][]byte{"one": data}, 2
	w := work(t, 1)
	w.Retry = func(ctx context.Context, _ string, call func(context.Context) error) error {
		for range 4 {
			if err := call(ctx); err == nil {
				return nil
			}
		}
		return errors.New("the server stayed away")
	}
	if _, report, err := r.handle(w); err != nil || report.Outcome != "succeeded" {
		t.Fatalf("%+v, %v", report, err)
	}
	reads := 0
	for _, p := range r.m.parts() {
		if p == "one" {
			reads++
		}
	}
	if reads != 4 {
		t.Errorf("%d reads, want two that failed and the two parts", reads)
	}
}

// A checkout can hold a link to its own .git, where Git runs what it finds: an output whose place is behind a link is not written there.
func TestAnOutputIsNotWrittenThroughALinkOfTheCheckout(t *testing.T) {
	data := made(t, tar.Header{Name: "x/hooks/post-checkout", Size: 3})
	r := newRig(t, func(w *stepWork) {
		w.Inputs = []inputWork{{ID: "one", Step: "build", Name: "dist", Type: "directory", Path: "x/hooks", Files: 1, Bytes: int64(len(data)), SHA256: sumHex(data)}}
	}, nil)
	r.m.files = map[string][]byte{"one": data}
	w, stays := work(t, 1), false
	r.g.cloning = func(context.Context) error {
		writeWorkspace(t, filepath.Join(r.dirs.ws, w.Item.String()), map[string]string{".git/hooks/mine": "as it was", "x": "link:.git"})
		return nil
	}
	r.h.Log = slog.New(slog.NewTextHandler(writerFunc(func(p []byte) (int, error) {
		if strings.Contains(string(p), ", on the way to it, is a link") {
			_, err := os.Stat(filepath.Join(r.dirs.ws, w.Item.String(), ".git/hooks/mine"))
			stays = err == nil
		}
		return len(p), nil
	}), nil))
	if _, report, err := r.handle(w); err != nil || report.Code != stepInputUnavailable || len(r.e.steps) != 0 || !stays {
		t.Errorf("%+v, %v; %d steps ran; the hooks of the checkout are as they were: %v", report, err, len(r.e.steps), stays)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// A step chooses the names of its files, and a name can hold its secret. Every message that names a file is masked: in the log of the step,
// which people read at the server, and in the Station's own.
func TestAFileNamedAfterASecretIsNotNamedInALog(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(*stepWork)
		files  map[string]string
		change func(*rig)
		says   string
		hidden string
	}{
		"an output":   {hidden: "***", mutate: distOutput, files: map[string]string{"out/dist/" + fakeValue: "link:/etc", "version.txt": "1"}, says: "an output of the step was not handed on"},
		"an artifact": {hidden: "***", mutate: func(w *stepWork) { w.Artifacts = []artifactWork{{Name: "all", Paths: []string{"out/"}}} }, files: map[string]string{"out/" + fakeValue: "too large"}, change: func(r *rig) { r.h.ArtifactFileBytes = 3 }, says: "an artifact of the step was not kept"},
		"what arrives": {hidden: "(its name is left out)", mutate: func(w *stepWork) {
			w.Inputs = []inputWork{{ID: "one", Step: "build", Name: "dist", Type: "directory", Path: "dist"}}
		}, says: "a step does not start without the files"},
	} {
		t.Run(name, func(t *testing.T) {
			data := made(t, tar.Header{Name: "dist/" + fakeValue, Typeflag: tar.TypeSymlink, Linkname: "/etc"})
			r := newRig(t, func(w *stepWork) {
				w.Ref, w.RefKind, w.Event = "refs/heads/main", "branch", "push"
				w.Secrets = []secretWork{{Name: "DEPLOY_KEY", Store: "inline", Key: "deploy", Refs: []string{"refs/heads/main"}}}
				tc.mutate(w)
				for i := range w.Inputs {
					w.Inputs[i].Files, w.Inputs[i].Bytes, w.Inputs[i].SHA256 = 1, int64(len(data)), sumHex(data)
				}
			}, func(_ io.Writer, s agent.Step) (agent.Outcome, error) {
				writeWorkspace(t, s.Workspace, tc.files)
				return agent.Outcome{}, nil
			})
			r.m.files = map[string][]byte{"one": data}
			objs := newFakeObjects()
			r.withObjects(objs)
			if tc.change != nil {
				tc.change(r)
			}
			var said bytes.Buffer
			r.h.Log = slog.New(slog.NewTextHandler(&said, nil))
			w := work(t, 4)
			w.Secrets = r.layer()
			if _, _, err := r.handle(w); err != nil {
				t.Fatal(err)
			}
			all := said.String() + string(objs.object("log"))
			if strings.Contains(all, fakeValue) || !strings.Contains(all, tc.says) || !strings.Contains(all, tc.hidden) {
				t.Errorf("the logs say %q", all)
			}
		})
	}
}

// A Station that was killed while it packed or fetched files left them, up to a gigabyte each. They go when it starts again, and nothing else
// of its directory does.
func TestTheTarFilesOfAKilledStationGoWhenItStarts(t *testing.T) {
	r := newRig(t, nil, nil)
	if err := r.h.Recover(t.Context()); err != nil {
		t.Fatalf("a Station that has no directory yet: %v", err)
	}
	writeWorkspace(t, r.dirs.logs, map[string]string{"input-1.tar": "a", "packed-2.tar": "b", "tests-3.jsonl": "d", "an-item.log": "c"})
	if err := os.MkdirAll(filepath.Join(r.dirs.logs, "input-4.tar", "in the way"), 0o700); err != nil {
		t.Fatal(err)
	}
	var said bytes.Buffer
	r.h.Log = slog.New(slog.NewTextHandler(&said, nil))
	if err := r.h.Recover(t.Context()); err != nil || !strings.Contains(said.String(), "were not removed") {
		t.Fatalf("what cannot be removed is said and keeps no Station from its work: %v, %q", err, said.String())
	}
	if err := os.RemoveAll(filepath.Join(r.dirs.logs, "input-4.tar")); err != nil {
		t.Fatal(err)
	}
	left, err := filepath.Glob(filepath.Join(r.dirs.logs, "*"))
	if err != nil || len(left) != 1 || filepath.Base(left[0]) != "an-item.log" {
		t.Errorf("what is left: %v, %v", left, err)
	}
}
