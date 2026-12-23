package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/apidb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/door"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// IdempotencyTTL is how long the answer to a key is remembered.
const IdempotencyTTL = 24 * time.Hour

func (p *pipe) newCall() *Call {
	c := &Call{
		RequestID: p.rq.id, Principal: p.principal, op: p.rt.op, values: p.values,
		codec: p.s.codec, clk: p.s.cfg.Clock, filter: filterOf(p.query), org: p.values["org"], address: p.rq.addr, reading: p.rq.reading, rule: p.s.network.Describe(), may: p.may, stepped: p.stepped, holds: p.holds, delegation: p.delegation,
	}
	// Only a caller the server authenticated is given the installation: the lint refuses a route that changes something and needs no
	// authentication, and this holds even for one that slipped by.
	if p.rt.op.Scope == "global" && !p.rt.op.Safe() && p.s.cfg.Platform != nil && p.principal.valid() {
		kind := p.rt.globalKind
		c.platform = func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error {
			return p.s.cfg.Platform.Work(ctx, kind, p.caller(), fn)
		}
	}
	return c
}

// execute runs the handler. A route inside an Organization runs in the transaction the door opens for the Organization of the
// route (read-only for a safe method), so the handler is handed a bound transaction and has no other way to the database; the
// idempotency key, when there is one, is claimed and the answer stored in that same transaction, and for a method that can change
// something the door ends the call in it with one entry of the ledger when the end of the handler's unit of work found a change.
func (p *pipe) execute(ctx context.Context) *response {
	call := p.newCall()
	ctx = p.withProof(ctx)
	if p.rt.op.NoUnit {
		return p.unitless(ctx, call)
	}
	if p.rt.op.Scope != "organization" {
		caller := p.caller()
		resp, err := p.invoke(door.As(ctx, *caller), &OrgCall{Call: call}, call)
		if err != nil {
			if p.rt.op.Ceremony != "" && errors.Is(err, ErrUnauthenticated) {
				p.refusedCeremony(ctx)
			}
			return p.s.problem(p.rq, asProblem(err, false))
		}
		return resp
	}
	if p.rt.op.RecordedRead != "" {
		return p.recordedRead(ctx, call)
	}
	var out *response
	err := door.Org(ctx, p.scope, p.rt.op.Safe(), p.s.cfg.Recorder, p.unit(), p.caller(), func(ctx context.Context, tx tenancy.Tx, u *work.Unit) (bool, error) {
		if herr := p.holdCaller(ctx, tx); herr != nil {
			return false, herr
		}
		oc := &OrgCall{Call: call, Unit: u, scope: p.scope}
		var rerr error
		if key, has := p.values["header:idempotency-key"]; has && p.rt.op.Idempotency != "none" {
			out, rerr = p.withKey(ctx, tx, oc, key)
		} else {
			out, rerr = p.invoke(ctx, oc, call)
		}
		// A replay repeats an answer and changes nothing: the door ends no call for it. Whether anything else changed is the
		// door's own finding (the end of the unit), never the handler's.
		return rerr == nil && out.replayed, rerr
	})
	out, err = p.afterUnit(ctx, out, err)
	if err != nil {
		// A claim that waited for a concurrent request with the same key and ran out of lock time is a busy server like any other
		// lock timeout (unavailable, retry); it is never reported as an answer about the key, which cannot be known.
		err = p.refusedPush(ctx, err)
		p.refusedTool(err)
		return p.s.problem(p.rq, asProblem(err, true))
	}
	return out
}

// refusedPush answers a push that an operation made and the rules of the refs refused: with the words of the refusal, and with its entry in the
// ledger, written outside the unit that was undone. The entries of a caller are bounded as the denials are: the first of a minute one by one,
// and the rest counted. An entry that cannot be written fails the request, as it does in the unit.
func (p *pipe) refusedPush(ctx context.Context, err error) error {
	var refused *RefusedPush
	if !errors.As(err, &refused) {
		return err
	}
	if refused.Record != nil {
		if rerr := p.s.denials.refused(ctx, p.scope, *p.caller(), *refused.Record); rerr != nil {
			return rerr
		}
	}
	if refused.Answer != nil {
		return refused.Answer
	}
	return NewError("unprocessable", refused.Message)
}

// refusedTool records the refusal of a call through the tools endpoint that the operation itself made, as the door records its own: what an
// agent tries again and again shows in the Organization's ledger, the first of a minute one by one and the rest counted.
func (p *pipe) refusedTool(err error) {
	if !p.mcp {
		return
	}
	var e *Error
	if errors.Is(err, ErrDenied) || errors.As(err, &e) && (e.Code() == "forbidden" || e.Code() == "step_up_required") {
		p.s.denials.offer(denial{scope: p.scope, caller: *p.caller(), at: p.s.cfg.Clock.Now()})
	}
}

// afterUnit runs what the handler left for after its unit (Later, or the opener of a File): the unit has ended and committed, so the
// bytes move now, with no transaction of the request open. It changes nothing when the unit failed or left nothing.
func (p *pipe) afterUnit(ctx context.Context, out *response, err error) (*response, error) {
	if err != nil || out == nil || out.later == nil {
		return out, err
	}
	return out.later(door.As(ctx, *p.caller()))
}

// recordedRead runs a read whose reading is recorded (x-launchway-recorded-read), in a transaction the door opens read-write, and
// writes the read's entry in that same transaction after the handler and before the answer is sent: a read that cannot be recorded
// is not answered, and an answered read has its entry, or, past the first ReadIndividually of a windowed read in a minute, its
// place in the minute's count. The count of the caller's window that ended before this read is written once the read's own
// transaction is over.
func (p *pipe) recordedRead(ctx context.Context, call *Call) *response {
	caller := *p.caller()
	var out *response
	var ended *window
	err := door.ReadUnit(ctx, p.scope, p.s.cfg.Recorder, p.unit(), caller, func(ctx context.Context, u *work.Unit) error {
		var rerr error
		out, rerr = p.invoke(ctx, &OrgCall{Call: call, Unit: u, scope: p.scope}, call)
		return rerr
	}, func(ctx context.Context, tx tenancy.Tx) error {
		individual := true
		if p.rt.op.RecordedRead == contract.RecordedWindowed {
			individual, ended = p.s.denials.read(p.scope, caller, p.s.cfg.Clock.Now())
		}
		if !individual {
			return nil
		}
		target := call.read
		if target.ID == uuid.Nil {
			target = entry.TargetOfCall(p.org.ID())
		}
		return p.s.cfg.Recorder.Record(ctx, tx, p.scope, entry.Entry{Kind: KindRead, Target: target, Facts: call.readFacts})
	})
	p.s.denials.writeCount(ctx, p.s.denials.reads, ended)
	// The read is recorded and committed before a byte of it is read, so a read that cannot be recorded gives nothing.
	out, err = p.afterUnit(ctx, out, err)
	if err != nil {
		return p.s.problem(p.rq, asProblem(err, true))
	}
	return out
}

// invoke calls the handler and makes the answer from what it returned.
func (p *pipe) invoke(ctx context.Context, oc *OrgCall, call *Call) (*response, error) {
	if p.upload != nil {
		oc.upload = *p.upload
	}
	value, err := p.rt.bind.run(ctx, oc, p.body, p.hasBody)
	if err != nil {
		return nil, err
	}
	if f, isFile := value.(File); isFile && p.rt.bind.file {
		return &response{later: func(ctx context.Context) (*response, error) {
			o, oerr := p.openFile(ctx, f)
			if oerr != nil {
				return nil, oerr
			}
			return &response{status: o.status, file: o}, nil
		}}, nil
	}
	if call.refuses() {
		return &response{later: func(context.Context) (*response, error) { return nil, call.refusal }}, nil
	}
	if call.later != nil {
		return &response{later: func(ctx context.Context) (*response, error) {
			after, aerr := call.later(ctx)
			if aerr != nil {
				return nil, aerr
			}
			return p.success(call, after)
		}}, nil
	}
	if call.away != nil {
		if op := p.rt.op; op.Safe() || op.Scope != "organization" || op.Idempotency != "none" {
			return nil, internal().WithCause(fmt.Errorf("%s records after its unit, which only a change in an Organization that takes no idempotency key may", op.ID))
		}
		return &response{later: func(ctx context.Context) (*response, error) { return p.secondUnit(ctx, call) }}, nil
	}
	return p.success(call, value)
}

// laterUnits is Server.laterUnit for a server with the life given.
func laterUnits(life context.Context) func(run func(ctx context.Context) error) error {
	return func(run func(ctx context.Context) error) error {
		ctx, stop := context.WithTimeout(life, LaterUnitTime)
		defer stop()
		return run(ctx)
	}
}

// lastLook runs what LastLook left, in a read-only unit of its own.
func (p *pipe) lastLook(ctx context.Context, call *Call) error {
	look := call.look
	call.look = nil
	if look == nil {
		return nil
	}
	return door.Org(ctx, p.scope, true, p.s.cfg.Recorder, p.unit(), p.caller(), func(ctx context.Context, _ tenancy.Tx, u *work.Unit) (bool, error) {
		return false, look(ctx, u)
	})
}

// secondUnit runs the two steps of LaterUnit: away with no transaction open, and record in a unit of its own that has the life of the
// server and not of the request, so the caller's leaving does not end it.
func (p *pipe) secondUnit(ctx context.Context, call *Call) (*response, error) {
	away, record := call.away, call.record
	call.away, call.record = nil, nil
	// The first unit held the session of the caller, and lets go of it when it commits. A sign-out that waited for it is answered then, and
	// nothing more may come of the session: the work outside does not start.
	if e := p.credentialStands(ctx); e != nil {
		return nil, e
	}
	if err := p.lastLook(ctx, call); err != nil {
		return nil, err
	}
	if err := away(ctx); err != nil {
		return nil, err
	}
	var out *response
	err := p.s.laterUnit(func(ctx context.Context) error {
		return door.Org(ctx, p.scope, false, p.s.cfg.Recorder, p.unit(), p.caller(), func(ctx context.Context, _ tenancy.Tx, u *work.Unit) (bool, error) {
			// A run of record starts with nothing of what was left before it. Nothing runs record twice today: this door asks for no rerun.
			call.later, call.away, call.record, call.look, call.refusal = nil, nil, nil, nil, nil
			value, err := record(ctx, &OrgCall{Call: call, Unit: u, scope: p.scope})
			if err == nil && (call.away != nil || call.later != nil) {
				err = internal().WithCause(fmt.Errorf("the second unit of %s left work for later", p.rt.op.ID))
			}
			if err != nil {
				return false, err
			}
			if call.refuses() {
				return false, nil
			}
			out, err = p.success(call, value)
			return false, err
		})
	})
	if err != nil {
		p.s.cfg.Logger.Error("a change was made and its record was not written; the job of the operation records it", "operation", p.rt.op.ID, "request", p.rq.id, "error", err)
		return nil, err
	}
	return out, call.refusal
}

// refuses says whether the unit is kept and the answer is an error (KeepAndRefuse).
func (c *Call) refuses() bool { return c.refusal != nil }

func (p *pipe) success(call *Call, value any) (*response, error) {
	op := p.rt.op
	status := call.status
	if status == 0 {
		status = op.Success()
	}
	spec, declared := op.Responses[status]
	if !declared || status < 200 || status > 299 {
		return nil, internal().WithCause(fmt.Errorf("the handler of %s answered %d, which the contract does not declare", op.ID, status))
	}
	resp := &response{status: status, media: "application/json", etag: call.etag, location: call.location, cookies: call.cookies}
	if !safeHeader(resp.etag) || !safeHeader(resp.location) {
		return nil, internal().WithCause(errors.New("the handler set a header value that is not plain"))
	}
	if bodyless(status, spec) {
		return resp, nil
	}
	body, err := json.Marshal(value)
	if err != nil {
		return nil, internal().WithCause(err)
	}
	resp.body = body
	if !p.s.cfg.UncheckedResponses && spec.Schema != nil {
		if cerr := p.checkResponse(spec.Schema, body); cerr != nil {
			return nil, cerr
		}
	}
	if op.Method == http.MethodGet && resp.etag != "" && matchesETag(p.r.Header.Get("If-None-Match"), resp.etag, true) {
		return &response{status: http.StatusNotModified, etag: resp.etag}, nil
	}
	return resp, nil
}

// bodyless is an answer that carries no body: 204, and 202 where the contract declares no schema for it.
func bodyless(status int, spec contract.Response) bool {
	return status == http.StatusNoContent || (status == http.StatusAccepted && spec.Schema == nil)
}

func (p *pipe) checkResponse(schema map[string]any, body []byte) error {
	value, err := parseJSON(body)
	if err != nil {
		return internal().WithCause(err)
	}
	if bad := p.s.doc.Validate(schema, value); len(bad) > 0 {
		return internal().WithCause(fmt.Errorf("the response of %s does not fit the contract: %s %s", p.rt.op.ID, bad[0].Pointer, bad[0].Message))
	}
	return nil
}

// fingerprint names the request a key was used for: the operation, where it points and what it carries.
func (p *pipe) fingerprint() string {
	parts := []string{p.rt.op.ID}
	var paths []string
	for k, v := range p.values {
		if strings.HasPrefix(k, "path:") {
			paths = append(paths, k+"="+v)
		}
	}
	sort.Strings(paths)
	parts = append(parts, strings.Join(paths, "&"), fingerprintQuery(p), string(p.body))
	if p.upload != nil {
		parts = append(parts, p.upload.SHA256)
	}
	return hashParts(parts)
}

func fingerprintQuery(p *pipe) string {
	var q []string
	for k, v := range p.query {
		q = append(q, k+"="+v)
	}
	sort.Strings(q)
	return strings.Join(q, "&")
}

// storedAnswer is what a key keeps of the first request and its answer, sealed as one value: the fingerprint of the request, so a
// reuse of the key for another request is told apart, and the answer, so a retry gets it.
type storedAnswer struct {
	Fingerprint string `json:"f"`
	Body        []byte `json:"b,omitempty"`
	ETag        string `json:"e,omitempty"`
	Location    string `json:"l,omitempty"`
}

// withKey runs the handler under an idempotency key, in the transaction of the effect. Expired keys are not removed here (a job
// does that, see purge.go); a claim takes over the row of an expired key. The key is claimed first: a second request with the
// same key that arrives while the first is running waits on the claim (the unique index), and when the first commits, finds the
// key held and replays the stored answer; when it fails, the claim goes with the rollback and the second runs.
func (p *pipe) withKey(ctx context.Context, tx tenancy.Tx, oc *OrgCall, key string) (*response, error) {
	q := apidb.New(tx)
	org := p.org.ID()
	now := p.s.cfg.Clock.Now()
	hash := p.fingerprint()
	id, err := newID()
	if err != nil {
		return nil, internal().WithCause(err)
	}
	_, err = q.ClaimKey(ctx, apidb.ClaimKeyParams{
		OrgID: org, ID: id, PrincipalRef: p.principal.ID, IdemKey: key, Operation: p.rt.op.ID, Now: now, ExpiresAt: now.Add(IdempotencyTTL),
	})
	switch {
	case err == nil:
		// The Organization's purge schedule starts with its first key: one insert in this transaction, deduplicated after that.
		if p.s.cfg.Jobs != nil {
			if serr := p.s.cfg.Jobs.Subscribe(ctx, tx, p.scope, PurgeKind); serr != nil {
				return nil, fmt.Errorf("start the purge of idempotency keys: %w", serr)
			}
		}
		return p.runAndStore(ctx, tx, oc, q, id, hash)
	case tenancy.IsNoRows(err):
		return p.replay(ctx, tx, q, key, hash, now)
	}
	return nil, err
}

func (p *pipe) runAndStore(ctx context.Context, tx tenancy.Tx, oc *OrgCall, q *apidb.Queries, id uuid.UUID, hash string) (*response, error) {
	resp, err := p.invoke(ctx, oc, oc.Call)
	if err != nil {
		return nil, err
	}
	kept := resp.body
	if oc.kept != nil {
		// What is kept in place of the answer is answered to a retry as the answer, so it has to fit the response the contract declares.
		if spec := p.rt.op.Responses[resp.status]; spec.Schema != nil && !p.s.cfg.UncheckedResponses {
			if cerr := p.checkResponse(spec.Schema, oc.kept); cerr != nil {
				return nil, cerr
			}
		}
		kept = oc.kept
	}
	plain, err := json.Marshal(storedAnswer{Fingerprint: hash, Body: kept, ETag: resp.etag, Location: resp.location})
	if err != nil {
		return nil, internal().WithCause(err)
	}
	sealed, err := p.s.cfg.Crypt.Seal(ctx, tx, p.scope, p.s.answerCol, id, plain)
	clear(plain)
	if err != nil {
		return nil, fmt.Errorf("seal the answer of an idempotency key: %w", err)
	}
	if err = q.CompleteKey(ctx, apidb.CompleteKeyParams{OrgID: p.org.ID(), ID: id, Status: clampInt32(resp.status), AnswerSealed: sealed}); err != nil {
		return nil, err
	}
	return resp, nil
}

// replay answers a key that is already held: the first answer when the request is the same, an error when it is not.
func (p *pipe) replay(ctx context.Context, tx tenancy.Tx, q *apidb.Queries, key, hash string, now time.Time) (*response, error) {
	row, err := q.GetKey(ctx, apidb.GetKeyParams{OrgID: p.org.ID(), PrincipalRef: p.principal.ID, IdemKey: key, Now: now})
	if err != nil {
		return nil, err
	}
	if row.Operation != p.rt.op.ID {
		return nil, reused()
	}
	if row.Status == 0 || row.AnswerSealed.IsZero() {
		return nil, internal().WithCause(errors.New("an idempotency key is held with no answer"))
	}
	plain, err := p.s.cfg.Crypt.Open(ctx, tx, p.scope, p.s.answerCol, row.ID, row.AnswerSealed)
	if err != nil {
		return nil, fmt.Errorf("open the answer of an idempotency key: %w", err)
	}
	var a storedAnswer
	err = json.Unmarshal(plain, &a)
	clear(plain)
	if err != nil {
		return nil, internal().WithCause(err)
	}
	if subtle.ConstantTimeCompare([]byte(a.Fingerprint), []byte(hash)) != 1 {
		return nil, reused()
	}
	return &response{status: int(row.Status), body: a.Body, media: "application/json", etag: a.ETag, location: a.Location, replayed: true}, nil
}

func reused() *Error {
	return NewError("idempotency_key_reuse", "This Idempotency-Key was used for a different request.")
}

// caller says who asked and through what, in the words of the ledger.
// unit says which module the route's unit of work is for, and how the door ends it.
func (p *pipe) unit() door.Unit {
	return door.Unit{Module: p.rt.bind.module, Checker: p.s.cfg.Units, Clock: p.s.cfg.Clock, Report: func(err error) {
		p.s.cfg.Logger.Error("an after-commit function failed", "module", p.rt.bind.module, "error", err)
	}}
}

func (p *pipe) caller() *door.Caller {
	return &door.Caller{Actor: p.actor(), Call: entry.Call{Operation: p.rt.op.ID, Method: p.rt.op.Method, Request: p.rq.id}}
}

// actor is the principal as the ledger names it: a call a tool made in process is named as made through MCP, whatever credential
// it came in with.
func (p *pipe) actor() entry.Actor {
	a := p.principal.actor()
	if p.mcp {
		a.Via = entry.ViaMCP
	}
	if d := p.delegation; d != nil {
		a.Delegation, a.OnBehalfOf = d.ID, d.Maker
	}
	return a
}

// unitless runs the handler of an operation that opens no unit of work (x-launchway-unit: none, which only the operations of
// contract.UnitlessOperations may say). The handler is given the means to run other operations through the door, and a request that
// was itself made that way is refused, so a tool cannot call the endpoint.
func (p *pipe) unitless(ctx context.Context, call *Call) *response {
	if _, inner := innerFactOf(ctx); inner {
		return p.s.problem(p.rq, notFound())
	}
	in := &Inner{s: p.s, authorization: p.r.Header.Get("Authorization"), address: p.rq.addr, principal: p.principal, org: p.org, slug: p.values["path:organization"], edge: edgeOf(p.r)}
	resp, err := p.invoke(context.WithValue(ctx, innerKey{}, in), &OrgCall{Call: call, scope: p.scope}, call)
	if err != nil {
		return p.s.problem(p.rq, asProblem(err, false))
	}
	return resp
}
