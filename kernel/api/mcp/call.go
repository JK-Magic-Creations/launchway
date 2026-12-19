package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

type callParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

func readCall(params json.RawMessage) (callParams, bool) {
	var p callParams
	dec := json.NewDecoder(bytes.NewReader(params))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil || p.Name == "" {
		return callParams{}, false
	}
	return p, true
}

// call runs a tool: it finds the tool in the set the contract makes (a tool that is hidden, ineligible or a decision is not in it, and
// answers as an unknown one), refuses a destructive one that was not confirmed, builds the request the command line would build, and
// runs it through the door as the caller. The set is never narrowed by what the caller listed: the door decides.
func (e *Endpoint) call(ctx context.Context, in *api.Inner, set *toolSet, m message, v, contractVersion string) answer {
	p, ok := readCall(m.Params)
	if !ok {
		return fail(m.ID, codeInvalidParams, "The call needs the name of a tool.")
	}
	t := set.byName[p.Name]
	if t == nil {
		return fail(m.ID, codeInvalidParams, "There is no such tool.")
	}
	req, problem := t.request(p.Arguments, in.Slug())
	if problem != "" {
		return succeed(m.ID, e.finish(v, contractVersion, toolError(problem)))
	}
	ans, err := in.Do(ctx, api.InnerRequest{
		Tool: t.name, Client: clientName(m), Operation: t.op.ID, Method: req.Method, Path: req.Path, Query: req.Query,
		IdempotencyKey: req.Header.Get("Idempotency-Key"), IfMatch: req.Header.Get("If-Match"), Body: req.Body, MaxAnswer: int(e.opts.MaxAnswer),
	})
	if err != nil {
		return succeed(m.ID, e.finish(v, contractVersion, toolError("The call could not be made.")))
	}
	return succeed(m.ID, e.finish(v, contractVersion, resultOf(v, t, ans, e.opts.MaxAnswer)))
}

// clientName is what the client called itself in the _meta of a request of the stateless version, a hint that nobody checked.
func clientName(m message) string {
	info, ok := meta(m.Params)[metaClientInfo].(map[string]any)
	if !ok {
		return ""
	}
	name, ok := info["name"].(string)
	if !ok {
		return ""
	}
	return name
}

// toolError is the result of a call that went wrong: the text is the server's own words, so the client's model can read it, and
// never a value that was sent.
func toolError(text string) map[string]any {
	return map[string]any{"content": []any{textPart(text)}, "isError": true}
}

func textPart(text string) map[string]any { return map[string]any{"type": "text", "text": text} }

// request makes the request of the call: the arguments are checked against what the tool takes (an argument it does not take is
// refused, and so is organization: the Organization is the one of the endpoint's path), a destructive tool must be confirmed by name,
// and the command line's own rules build the path, the query, the headers and the body. The second value is the text of the refusal.
func (t *tool) request(args map[string]any, slug string) (faces.Request, string) {
	if text := t.refuse(args); text != "" {
		return faces.Request{}, text
	}
	in := faces.Input{Organization: slug, Flags: map[string]string{}}
	for _, p := range t.cmd.Positionals {
		s, ok := args[p.Name].(string)
		if !ok {
			return faces.Request{}, fmt.Sprintf("The argument %s is needed, as text.", p.Name)
		}
		in.Args = append(in.Args, s)
	}
	for name, f := range t.flags {
		raw, given := args[name]
		if !given {
			continue
		}
		s, ok := flagText(raw, f.List)
		if !ok {
			return faces.Request{}, fmt.Sprintf("The argument %s is not of the type the tool takes.", name)
		}
		in.Flags[f.Name] = s
	}
	if body, given := args[inputBody]; given {
		raw, err := json.Marshal(body)
		if err != nil {
			return faces.Request{}, "The body is not JSON."
		}
		in.Body = raw
	}
	req, err := t.cmd.Request(in)
	var usage *faces.UsageError
	if errors.As(err, &usage) {
		return faces.Request{}, inputWords(usage)
	}
	if err != nil {
		return faces.Request{}, "The arguments do not fit the tool."
	}
	return req, ""
}

// refuse is the check before the door: the names of the arguments, and the confirmation of a tool that removes something.
func (t *tool) refuse(args map[string]any) string {
	for name := range args {
		if !t.takes(name) {
			return "The tool takes no argument of that name."
		}
	}
	if t.op.Safety == "destructive" {
		if c, ok := args[inputConfirm].(string); !ok || c != t.name {
			return "This tool removes something: set confirm to the name of the tool, " + t.name + ", to run it."
		}
	}
	return ""
}

func (t *tool) takes(name string) bool {
	if name == inputBody {
		return t.cmd.TakesBody
	}
	if name == inputConfirm {
		return t.op.Safety == "destructive"
	}
	if _, ok := t.flags[name]; ok {
		return true
	}
	for _, p := range t.cmd.Positionals {
		if p.Name == name {
			return true
		}
	}
	return false
}

// flagText writes a value of an argument as the text of a flag: text, a number, true or false, and a list as its items separated by
// commas.
func flagText(v any, list bool) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case json.Number:
		return x.String(), true
	case bool:
		return strconv.FormatBool(x), true
	case []any:
		if !list {
			return "", false
		}
		parts := make([]string, len(x))
		for i, item := range x {
			s, ok := flagText(item, false)
			if !ok {
				return "", false
			}
			parts[i] = s
		}
		return strings.Join(parts, ","), true
	}
	return "", false
}

// resultOf makes the result of a tool from the door's answer. What the answer holds is data that others wrote: with a typed output it
// is put into the structured content as it came, once, and the text part says so and holds none of it; for a client that has no
// structured content it is the one text part, cleaned of what could move a terminal. It is nowhere else.
func resultOf(v string, t *tool, ans api.InnerAnswer, limit int64) map[string]any {
	if ans.Cut {
		return toolError(tooLarge(t, limit))
	}
	ok := ans.Status >= 200 && ans.Status < 300
	if len(ans.Body) == 0 {
		text := "Done."
		if !ok {
			text = "The call was refused with status " + strconv.Itoa(ans.Status) + "."
		}
		return withRetry(map[string]any{"content": []any{textPart(text)}, "isError": !ok}, ans, ok)
	}
	if ok && structured(v) && t.output != nil && json.Valid(ans.Body) {
		return map[string]any{"content": []any{textPart("The result is in structuredContent.")}, "structuredContent": json.RawMessage(ans.Body), "isError": false}
	}
	return withRetry(map[string]any{"content": []any{textPart(string(faces.CleanJSON(ans.Body)))}, "isError": !ok}, ans, ok)
}

func withRetry(res map[string]any, ans api.InnerAnswer, ok bool) map[string]any {
	if n := retryAfter(ans.RetryAfter); !ok && n > 0 {
		res["_meta"] = map[string]any{"launchway/retryAfterSeconds": n}
	}
	return res
}

// tooLarge is what a caller is told when the answer was larger than the endpoint keeps: to ask for less, by the tool's own inputs that
// page the answer when it has them.
func tooLarge(t *tool, limit int64) string {
	text := fmt.Sprintf("The answer is larger than %d bytes, which is the most this endpoint returns.", limit)
	_, limited := t.flags["limit"]
	_, paged := t.flags["cursor"]
	switch {
	case limited && paged:
		return text + " Ask for fewer items with the input limit, and read on with the input cursor."
	case limited:
		return text + " Ask for fewer items with the input limit."
	case paged:
		return text + " Read it in pages with the input cursor."
	}
	return text + " Ask for less: this tool has no input that pages its answer, so narrow what it is asked for."
}

// inputWords says a usage error of the request in the words of a tool: its inputs as the tool's schema names them, never the flags of
// the command line.
func inputWords(e *faces.UsageError) string {
	name := e.Wire
	if e.Source == faces.FromBody && name != "body" {
		name = "body." + name
	}
	switch e.Kind {
	case faces.UsageRequired:
		return fmt.Sprintf("The input %s is needed.", name)
	case faces.UsageValue:
		return fmt.Sprintf("The input %s must be %s.", name, e.Expect)
	case faces.UsageArgument:
		return fmt.Sprintf("The input %s is empty or holds a character a path cannot hold.", name)
	case faces.UsageBody:
		if e.Expect == "an object" {
			return "The input body must be a JSON object."
		}
		return "The input body is not JSON."
	}
	return "The inputs do not fit the tool."
}

func retryAfter(text string) int {
	n, err := strconv.Atoi(text)
	if err != nil || n < 1 {
		return 0
	}
	return n
}
