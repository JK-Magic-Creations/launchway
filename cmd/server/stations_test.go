package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// peopleAndStations is the authenticator of these tests: a Station's signed request is the real identity part's, whatever else is a
// bearer's. It passes on the two checks the API makes of a Station's credential.
type peopleAndStations struct{ ids *access.Service }

func (p peopleAndStations) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	if api.Credential(ctx) == api.CredentialStation || api.Credential(ctx) == api.CredentialRole {
		return p.ids.Authenticate(ctx, r)
	}
	who, err := bearer{}.Authenticate(ctx, r)
	who.AuthTime = time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC)
	return who, err
}

func (p peopleAndStations) RecheckStationStream(ctx context.Context, r *http.Request, who api.Principal) error {
	return p.ids.RecheckStationStream(ctx, r, who)
}

func (p peopleAndStations) CheckStationBody(ctx context.Context, r *http.Request, who api.Principal, body []byte) error {
	return p.ids.CheckStationBody(ctx, r, who, body)
}

// stationsOrRoles is the authorizer of these tests: the identity part's for a Station, the listed permissions for a caller.
type stationsOrRoles struct {
	ids   *access.Service
	roles holds
}

func (s stationsOrRoles) Authorize(ctx context.Context, req api.AuthzRequest) error {
	if req.Principal.Kind == "station" || req.Principal.Kind == "role" {
		return s.ids.Authorize(ctx, req)
	}
	return s.roles.Authorize(ctx, req)
}

func (s stationsOrRoles) AuthorizeIn(ctx context.Context, u *work.Unit, req api.AuthzRequest) error {
	if req.Principal.Kind == "station" || req.Principal.Kind == "role" {
		return s.ids.AuthorizeIn(ctx, u, req)
	}
	return s.roles.AuthorizeIn(ctx, u, req)
}

// stationWorld is two Organizations in a database, and servers of the cell on it that share a fake clock.
type stationWorld struct {
	t     *testing.T
	setup setup
	clk   *clock.Fake
	// real is the clock of a world that goes by the real time, which has no clk.
	real   clock.Clock
	scopes map[string]tenancy.Scope
	mu     sync.Mutex
	queues []*stations.Queue
	// waiting are the registries of Stations that wait, one for each server.
	waiting []*stations.Waiters
	// ids are the identity parts of the servers, one for each.
	ids []*access.Service
	// parts are the parts each server composed.
	parts []*parts
}

// waitersOf is the registry of Stations waiting on a server.
func (w *stationWorld) waitersOf(server int) *stations.Waiters {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.waiting[server]
}

// organizations makes the Organizations in the setup's database, with their keys, on a cell kept open for the test's queuing.
func organizations(t *testing.T, s setup, clk clock.Clock, slugs ...string) map[string]tenancy.Scope {
	t.Helper()
	pool, err := data.Open(t.Context(), data.Config{URL: s.url, Name: "stations-setup"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	ring, err := crypt.LoadKeyring(s.keyring)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := crypt.New(crypt.Config{Provider: ring, Store: keystore.New(), Refs: crypt.FixedRef(keyRef), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	cell, err := admin.New(admin.Config{Name: "main", Pool: pool, Clock: clk, Participants: participants(keys, &lateBlob{})})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]tenancy.Scope{}
	for _, slug := range slugs {
		org, cerr := cell.Create(t.Context(), admin.CreateParams{Slug: slug})
		if cerr != nil {
			t.Fatal(cerr)
		}
		crypttest.Provision(t, keys, admin.OrgScope(org))
		out[slug] = admin.OrgScope(org)
	}
	return out
}

// startStations starts n servers of the cell on one database with two Organizations, acme and globex. A caller of the bearer's kind
// is Alice, who may manage and read Stations.
func startStations(t *testing.T, n int) (*stationWorld, []*running) {
	t.Helper()
	return startStationsEvery(t, n, 0)
}

// startStationsEvery is startStations with the period of the queue's two jobs given (zero is the default).
func startStationsEvery(t *testing.T, n int, itemsEvery time.Duration) (*stationWorld, []*running) {
	t.Helper()
	return startStationsRoles(t, n, itemsEvery, func(int) bool { return true }, nil)
}

// startStationsWith is startStationsEvery with more modules served (a test's own).
func startStationsWith(t *testing.T, n int, itemsEvery time.Duration, extra []module.Module) (*stationWorld, []*running) {
	t.Helper()
	return startStationsRoles(t, n, itemsEvery, func(int) bool { return true }, extra)
}

// startStationsRoles is startStationsWith with the flag that lets a server record a replica's own acts set or not, by the server's
// number.
func startStationsRoles(t *testing.T, n int, itemsEvery time.Duration, roleEntries func(server int) bool, extra []module.Module) (*stationWorld, []*running) {
	t.Helper()
	return startStationsWired(t, n, roleEntries, wiring{itemsEvery: itemsEvery, extraModules: extra})
}

// startStationsWired is startStationsRoles with the wiring of the servers given, to which the world adds its clock and what it keeps of
// each server.
func startStationsWired(t *testing.T, n int, roleEntries func(server int) bool, given wiring) (*stationWorld, []*running) {
	t.Helper()
	s := newSetup(t)
	w := &stationWorld{t: t, setup: s, clk: clock.NewFake(time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC))}
	w.scopes = organizations(t, s, w.clk, "acme", "globex")
	var asked []string
	var servers []*running
	for i := range n {
		wire := given
		wire.clock = w.clk
		wire.hooksOf = func(ids *access.Service) (api.Authenticator, api.UnitAuthorizer) {
			w.mu.Lock()
			w.ids = append(w.ids, ids)
			w.mu.Unlock()
			roles := holds{asked: &asked, byCaller: map[string][]string{alice: {"stations.manage", "stations.read", "ping.write", "audit.read", "roles.manage", "roles.read"}}}
			return peopleAndStations{ids}, stationsOrRoles{ids: ids, roles: roles}
		}
		wire.composed = func(p *parts) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.queues = append(w.queues, p.stations.queue)
			w.waiting = append(w.waiting, p.stations.waiters)
			w.parts = append(w.parts, p)
		}
		own := s
		own.args = slices.Clone(s.args)
		if roleEntries(i) {
			own.args = append(own.args, "-role-entries-enabled")
		}
		servers = append(servers, startOn(t, own, wire))
	}
	return w, servers
}

// stationQueue queues an item for a pool of an Organization on the server's queue, as code of the kernel does in its own transaction,
// and wakes the Stations that wait for it once it is committed.
func (w *stationWorld) stationQueue(server int, slug string, pool uuid.UUID, labels ...string) uuid.UUID {
	w.t.Helper()
	return w.stationQueueKind(server, slug, pool, "test.step", labels...)
}

// stationQueueKind is stationQueue for a kind of item.
func (w *stationWorld) stationQueueKind(server int, slug string, pool uuid.UUID, kind string, labels ...string) uuid.UUID {
	w.t.Helper()
	w.mu.Lock()
	q := w.queues[server]
	w.mu.Unlock()
	var wakes []func()
	var id uuid.UUID
	scope := w.scopes[slug]
	ctx := actortest.User(w.t.Context(), uuid.New(), uuid.New())
	if err := wall.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		id, err = q.Enqueue(ctx, tx, scope, stations.Item{Pool: pool, Kind: kind, Subject: uuid.New(), Labels: labels}, func(fn func()) error {
			wakes = append(wakes, fn)
			return nil
		})
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	for _, wake := range wakes {
		wake()
	}
	return id
}

// item reads an item of an Organization from the server's queue.
func (w *stationWorld) item(server int, slug string, id uuid.UUID) stations.State {
	w.t.Helper()
	w.mu.Lock()
	q := w.queues[server]
	w.mu.Unlock()
	var out stations.State
	scope := w.scopes[slug]
	if err := wall.InOrg(w.t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		out, err = q.Get(ctx, tx, scope, id)
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	return out
}

// program is a Station program as the real one is written: its own key pair, and a signed request for each call. It does not use the
// server's code for it, so what it signs is the protocol as the contract says it.
type program struct {
	t             *testing.T
	clk           clock.Clock
	pub           ed25519.PublicKey
	key           ed25519.PrivateKey
	org, id, pool uuid.UUID
	version       int
	slug          string
	// scheme is the word before the token in the Authorization header: "Station " when it is empty, "Role " for a replica.
	scheme string
	// typ is the typ claim of its assertions: "role" for a replica, none for a Station.
	typ string
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func newProgram(t *testing.T, clk clock.Clock, slug string) *program {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &program{t: t, clk: clk, pub: pub, key: key, slug: slug, version: 1}
}

// proof is the signature of a join or a rotation: over the kind, the digest of what it binds and the public key.
func proof(kind, bound string, pub ed25519.PublicKey, key ed25519.PrivateKey) string {
	sum := sha256.Sum256([]byte(bound))
	return b64(ed25519.Sign(key, []byte("launchway-station-"+kind+"\n"+b64(sum[:])+"\n"+b64(pub))))
}

// jws signs claims as the compact token of an assertion.
func (p *program) jws(claims map[string]any) string {
	body, err := json.Marshal(claims)
	if err != nil {
		p.t.Fatal(err)
	}
	signed := b64([]byte(`{"alg":"EdDSA","typ":"JWT"}`)) + "." + b64(body)
	return signed + "." + b64(ed25519.Sign(p.key, []byte(signed)))
}

// claims are the claims of a token for a request: its method, path and canonical query, the digest of its body and its key.
func (p *program) claims(method, path, rawQuery, idem string, body []byte) map[string]any {
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		p.t.Fatal(err)
	}
	for _, v := range values {
		slices.Sort(v)
	}
	aud := method + " " + path
	if q := values.Encode(); q != "" {
		aud += "?" + q
	}
	sum := sha256.Sum256(body)
	now := p.clk.Now()
	c := map[string]any{
		"iss": p.id.String(), "sub": p.id.String(), "org": p.org.String(), "kv": p.version, "aud": aud, "bd": b64(sum[:]),
		"iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "jti": uuid.NewString(),
	}
	if idem != "" {
		c["ik"] = idem
	}
	if p.typ != "" {
		c["typ"] = p.typ
	}
	return c
}

// token is the token of a call of the Station for a request.
func (p *program) token(method, target string, body any, headers ...string) string {
	p.t.Helper()
	path, query, _ := strings.Cut(target, "?")
	idem := ""
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i] == "Idempotency-Key" {
			idem = headers[i+1]
		}
	}
	return p.jws(p.claims(method, path, query, idem, jsonOf(p.t, body)))
}

// jsonOf is the bytes of a body: none for nil.
func jsonOf(t *testing.T, body any) []byte {
	t.Helper()
	if body == nil {
		return nil
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// do sends a call of the Station, signed for the request it is, and returns the answer.
func (p *program) do(r *running, method, target string, body any, headers ...string) (int, []byte) {
	p.t.Helper()
	return p.send(r, p.token(method, target, body, headers...), method, target, body, headers...)
}

// send sends a request with a token that was made before, and so for the body and headers it was made for, or not.
func (p *program) send(r *running, token, method, target string, body any, headers ...string) (int, []byte) {
	p.t.Helper()
	var status int
	var answer []byte
	p.exchange(r, token, method, target, body, headers, func(res *http.Response) {
		status = res.StatusCode
		var err error
		if answer, err = io.ReadAll(res.Body); err != nil {
			p.t.Fatal(err)
		}
	})
	return status, answer
}

// exchange sends a request and gives the answer to read to read, then closes it.
func (p *program) exchange(r *running, token, method, target string, body any, headers []string, read func(*http.Response)) {
	p.t.Helper()
	var rd io.Reader
	if raw := jsonOf(p.t, body); raw != nil {
		rd = bytes.NewReader(raw)
	}
	ctx, cancel := context.WithCancel(p.t.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, r.base+target, rd)
	if err != nil {
		p.t.Fatal(err)
	}
	req.Header.Set("Authorization", p.word()+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := r.client.Do(ctx, req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			p.t.Log(cerr)
		}
	}()
	read(res)
}

// events reads the events of a stream until it ends.
func events(t *testing.T, res *http.Response) []string {
	t.Helper()
	var out []string
	sc := bufio.NewScanner(res.Body)
	event := ""
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: ") && event != "":
			out = append(out, event+" "+strings.TrimPrefix(line, "data: "))
			if event == "close" {
				return out
			}
			event = ""
		}
	}
	return out
}

// claim claims with the Station program on a server and returns the items its stream told (none when it said empty).
func (p *program) claim(r *running, query string) (int, []access.StationItem) {
	p.t.Helper()
	target := "/v1/organizations/" + p.slug + "/station-claims" + query
	var status int
	var items []access.StationItem
	p.exchange(r, p.token("GET", target, nil), "GET", target, nil, nil, func(res *http.Response) {
		status = res.StatusCode
		if status != 200 {
			return
		}
		for _, e := range events(p.t, res) {
			if payload, ok := strings.CutPrefix(e, "claimed "); ok {
				var c access.StationClaimed
				if err := json.Unmarshal([]byte(payload), &c); err != nil {
					p.t.Fatal(err)
				}
				items = append(items, c.Items...)
			}
		}
	})
	return status, items
}

// join makes the Station's identity with a join code on a server.
func (p *program) join(r *running, code string) (int, []byte) {
	p.t.Helper()
	joinBody := jsonOf(p.t, map[string]string{"code": code, "public_key": b64(p.pub), "proof": proof("join", code, p.pub, p.key)})
	req, err := http.NewRequestWithContext(p.t.Context(), "POST", r.base+"/v1/stations/join", bytes.NewReader(joinBody))
	if err != nil {
		p.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	var status int
	var answer []byte
	p.exchangeRequest(r, req, func(res *http.Response) {
		status = res.StatusCode
		if answer, err = io.ReadAll(res.Body); err != nil {
			p.t.Fatal(err)
		}
	})
	if status == 200 {
		var j access.Joined
		if err = json.Unmarshal(answer, &j); err != nil {
			p.t.Fatal(err)
		}
		p.org, p.id, p.pool = j.Organization, j.Station, j.Pool
	}
	return status, answer
}

// exchangeRequest sends a request made by the test and gives the answer to read to read, then closes it.
func (p *program) exchangeRequest(r *running, req *http.Request, read func(*http.Response)) {
	p.t.Helper()
	res, err := r.client.Do(p.t.Context(), req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			p.t.Log(cerr)
		}
	}()
	read(res)
}

// asAlice is a request of the member the test's authenticator knows.
func (w *stationWorld) asAlice(r *running, method, path string, body any) (int, []byte) {
	w.t.Helper()
	status, text, _ := r.call(method, path, alice, string(jsonOf(w.t, body)))
	return status, []byte(text)
}

// pool makes a pool and a join code of the Organization on the server.
func (w *stationWorld) pool(r *running, slug, name string, uses int) (uuid.UUID, string) {
	w.t.Helper()
	status, body := w.asAlice(r, "POST", "/v1/organizations/"+slug+"/station-pools", map[string]string{"name": name})
	var pool access.Pool
	if err := json.Unmarshal(body, &pool); status != 201 || err != nil {
		w.t.Fatalf("make the pool: %d %s", status, body)
	}
	status, body = w.asAlice(r, "POST", "/v1/organizations/"+slug+"/station-pools/"+pool.ID.String()+"/join-codes", map[string]any{"labels": []string{"linux"}, "uses": uses})
	var code access.JoinCode
	if err := json.Unmarshal(body, &code); status != 201 || err != nil {
		w.t.Fatalf("issue the code: %d %s", status, body)
	}
	return pool.ID, code.Code
}

// check says what an answer was, when it is not the status wanted.
func check(t *testing.T, status int, body []byte, want int, what string) {
	t.Helper()
	if status != want {
		t.Errorf("%s: %d %s, want %d", what, status, body, want)
	}
}

// joined is a Station program that joined a new pool of the Organization on the server, and the pool.
func (w *stationWorld) joined(r *running, slug string) (*program, uuid.UUID) {
	w.t.Helper()
	return w.joinedPool(r, slug, "builders")
}

// joinedPool is joined for a pool of the name given, so a test may have a second Station beside the first.
func (w *stationWorld) joinedPool(r *running, slug, name string) (*program, uuid.UUID) {
	w.t.Helper()
	pool, code := w.pool(r, slug, name, 1)
	st := newProgram(w.t, w.clk, slug)
	if status, body := st.join(r, code); status != 200 {
		w.t.Fatalf("join: %d %s", status, body)
	}
	return st, pool
}

// claimedWhileWaiting makes the Station wait for work on a server, queues an item once it waits and returns it with what the Station claimed.
func (w *stationWorld) claimedWhileWaiting(r *running, st *program, pool uuid.UUID) (uuid.UUID, []access.StationItem) {
	w.t.Helper()
	got := make(chan []access.StationItem, 1)
	go func() {
		_, items := st.claim(r, "?wait=25")
		got <- items
	}()
	for w.waitersOf(0).Waiting() != 1 {
		if w.t.Context().Err() != nil {
			w.t.Fatal("no Station came to wait")
		}
		runtime.Gosched()
	}
	item := w.stationQueue(0, "acme", pool, "linux")
	ctx, cancel := context.WithTimeout(w.t.Context(), 20*time.Second)
	defer cancel()
	select {
	case items := <-got:
		return item, items
	case <-ctx.Done():
		w.t.Fatal("a Station waiting for work was not woken by work queued")
	}
	return item, nil
}

// A Station joins with a join code through the real server, and a claim that finds nothing waits and is woken at once by the work
// queued for its pool.
func TestAStationJoinsAndIsWokenByQueuedWorkOnTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	pool, code := w.pool(r, "acme", "builders", 2)
	st := newProgram(t, w.clk, "acme")
	if status, body := st.join(r, code); status != 200 {
		t.Fatalf("join: %d %s", status, body)
	}
	if st.pool != pool || st.org != w.scopes["acme"].Organization().ID() {
		t.Fatalf("the identity: org %v pool %v", st.org, st.pool)
	}
	if status, items := st.claim(r, "?wait=0"); status != 200 || len(items) != 0 {
		t.Fatalf("a claim with nothing queued: %d %v", status, items)
	}
	item, items := w.claimedWhileWaiting(r, st, pool)
	if len(items) != 1 || items[0].Item != item {
		t.Fatalf("claimed %v, want %v", items, item)
	}
	status, body := w.asAlice(r, "GET", "/v1/organizations/acme/station-pools/"+pool.String()+"/stations", nil)
	if status != 200 || !strings.Contains(string(body), st.id.String()) || strings.Contains(string(body), "revoked_at") {
		t.Fatalf("the Stations of the pool: %d %s", status, body)
	}
	r.stop()
	if exit := <-r.done; exit != 0 {
		t.Errorf("exit code %d", exit)
	}
}

// A Station renews and finishes the item it claimed through the real server; the same finish again is answered as the replay it is,
// and a renewal after it is refused.
func TestAStationRenewsAndFinishesAnItemOnTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	st, pool := w.joined(r, "acme")
	item := w.stationQueue(0, "acme", pool, "linux")
	status, claimed := st.claim(r, "?wait=0")
	if status != 200 || len(claimed) != 1 || claimed[0].Item != item {
		t.Fatalf("claimed %d %v, want %v", status, claimed, item)
	}
	fence := claimed[0].Fence
	items := "/v1/organizations/acme/station-items/" + item.String()
	status, body := st.do(r, "PUT", items+"/lease", map[string]int64{"fence": fence})
	check(t, status, body, 200, "renew")
	finish := map[string]any{"fence": fence, "outcome": "succeeded", "code": "ok"}
	if status, body = st.do(r, "PUT", items+"/result", finish); status != 200 || !strings.Contains(string(body), `"replayed":false`) {
		t.Fatalf("finish: %d %s", status, body)
	}
	if status, body = st.do(r, "PUT", items+"/result", finish); status != 200 || !strings.Contains(string(body), `"replayed":true`) {
		t.Fatalf("finish again: %d %s", status, body)
	}
	status, body = st.do(r, "PUT", items+"/lease", map[string]int64{"fence": fence})
	check(t, status, body, 409, "renew after the finish")
	r.stop()
	<-r.done
}

// otherOrganizations is a Station of each of two Organizations and the item queued for the second.
type otherOrganizations struct {
	acme, globex *program
	theirs       uuid.UUID
}

func (w *stationWorld) twoOrganizations(r *running) otherOrganizations {
	w.t.Helper()
	acme, acmePool := w.joined(r, "acme")
	globex, globexPool := w.joined(r, "globex")
	w.stationQueue(0, "acme", acmePool, "linux")
	return otherOrganizations{acme: acme, globex: globex, theirs: w.stationQueue(0, "globex", globexPool, "linux")}
}

// A Station of one Organization asking about another's item gets exactly what it gets for an item that is not there, and naming the
// other Organization is the answer for an Organization that does not exist.
func TestAStationOfOneOrganizationGetsTheAnswerForAMissingItemForAnothersOnTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	o := w.twoOrganizations(r)
	for _, c := range []struct {
		name, method, tail string
		body               any
	}{
		{"a renewal", "PUT", "lease", map[string]int64{"fence": 1}},
		{"a finish", "PUT", "result", map[string]any{"fence": 1, "outcome": "succeeded", "code": "ok"}},
		{"a hand-back", "DELETE", "claim?fence=1", nil},
	} {
		path := func(slug string, item uuid.UUID) string {
			return "/v1/organizations/" + slug + "/station-items/" + item.String() + "/" + c.tail
		}
		foreign, foreignBody := o.acme.do(r, c.method, path("acme", o.theirs), c.body)
		absent, absentBody := o.acme.do(r, c.method, path("acme", uuid.New()), c.body)
		check(t, foreign, foreignBody, 409, c.name+" of another Organization's item")
		sameProblem(t, c.name+" of another Organization's item", foreign, foreignBody, absent, absentBody)
		inOther, inOtherBody := o.acme.do(r, c.method, path("globex", o.theirs), c.body)
		nowhere, nowhereBody := o.acme.do(r, c.method, path("nowhere", o.theirs), c.body)
		check(t, inOther, inOtherBody, 404, c.name+" in another Organization's path")
		sameProblem(t, c.name+" in another Organization's path", inOther, inOtherBody, nowhere, nowhereBody)
	}
	r.stop()
	<-r.done
}

// A Station of one Organization claims only its own Organization's items, and claims in no other's path.
func TestAStationOfOneOrganizationClaimsOnlyItsOwnItemsOnTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	o := w.twoOrganizations(r)
	elsewhere := &program{t: t, clk: w.clk, pub: o.acme.pub, key: o.acme.key, org: o.acme.org, id: o.acme.id, version: 1, slug: "globex"}
	if status, _ := elsewhere.claim(r, "?wait=0"); status != 404 {
		t.Errorf("a claim in another Organization's path: %d", status)
	}
	if status, items := o.acme.claim(r, "?wait=0&limit=32"); status != 200 || len(items) != 1 || items[0].Item == o.theirs {
		t.Errorf("a Station of acme claimed %v", items)
	}
	if status, items := o.globex.claim(r, "?wait=0&limit=32"); status != 200 || len(items) != 1 || items[0].Item != o.theirs {
		t.Errorf("a Station of globex claimed %v", items)
	}
	r.stop()
	<-r.done
}

// sameProblem says two answers are one: the status and the problem but for what differs from request to request.
func sameProblem(t *testing.T, what string, a int, aBody []byte, b int, bBody []byte) {
	t.Helper()
	if a != b || string(stripRequestID(aBody)) != string(stripRequestID(bBody)) {
		t.Errorf("%s: %d %s, but for one that is not there: %d %s", what, a, aBody, b, bBody)
	}
}

// stripRequestID removes what differs from one problem to the next.
func stripRequestID(body []byte) []byte {
	var p map[string]any
	if json.Unmarshal(body, &p) != nil {
		return body
	}
	delete(p, "request_id")
	delete(p, "instance")
	out, err := json.Marshal(p)
	if err != nil {
		return body
	}
	return out
}

// A revoked Station is refused on its next request on every server of the cell, and the items it held may be claimed by another
// Station at once, under a larger fence.
func TestARevokedStationIsRefusedOnEveryServerOfTheCell(t *testing.T) {
	w, servers := startStations(t, 2)
	a, b := servers[0], servers[1]
	pool, code := w.pool(a, "acme", "builders", 2)
	st, other := newProgram(t, w.clk, "acme"), newProgram(t, w.clk, "acme")
	for _, p := range []*program{st, other} {
		if status, body := p.join(a, code); status != 200 {
			t.Fatalf("join: %d %s", status, body)
		}
	}
	item := w.stationQueue(0, "acme", pool, "linux")
	status, items := st.claim(b, "?wait=0")
	if status != 200 || len(items) != 1 {
		t.Fatalf("claim on the second server: %d %v", status, items)
	}
	fence := items[0].Fence
	lease := "/v1/organizations/acme/station-items/" + item.String() + "/lease"
	status, body := w.asAlice(a, "DELETE", "/v1/organizations/acme/stations/"+st.id.String(), nil)
	check(t, status, body, 204, "revoke")
	for name, r := range map[string]*running{"first": a, "second": b} {
		status, body = st.do(r, "PUT", lease, map[string]int64{"fence": fence})
		check(t, status, body, 401, "a revoked Station on the "+name+" server")
		status, _ = st.claim(r, "?wait=0")
		check(t, status, nil, 401, "a revoked Station's claim on the "+name+" server")
	}
	if status, again := other.claim(b, "?wait=0"); status != 200 || len(again) != 1 || again[0].Item != item || again[0].Fence <= fence {
		t.Errorf("the revoked Station's item claimed by another: %d %v", status, again)
	}
	for _, r := range servers {
		r.stop()
		<-r.done
	}
}

// A request signed for one body, or for one Idempotency-Key, and sent with another is refused by the real server before any
// handler runs, and the item is as it was.
func TestAChangedRequestIsRefusedByTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	st, pool := w.joined(r, "acme")
	item := w.stationQueue(0, "acme", pool, "linux")
	_, items := st.claim(r, "?wait=0")
	fence := items[0].Fence
	finish := "/v1/organizations/acme/station-items/" + item.String() + "/result"
	token := st.token("PUT", finish, map[string]any{"fence": fence, "outcome": "succeeded", "code": "ok"})
	status, body := st.send(r, token, "PUT", finish, map[string]any{"fence": fence, "outcome": "failed", "code": "ok"})
	check(t, status, body, 401, "a finish with a changed body")
	lease := "/v1/organizations/acme/station-items/" + item.String() + "/lease"
	status, body = st.do(r, "PUT", lease, map[string]int64{"fence": fence}, "Idempotency-Key", "retry-aaaa-0001")
	check(t, status, body, 200, "a renewal with its key")
	token = st.token("PUT", lease, map[string]int64{"fence": fence}, "Idempotency-Key", "retry-aaaa-0001")
	status, body = st.send(r, token, "PUT", lease, map[string]int64{"fence": fence}, "Idempotency-Key", "retry-bbbb-0002")
	check(t, status, body, 401, "a renewal with a changed key")
	if state := w.item(0, "acme", item); state.State != "leased" {
		t.Errorf("the item is %s after the refused finish", state.State)
	}
	r.stop()
	<-r.done
}

// An identical request sent again, to the other server of the cell, is accepted there once (each server remembers only what it saw)
// and has no second effect: the finish is answered as a replay and the hand-back is refused as an item no longer held.
func TestAnIdenticalRequestSentToTheOtherServerHasNoSecondEffect(t *testing.T) {
	w, servers := startStations(t, 2)
	a, b := servers[0], servers[1]
	st, pool := w.joined(a, "acme")
	first, second := w.stationQueue(0, "acme", pool, "linux"), w.stationQueue(0, "acme", pool, "linux")
	_, done := st.claim(a, "?wait=0&limit=2")
	if len(done) != 2 {
		t.Fatalf("claimed %v", done)
	}
	fences := map[uuid.UUID]int64{}
	for _, c := range done {
		fences[c.Item] = c.Fence
	}
	finish := "/v1/organizations/acme/station-items/" + first.String() + "/result"
	body := map[string]any{"fence": fences[first], "outcome": "succeeded", "code": "ok"}
	token := st.token("PUT", finish, body)
	status, one := st.send(a, token, "PUT", finish, body)
	again, two := st.send(b, token, "PUT", finish, body)
	if status != 200 || !strings.Contains(string(one), `"replayed":false`) || again != 200 || !strings.Contains(string(two), `"replayed":true`) {
		t.Errorf("a finish sent to both servers: %d %s, then %d %s", status, one, again, two)
	}
	status, _ = st.send(a, token, "PUT", finish, body)
	check(t, status, nil, 401, "the same request to the same server again")
	release := fmt.Sprintf("/v1/organizations/acme/station-items/%s/claim?fence=%d", second, fences[second])
	token = st.token("DELETE", release, nil)
	status, _ = st.send(a, token, "DELETE", release, nil)
	again, _ = st.send(b, token, "DELETE", release, nil)
	if status != 204 || again != 409 {
		t.Errorf("a hand-back sent to both servers: %d, then %d", status, again)
	}
	if st1, st2 := w.item(0, "acme", first), w.item(0, "acme", second); st1.State != "succeeded" || st1.Attempts != 1 || st2.State != "queued" || st2.Fence != fences[second] {
		t.Errorf("after the replays the items are %+v and %+v", st1, st2)
	}
	for _, r := range servers {
		r.stop()
		<-r.done
	}
}

// A claim sent again to the other server of the cell is refused there, though that server never saw it: the servers remember the
// assertions of claims together, in the database. A claim signed anew is accepted, and the item was taken once.
func TestAClaimSentToTheOtherServerAgainIsRefused(t *testing.T) {
	w, servers := startStations(t, 2)
	a, b := servers[0], servers[1]
	st, pool := w.joined(a, "acme")
	first, second := w.stationQueue(0, "acme", pool, "linux"), w.stationQueue(0, "acme", pool, "linux")
	target := "/v1/organizations/acme/station-claims?wait=0&limit=1"
	token := st.token("GET", target, nil)
	status, body := st.send(a, token, "GET", target, nil)
	if status != 200 || !strings.Contains(string(body), first.String()) {
		t.Fatalf("the claim: %d %s", status, body)
	}
	status, body = st.send(b, token, "GET", target, nil)
	check(t, status, body, 401, "the same claim sent to the other server")
	if status, items := st.claim(b, "?wait=0&limit=1"); status != 200 || len(items) != 1 || items[0].Item != second {
		t.Errorf("a claim signed anew on the other server: %d %v", status, items)
	}
	if state := w.item(0, "acme", first); state.Fence != 1 || state.Attempts != 1 {
		t.Errorf("the item claimed once is %+v", state)
	}
	for _, r := range servers {
		r.stop()
		<-r.done
	}
}

// word is what the program writes before its token.
func (p *program) word() string {
	if p.scheme != "" {
		return p.scheme
	}
	return "Station "
}
