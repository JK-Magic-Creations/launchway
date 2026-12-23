package contract

import (
	"regexp"
	"slices"
	"strings"
)

// The keys of the contract that say what an operation is for the faces (the command line, the agents' endpoint) and the ledger.
const (
	// bodyKey is the mark of an operation whose request body is raw bytes (bodyBytes), the one form of body that is not JSON.
	bodyKey = "x-launchway-body"
	// answerKey is the mark of an operation whose success answer is a file (bodyBytes), not JSON.
	answerKey        = "x-launchway-answer"
	safetyKey        = "x-launchway-safety"
	mcpKey           = "x-launchway-mcp"
	sessionKey       = "x-launchway-session"
	recordsKey       = "x-launchway-records"
	recordsReasonKey = "x-launchway-records-reason"
	unitKey          = "x-launchway-unit"
	waitKey          = "x-launchway-wait"
	minReason        = 20
)

// BytesClass is the route class of the operations that take bytes as their body, and of nothing else; BytesHeader is the header that
// carries the SHA-256 of the bytes, in lower-case hexadecimal.
const (
	BytesClass  = "bytes"
	BytesHeader = "X-Content-SHA256"
	bodyBytes   = "bytes"
)

// AnswerMedia are the media types an operation of bytes may answer with, and nothing else: a file of a customer's is never given with
// a type a browser would run (text/html, an image of SVG, a script), so what is not text of a log is application/octet-stream.
func AnswerMedia() []string { return []string{"application/octet-stream", "text/plain"} }

// Safeties are the values of x-launchway-safety.
func Safeties() []string {
	return []string{SafetyRead, SafetyChange, SafetyDestructive, SafetyDecision}
}

// SafeMethodExceptions are the operations whose method is safe and that change something all the same, each with the reason. The
// list is closed: a new entry is a change to this file and to the test that pins it, so it is seen in review. Such an operation is a
// change (never a read) and declares what it records.
func SafeMethodExceptions() map[string]string {
	return map[string]string{
		"claimStationItems": "a GET that gives the next item to a Station and raises the fence of its claim; to move to a POST",
	}
}

// readMarks reads the marks of an operation from its raw form. What is not well formed reads as absent or as its safest meaning; the
// lint (marks) is what refuses it.
func readMarks(op *Operation, raw node) {
	op.Safety = getString(raw, safetyKey)
	if m := getNode(raw, delegationKey); m != nil {
		op.Delegation = &DelegationMark{Area: getString(m, "area"), Person: getString(m, "person"), Irreversible: getBool(m, "irreversible")}
	}
	if m := getNode(raw, mcpKey); m != nil {
		if v, ok := m["expose"].(bool); ok && !v {
			op.MCPHidden = true
		}
		op.MCPReason = getString(m, "reason")
	}
	if _, ok := raw[recordsKey].([]any); ok {
		op.RecordsDeclared = true
		op.Records = getStrings(raw, recordsKey)
	}
	op.RecordsReason = getString(raw, recordsReasonKey)
	op.NoUnit = getString(raw, unitKey) == "none"
	if w := getNode(raw, waitKey); w != nil {
		op.Wait = &WaitSpec{Field: getString(w, "field"), While: getString(w, "while")}
	}
}

// kindGrammar is the grammar of a kind of the ledger: words in lower case joined by dots, each with letters, digits and underscores.
var kindGrammar = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)

// marks holds the three marks to their rules. A mark that is missing fails: nothing is allowed by default.
func (l *linter) marks(id string, op Operation) {
	raw := l.doc.rawOperation(op)
	l.safety(id, op, raw)
	l.mcpMark(id, raw)
	l.sessionMark(id, op, raw)
	l.recordsMark(id, op, raw)
	l.unitMark(id, op, raw)
	l.waitMark(id, op, raw)
}

// waitMark holds x-launchway-wait to what a caller can act on: a POST that answers 201 with the field and the value to wait out.
func (l *linter) waitMark(id string, op Operation, raw node) {
	if _, declared := raw[waitKey]; !declared {
		return
	}
	if op.Wait == nil || op.Wait.Field == "" || op.Wait.While == "" {
		l.add(id, "wait", "%s names a field and the value of it to wait out", waitKey)
	}
	if op.Method != "POST" || op.Success() != 201 {
		l.add(id, "wait", "%s is for a POST that answers 201 with the Location of what it made", waitKey)
	}
}

// safety requires x-launchway-safety, and holds it to the method: a safe method is a read and nothing else is; a deletion or a purge
// is destructive or a decision; a step of a ceremony is a change.
func (l *linter) safety(id string, op Operation, raw node) {
	v, declared := raw[safetyKey]
	text, isText := v.(string)
	switch {
	case !declared:
		l.add(id, "safety", "%s is required: one of %s", safetyKey, strings.Join(Safeties(), ", "))
		return
	case !isText || !slices.Contains(Safeties(), text):
		l.add(id, "safety", "%s is one of %s", safetyKey, strings.Join(Safeties(), ", "))
		return
	}
	l.safetyFitsMethod(id, op, text)
	l.safetyFitsKind(id, op, text)
}

// StepUpFinishes are the two operations that finish a step-up: they end a session and start a new one that proves a passkey was used
// now, and are no decision. The list is exact: a path that holds step-up is not enough.
func StepUpFinishes() []string { return []string{"finishMemberStepUp", "finishOperatorStepUp"} }

// safetyFitsMethod holds a safety to the method: a read is a safe method, and a safe method is a read except the named exceptions.
func (l *linter) safetyFitsMethod(id string, op Operation, text string) {
	read := text == SafetyRead
	_, claims := SafeMethodExceptions()[op.ID]
	switch {
	case claims && read:
		l.add(id, "safety", "%s changes something though it is a %s, so it is not read", id, op.Method)
	case read && !op.Safe():
		l.add(id, "safety", "%s is read only on a route that does not change anything (GET or HEAD); %s changes things", safetyKey, op.Method)
	case !read && op.Safe() && !claims:
		l.add(id, "safety", "a %s route only reads, so %s is read", op.Method, safetyKey)
	}
}

// safetyFitsKind holds a safety to what the operation is: a deletion or a purge, a step of a ceremony, an issuer of a credential.
func (l *linter) safetyFitsKind(id string, op Operation, text string) {
	switch {
	case (op.Method == "DELETE" || strings.Contains(strings.ToLower(op.ID), "purge")) && text != SafetyDestructive && text != SafetyDecision:
		l.add(id, "safety", "a deletion or a purge is %s or %s, not %s", SafetyDestructive, SafetyDecision, text)
	case op.Ceremony != "" && text != SafetyChange:
		l.add(id, "safety", "a step of a ceremony is %s, not %s", SafetyChange, text)
	case op.IssuesCredential && op.Ceremony == "" && !slices.Contains(StepUpFinishes(), op.ID) && text != SafetyDecision:
		l.add(id, "safety", "an operation that issues a credential and is no step of a ceremony or of a step-up is %s, not %s", SafetyDecision, text)
	}
}

// mcpMark holds x-launchway-mcp to {expose: false, reason}: an operation is a tool when it is eligible, and eligibility is computed,
// so it can be hidden here and never forced.
func (l *linter) mcpMark(id string, raw node) {
	v, declared := raw[mcpKey]
	if !declared {
		return
	}
	m, isNode := v.(map[string]any)
	if !isNode {
		l.add(id, "mcp", "%s is {expose: false, reason: ...}, or is left out", mcpKey)
		return
	}
	for _, k := range sortedKeys(m) {
		if k != "expose" && k != "reason" {
			l.add(id, "mcp", "%s has the key %s; it has expose and reason", mcpKey, k)
		}
	}
	switch expose, isBool := m["expose"].(bool); {
	case !isBool:
		l.add(id, "mcp", "%s needs expose: false", mcpKey)
	case expose:
		l.add(id, "mcp", "%s expose: true is refused: whether an operation is a tool is computed from the contract, never asserted", mcpKey)
	}
	if len(strings.TrimSpace(getString(m, "reason"))) < minReason {
		l.add(id, "mcp", "%s needs a reason of at least %d characters for why the operation is no tool", mcpKey, minReason)
	}
}

// sessionMark holds x-launchway-session to a sentence, on a route that needs authentication, takes no bearer token and lets no
// delegation stand in for the person: on any other route it would say something that is not so.
func (l *linter) sessionMark(id string, op Operation, raw node) {
	if _, declared := raw[sessionKey]; !declared {
		return
	}
	switch {
	case op.Bearer || op.Auth != "required":
		l.add(id, "session", "%s is for a route that needs authentication and takes no bearer token", sessionKey)
	case op.Delegable():
		l.add(id, "session", "%s goes with no delegation of an area: a token with one would reach the route", sessionKey)
	case len(strings.TrimSpace(op.SessionReason)) < minReason:
		l.add(id, "session", "%s is a reason of at least %d characters for why the route takes no token", sessionKey, minReason)
	}
}

// recordsMark requires every operation that changes something to say which kinds of the ledger it writes, or why it writes none of
// its own. A read declares none: a read that is recorded says so with x-launchway-recorded-read.
func (l *linter) recordsMark(id string, op Operation, raw node) {
	v, declared := raw[recordsKey]
	_, hasReason := raw[recordsReasonKey]
	if _, claims := SafeMethodExceptions()[op.ID]; op.Safe() && !claims {
		if declared || hasReason {
			l.add(id, "records", "a %s route changes nothing: it declares no %s (a recorded read says so with x-launchway-recorded-read)", op.Method, recordsKey)
		}
		return
	}
	list, isList := v.([]any)
	switch {
	case !declared:
		l.add(id, "records", "%s is required on an operation that changes something: the list of kinds it writes, or [] with %s", recordsKey, recordsReasonKey)
		return
	case !isList:
		l.add(id, "records", "%s is a list of kinds of the ledger", recordsKey)
		return
	}
	l.kinds(id, list)
	switch {
	case len(list) == 0 && len(strings.TrimSpace(getString(raw, recordsReasonKey))) < minReason:
		l.add(id, "records", "an empty %s needs %s of at least %d characters", recordsKey, recordsReasonKey, minReason)
	case len(list) != 0 && hasReason:
		l.add(id, "records", "%s goes with an empty %s only", recordsReasonKey, recordsKey)
	}
}

// kinds checks the names of the kinds an operation lists: each is in the grammar of a kind, and none twice.
func (l *linter) kinds(id string, list []any) {
	seen := map[string]bool{}
	for _, e := range list {
		kind, isText := e.(string)
		switch {
		case !isText || !kindGrammar.MatchString(kind):
			l.add(id, "records", "%s names a kind in lower-case words joined by dots, such as pipelines.pipeline_created", recordsKey)
		case seen[kind]:
			l.add(id, "records", "%s names %s twice", recordsKey, kind)
		}
		seen[kind] = true
	}
}

// UnitlessOperations are the operations that run without the unit of work the door opens for an operation inside an Organization,
// each with the reason. The door still authenticates, limits and authorizes them; the handler is given no transaction, because what
// it does is to run other operations, each of which opens its own. A longer list is a change to the test that pins it.
func UnitlessOperations() map[string]string {
	return map[string]string{"mcpCall": "it runs the operation behind a tool through the door, which opens that operation's own unit; one held open around it would take a second connection while it waits for the first"}
}

// unitMark holds x-launchway-unit to the one operation the list names: the mark is none, on a POST inside an Organization, and an
// operation of the list has it.
func (l *linter) unitMark(id string, op Operation, raw node) {
	v, declared := raw[unitKey]
	_, listed := UnitlessOperations()[op.ID]
	switch {
	case !declared && listed:
		l.add(id, "unit", "%s is none on this operation", unitKey)
	case !declared:
		return
	case v != "none":
		l.add(id, "unit", "%s is none, or is left out", unitKey)
	case !listed:
		l.add(id, "unit", "%s is for the operations the kernel names, and %s is not one", unitKey, op.ID)
	case op.Scope != "organization" || op.Method != "POST":
		l.add(id, "unit", "%s is for a POST inside an Organization", unitKey)
	}
}
