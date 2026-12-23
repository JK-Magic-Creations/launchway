package flight

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// A part of a divided step. The Station runs the step's list, sends the lines to the server and gets back the lines of this part. They are given to
// the step's commands on standard input and as a file. A line is data: none is ever put into a script here.

const (
	// MaxItems is the most items a list may name; the server holds the same bound (pipelines.MaxSplitItems).
	MaxItems = 10_000
	// MaxItemBytes is the longest one may be (pipelines.MaxItemBytes).
	MaxItemBytes = 1000
	// stepRoot is where the workspace is in the container of a step.
	stepRoot = "/workspace"
	// partFile is where the items of the part are written in the workspace: with what Git keeps when there is a checkout, so that nothing of it is
	// a change of the work tree, and beside the files when there is none.
	partFile      = ".launchway-part-items"
	partFileInGit = ".git/launchway-part-items"
	// partVariable names the file for the commands, and readItems gives them its lines on standard input.
	partVariable = "LAUNCHWAY_PART_FILE"
	readItems    = `exec <"$` + partVariable + `"`
)

// share is what the part of a step was given to do; items stays empty until its list was taken.
type share struct{ items []string }

// divided makes a prepared step one that runs its list first, when it is a part of a divided step, and answers where its items will be; nil when it is not.
func (*StepHandler) divided(c Caller, w agent.Work, work stepWork, workspace string, step *agent.Step) *share {
	if work.Split == nil {
		return nil
	}
	part := &share{}
	file := partFile
	if work.Checkout.Enabled {
		file = partFileInGit
	}
	step.Env = append(step.Env, partVariable+"="+path.Join(stepRoot, file))
	step.Commands = append([]string{readItems}, step.Commands...)
	step.List = &agent.List{Commands: []string{work.Split.List}, Take: func(ctx context.Context, printed []byte, said *slog.Logger) (bool, string, error) {
		items, code := itemsOf(printed, said)
		if code != "" {
			return false, code, nil
		}
		given, code, err := divide(ctx, c, w, items, said)
		if err != nil || code != "" {
			return false, code, err
		}
		part.items = given.Items
		sayShare(work.Split, given, len(items), said)
		if len(given.Items) == 0 {
			return true, "", nil
		}
		return false, "", writeItems(workspace, file, given.Items)
	}}
	return part
}

// itemsOf are the lines a list printed, without the empty ones. A code says why they cannot be a list.
func itemsOf(printed []byte, said *slog.Logger) (items []string, code string) {
	if !utf8.Valid(printed) {
		said.Error("the step does not run: its list printed something that is not text")
		return nil, stepListFailed
	}
	for n, line := range strings.Split(string(printed), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if strings.ContainsFunc(line, func(r rune) bool { return r < 0x20 && r != '\t' || r == 0x7f }) {
			said.Error("the step does not run: a line of its list has a control character", "line", n+1)
			return nil, stepListFailed
		}
		if len(line) > MaxItemBytes {
			said.Error("the step does not run: a line of its list is too long", "line", n+1, "bytes", len(line), "at_most", MaxItemBytes)
			return nil, stepListTooLong
		}
		items = append(items, line)
	}
	if len(items) > MaxItems {
		said.Error("the step does not run: its list names too many items; list packages or files instead of single tests", "items", len(items), "at_most", MaxItems)
		return nil, stepListTooLong
	}
	if len(items) == 0 {
		said.Error("the step does not run: its list named nothing, which is not taken for a step with nothing to do; in a pipe, only the last command says whether it failed")
		return nil, stepListEmpty
	}
	return items, ""
}

// divide asks the server which of the items are of this part. A list that differs from the one the step was divided by is a code, and the log names
// what differs.
func divide(ctx context.Context, c Caller, w agent.Work, items []string, said *slog.Logger) (given shareBody, code string, err error) {
	send := func(ctx context.Context) error {
		given = shareBody{}
		return call(ctx, c, w.Item, "split", listBody{Fence: w.Fence, Items: items}, &given)
	}
	if w.Retry == nil {
		err = send(ctx)
	} else {
		err = w.Retry(ctx, "the list of the step to reach the server", send)
	}
	if answer := (*client.Error)(nil); errors.As(err, &answer) {
		switch answer.Status {
		case http.StatusUnprocessableEntity:
			said.Error("the step does not run: the server did not take its list", "answer", answer.Code)
			return given, stepListFailed, nil
		case http.StatusRequestEntityTooLarge:
			said.Error("the step does not run: its list is too long, alone or with those of the other divided steps of the run", "answer", answer.Code)
			return given, stepListTooLong, nil
		}
	}
	if err != nil {
		return given, "", fmt.Errorf("flight: sending the list of the step: %w", err)
	}
	if !given.Differs {
		return given, "", nil
	}
	said.Error("the step does not run: its list is not the one the step was divided by, so an item could be left out", "missing", given.MissingCount, "new", given.NewCount)
	for _, m := range given.Missing {
		said.Error("missing from this list", "item", oneLine(m))
	}
	for _, n := range given.New {
		said.Error("only in this list", "item", oneLine(n))
	}
	return given, stepListDiffers, nil
}

// sayShare says in the log what this part has to do.
func sayShare(split *splitWork, given shareBody, all int, said *slog.Logger) {
	args := []any{"part", split.Part, "parts", split.Parts, "items", len(given.Items), "of", all, "dealt_by", given.DealtBy}
	if given.ExpectedMs > 0 {
		args = append(args, "expected", (time.Duration(given.ExpectedMs) * time.Millisecond).Round(time.Second).String())
	}
	if len(given.Items) == 0 {
		said.Info("this part has nothing to do", args...)
		return
	}
	said.Info("this part has its items", args...)
}

// readable is the mode of the file of the items: an image may run its commands as any user.
const readable = 0o644

// writeItems writes the items of the part into the workspace, one a line. The list ran in the workspace, so what is at the name now may be
// anything: it is taken away, and nothing outside the workspace is written through a link.
func writeItems(workspace, file string, items []string) (err error) {
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return nameless(err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	if err = root.RemoveAll(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nameless(err)
	}
	f, err := root.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nameless(err)
	}
	_, err = f.WriteString(strings.Join(items, "\n") + "\n")
	return errors.Join(err, f.Chmod(readable), f.Close())
}
