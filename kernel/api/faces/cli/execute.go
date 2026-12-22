package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

const (
	// defaultMaxPages is the most pages --all reads unless --max-pages says another number; maxPagesCeiling is the most it may say.
	defaultMaxPages = 100
	maxPagesCeiling = 10000
	// confirmLimit is the most of what a person types in answer that is read.
	confirmLimit = 1024
)

// execute makes the request of a command, sends it and prints the answer.
func (r *runner) execute(ctx context.Context, s *session, cmd faces.Command, in faces.Input, g globals) int {
	format, code := r.format(cmd, g)
	if code != exitOK {
		return code
	}
	if code = r.checkFlags(cmd, in, g); code != exitOK {
		return code
	}
	if code = r.checkFiles(cmd, g); code != exitOK {
		return code
	}
	in, code = r.withETag(ctx, s, cmd, in, g)
	if code != exitOK {
		return code
	}
	req, err := cmd.Request(in)
	if err != nil {
		return r.usageError(err)
	}
	if !g.fetchETag {
		if code = r.confirm(cmd, g); code != exitOK {
			return code
		}
	}
	if code = r.ensureKey(cmd, req); code != exitOK {
		return code
	}
	return r.exchange(ctx, s, cmd, req, format, g)
}

// exchange sends the request of a command and prints or writes what comes back: a file goes where --out says, a list may be followed to
// its end, any other answer is printed.
func (r *runner) exchange(ctx context.Context, s *session, cmd faces.Command, req faces.Request, format string, g globals) int {
	switch {
	case cmd.FileIn:
		return r.upload(ctx, s, cmd, req, g, format)
	case cmd.FileOut:
		return r.download(ctx, s, req, g)
	case g.all:
		return r.allPages(ctx, s, cmd, req, format, g)
	}
	res, err := s.conn.send(ctx, req)
	if err != nil {
		r.log.Error("the request failed", slog.Any("error", err))
		return exitFailure
	}
	if res.status < 200 || res.status > 299 {
		return r.refusal(res)
	}
	if !g.noWait {
		res = r.await(ctx, s, cmd, res)
	}
	if format == "jsonl" {
		return r.lines(res.body)
	}
	return r.print(cmd, res, format, g.columns)
}

// withETag reads the ETag first when --fetch-etag asks, and puts it in the input. What the command would do is asked about before
// anything is sent, the read included. checkFlags has already refused what the command would refuse for its own input, so no one is asked
// about a call that could not be made.
func (r *runner) withETag(ctx context.Context, s *session, cmd faces.Command, in faces.Input, g globals) (faces.Input, int) {
	if !g.fetchETag {
		return in, exitOK
	}
	if code := r.confirm(cmd, g); code != exitOK {
		return in, code
	}
	etag, code := r.fetchETag(ctx, s, cmd, in)
	if code != exitOK {
		return in, code
	}
	in.IfMatch = etag
	return in, exitOK
}

// ensureKey makes an idempotency key for an operation that requires one when none was given, and says what it is, so the same call can
// be sent again after a lost answer.
func (r *runner) ensureKey(cmd faces.Command, req faces.Request) int {
	if !cmd.IdempotencyRequired || req.Header.Get("Idempotency-Key") != "" {
		return exitOK
	}
	key, err := freshKey()
	if err != nil {
		r.log.Error("no key could be made", slog.Any("error", err))
		return exitFailure
	}
	req.Header.Set("Idempotency-Key", key)
	r.log.Info("this operation needs an idempotency key; to send it again after a lost answer, give", slog.String("--idempotency-key", key))
	return exitOK
}

// format is the output format asked for, or the default for where the output goes.
func (r *runner) format(cmd faces.Command, g globals) (string, int) {
	format := g.output
	if g.outputShort != "" {
		format = g.outputShort
	}
	switch format {
	case "table", "json", "yaml":
	case "jsonl":
		if !cmd.List {
			r.log.Error("--output jsonl is for a list: this command does not answer with one")
			return "", exitUsage
		}
	case "":
		format = "json"
		if r.env.Terminal {
			format = "table"
		}
	default:
		r.log.Error("--output takes table, json, jsonl or yaml")
		return "", exitUsage
	}
	return format, exitOK
}

// checkFlags refuses the flags that do not go with the command or with each other, before anything is sent.
func (r *runner) checkFlags(cmd faces.Command, in faces.Input, g globals) int {
	switch {
	case g.all && !cmd.List:
		r.log.Error("--all is for a list: this command does not answer with one")
	case g.all && (g.maxPages < 1 || g.maxPages > maxPagesCeiling):
		r.log.Error(fmt.Sprintf("--max-pages takes a number from 1 to %d", maxPagesCeiling))
	case g.fetchETag && g.ifMatch != "":
		r.log.Error("--fetch-etag and --if-match cannot go together: one reads the ETag and the other gives it")
	case g.fetchETag && !cmd.NeedsIfMatch:
		r.log.Error("--fetch-etag is for an update that needs an ETag: this command does not")
	default:
		return r.checkInput(cmd, in, g)
	}
	return exitUsage
}

// checkInput refuses what the command would refuse for its own input (a missing argument, a value that does not fit, a key the operation
// does not take) before anyone is asked and before anything is sent. The read of --fetch-etag is made from the same input, so it needs no check of its own. The ETag that --fetch-etag will
// read is stood in for by a placeholder, so that its absence is not the refusal.
func (r *runner) checkInput(cmd faces.Command, in faces.Input, g globals) int {
	if g.fetchETag {
		if in.IfMatch == "" {
			in.IfMatch = `"placeholder"`
		}
	}
	if _, err := cmd.Request(in); err != nil {
		return r.usageError(err)
	}
	return exitOK
}

// fetchETag reads what an update changes and returns its ETag, saying so on standard error: the update then goes out against what was
// just read, and no other change that came between is overwritten unseen by this call only if the server still holds that ETag.
func (r *runner) fetchETag(ctx context.Context, s *session, cmd faces.Command, in faces.Input) (string, int) {
	read, err := cmd.ReadRequest(in)
	if err != nil {
		return "", r.usageError(err)
	}
	res, err := s.conn.send(ctx, read)
	if err != nil {
		r.log.Error("the read of the ETag failed", slog.Any("error", err))
		return "", exitFailure
	}
	if res.status < 200 || res.status > 299 {
		return "", r.refusal(res)
	}
	etag := res.header.Get("ETag")
	if etag == "" {
		r.log.Error("the server gave no ETag for what the command changes")
		return "", exitFailure
	}
	r.log.Info("read the ETag first, and sent it as If-Match", slog.String("etag", etag))
	return etag, exitOK
}

// confirm asks before a command that removes something or settles a decision. With --yes it does not ask. On a terminal the person types
// the command's name; off a terminal there is no one to ask, so the command is refused until --yes is given. Nothing has been sent.
func (r *runner) confirm(cmd faces.Command, g globals) int {
	var what string
	switch cmd.Safety {
	case "destructive":
		what = "removes or retires something"
	case "decision":
		what = "settles a decision: who may do what, or what waits for a person"
	default:
		return exitOK
	}
	if g.yes {
		return exitOK
	}
	if !r.env.StdinTerminal || !r.env.StderrTerminal {
		r.log.Error("this command " + what + ": give --yes to run it without being asked")
		return exitUsage
	}
	if _, err := fmt.Fprintf(r.env.Stderr, "launchway %s %s.\nType %q to run it: ", cmd.Name(), what, cmd.Name()); err != nil {
		return exitFailure
	}
	line, err := bufio.NewReader(io.LimitReader(r.env.Stdin, confirmLimit)).ReadString('\n')
	if err != nil && line == "" || strings.TrimSpace(line) != cmd.Name() {
		r.log.Error("not confirmed, so nothing was sent")
		return exitUsage
	}
	return exitOK
}

// allPages sends the request of a list, follows its cursors up to --max-pages and prints every item as one answer.
func (r *runner) allPages(ctx context.Context, s *session, cmd faces.Command, req faces.Request, format string, g globals) int {
	var items []json.RawMessage
	for page := 1; ; page++ {
		res, err := s.conn.send(ctx, req)
		if err != nil {
			r.log.Error("the request failed", slog.Any("error", err))
			return exitFailure
		}
		if res.status < 200 || res.status > 299 {
			return r.refusal(res)
		}
		got, next, perr := faces.Page(res.body)
		if perr != nil {
			r.log.Error("the answer is not a page", slog.Any("error", perr))
			return exitFailure
		}
		items = append(items, got...)
		if next == "" {
			break
		}
		if next == req.Query.Get("cursor") {
			r.log.Warn("stopped: the server gave the cursor it was just asked for, so the list would not end", slog.Int("pages", page), slog.String("--cursor", next))
			break
		}
		if page >= g.maxPages {
			r.log.Warn("stopped at --max-pages with more to read; give --cursor to go on", slog.Int("pages", page), slog.String("--cursor", next))
			break
		}
		req.Query.Set("cursor", next)
	}
	if format == "jsonl" {
		out, err := faces.Lines(items)
		if err != nil {
			r.log.Error("the items cannot be written", slog.Any("error", err))
			return exitFailure
		}
		return r.say(string(out))
	}
	body, err := faces.Joined(items)
	if err != nil {
		r.log.Error("the pages cannot be joined", slog.Any("error", err))
		return exitFailure
	}
	return r.print(cmd, answer{status: 200, body: body}, format, g.columns)
}

// lines prints the items of one page, one on each line.
func (r *runner) lines(body []byte) int {
	items, next, err := faces.Page(body)
	if err != nil {
		r.log.Error("the answer is not a page", slog.Any("error", err))
		return exitFailure
	}
	out, err := faces.Lines(items)
	if err != nil {
		r.log.Error("the items cannot be written", slog.Any("error", err))
		return exitFailure
	}
	if next != "" {
		defer r.log.Info("there are more: give --cursor to read the next page", slog.String("--cursor", next))
	}
	return r.say(string(out))
}
