package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/deploy/argocd"
	"github.com/jk-magic-creations/launchway/internal/deploy/inspect"
	"github.com/jk-magic-creations/launchway/internal/engine"
)

// echoPods is a cluster that runs a shell echoing what it is typed, and
// remembers what it was asked.
type echoPods struct {
	mu  sync.Mutex
	ran []string
}

func (p *echoPods) Exec(ctx context.Context, ns, pod, c string, cmd []string, sio inspect.StreamIO) error {
	p.mu.Lock()
	p.ran = append(p.ran, ns+"/"+pod+"/"+c+" "+strings.Join(cmd, " "))
	p.mu.Unlock()
	buf := make([]byte, 128)
	for {
		n, err := sio.Stdin.Read(buf)
		if n > 0 {
			_, _ = sio.Stdout.Write(append([]byte("# "), buf[:n]...))
		}
		if err != nil {
			return nil
		}
	}
}

func (p *echoPods) Debug(context.Context, inspect.DebugSpec, inspect.StreamIO, func(string)) error {
	return nil
}
func (p *echoPods) Forward(context.Context, string, string, int) (net.Conn, error) { return nil, nil }

func frameText(rows []engine.InspectChunkRow) string {
	var b strings.Builder
	for _, r := range rows {
		var f inspect.OutFrame
		if json.Unmarshal([]byte(r.Body), &f) == nil && f.O != "" {
			d, _ := base64.StdEncoding.DecodeString(f.O)
			b.Write(d)
		}
	}
	return b.String()
}

// A session through the whole relay: the server stores the request, the
// deploy runner takes it, a shell runs in the (fake) cluster, what is
// typed reaches it and what it prints comes back, and closing ends it.
func TestSessionRelayEndToEnd(t *testing.T) {
	pods := &echoPods{}
	ie := setupInspectWith(t, argocd.Inspect{Read: true, Exec: true}, false, pods)
	tgt, err := ie.eng2.InspectTargetOf(ie.runID, ie.dep)
	if err != nil {
		t.Fatal(err)
	}
	req, _ := json.Marshal(inspect.SessionRequest{Pod: "shop-bbb-1", TTY: true, MaxSeconds: 60, IdleSeconds: 30})
	sid, err := ie.eng2.EnqueueInspect(engine.InspectRequest{Target: tgt, Kind: engine.InspectExec, Params: req, Actor: "ada", Follow: true, SessionLimit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if err := ie.eng2.PushSessionInput(sid, "ada", `{"i":"`+base64.StdEncoding.EncodeToString([]byte("whoami\n"))+`"}`); err != nil {
		t.Fatal(err)
	}
	var after int64
	var got []engine.InspectChunkRow
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(frameText(got), "# whoami") {
		rows, _, why, _, err := ie.eng2.InspectChunks(sid, after)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			after = r.Seq
		}
		got = append(got, rows...)
		if s, _ := ie.eng2.SessionOf(sid); s != nil && s.State == engine.InspectFailed {
			t.Fatalf("the session failed: %s", why)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(frameText(got), "# whoami") {
		t.Fatalf("no echo; got %q", frameText(got))
	}
	pods.mu.Lock()
	if len(pods.ran) != 1 || !strings.HasPrefix(pods.ran[0], "shop/shop-bbb-1/") || !strings.HasSuffix(pods.ran[0], " /bin/sh") {
		t.Fatalf("ran %v", pods.ran)
	}
	pods.mu.Unlock()
	// Closing ends it: the runner is told to stop and the session ends.
	ie.eng2.CancelInspect(sid, "the person closed it")
	for time.Now().Before(deadline) {
		if s, _ := ie.eng2.SessionOf(sid); s.State == engine.InspectCanceled {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := ie.eng2.PushSessionInput(sid, "ada", "{}"); err == nil {
		t.Fatal("input reached a closed session")
	}
	// The recording is written once, from the output the session printed.
	if !ie.eng2.ClaimSessionEnd(sid) || ie.eng2.ClaimSessionEnd(sid) {
		t.Fatal("the end of a session must be claimed by exactly one caller")
	}
}

// A shell is refused where the Airfield's own settings leave it off, with
// words that say what to set.
func TestSessionRefusedWhenTheAirfieldLeavesItOff(t *testing.T) {
	ie := setupInspectWith(t, argocd.Inspect{Read: true}, false, &echoPods{})
	tgt, _ := ie.eng2.InspectTargetOf(ie.runID, ie.dep)
	req, _ := json.Marshal(inspect.SessionRequest{Pod: "shop-bbb-1"})
	sid, err := ie.eng2.EnqueueInspect(engine.InspectRequest{Target: tgt, Kind: engine.InspectExec, Params: req, Actor: "ada", Follow: true})
	if err != nil {
		t.Fatal(err)
	}
	o, err := ie.eng2.AwaitInspect(context.Background(), sid, 15*time.Second)
	if err != nil || o.State != engine.InspectFailed || !strings.Contains(o.Error, "inspect.exec") {
		t.Fatalf("%+v %v", o, err)
	}
}

// With sign-in off nobody can be named in the record, so no session opens.
func TestSessionsNeedSignIn(t *testing.T) {
	ie := setupInspectWith(t, argocd.Inspect{Read: true, Exec: true}, false, &echoPods{})
	code, body := inspPost(t, ie.srv2.URL+"/api/v1/runs/"+ie.runID+"/deployments/"+ie.dep+"/access/sessions", `{"kind":"exec","pod":"shop-bbb-1"}`)
	if code != 403 || !strings.Contains(body, "sign-in is off") {
		t.Fatalf("%d %s", code, body)
	}
}

func TestForwardAddressIsSignedAndExpires(t *testing.T) {
	key := []byte("k")
	now := time.Unix(1_000_000, 0)
	tok := signForward(key, "start", "ins_abc", now.Add(time.Minute).Unix())
	if sid, ok := checkForward(key, "start", tok, now); !ok || sid != "ins_abc" {
		t.Fatalf("valid token refused: %v %q", ok, sid)
	}
	if _, ok := checkForward(key, "start", tok, now.Add(2*time.Minute)); ok {
		t.Fatal("an expired address worked")
	}
	if _, ok := checkForward([]byte("other"), "start", tok, now); ok {
		t.Fatal("another key's address worked")
	}
	tampered := strings.Replace(tok, "ins_abc", "ins_abd", 1)
	if _, ok := checkForward(key, "start", tampered, now); ok {
		t.Fatal("a changed session id worked")
	}
	for _, bad := range []string{"", "a.b", "a.b.c.d", strings.Repeat("x", 300)} {
		if _, ok := checkForward(key, "start", bad, now); ok {
			t.Fatalf("%q worked", bad)
		}
	}
}

func TestBuildCastIsAsciicast(t *testing.T) {
	enc := func(s string) string {
		b, _ := json.Marshal(inspect.OutFrame{O: base64.StdEncoding.EncodeToString([]byte(s))})
		return string(b)
	}
	info := &engine.SessionInfo{ID: "ins_x", Kind: "exec", StartedAt: 10_000}
	out := string(buildCast(info, inspect.SessionRequest{Pod: "p", Cols: 100, Rows: 30}, []engine.SessionChunk{
		{At: 10_500, Body: enc("hello\r\n")}, {At: 11_000, Body: `{"x":0}`}, {At: 12_250, Body: enc("bye")}}))
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 {
		t.Fatalf("%q", out)
	}
	var head map[string]any
	if json.Unmarshal([]byte(lines[0]), &head) != nil || head["version"] != float64(2) || head["width"] != float64(100) {
		t.Fatalf("header %q", lines[0])
	}
	if lines[1] != `[0.5,"o","hello\r\n"]` || lines[2] != `[2.25,"o","bye"]` {
		t.Fatalf("events %q", lines[1:])
	}
}
