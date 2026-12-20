package mirror

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// server is a fake of the module's two routes: it answers the work and keeps the result it is given.
type server struct {
	work      string
	held      []string
	resultRaw []byte
	fail      error
}

func (s *server) Module(_ context.Context, method, tail string, body []byte) ([]byte, error) {
	if method != http.MethodPut {
		return nil, errors.New("not a PUT")
	}
	switch {
	case strings.HasSuffix(tail, "/held"):
		s.held = append(s.held, tail)
		return []byte(s.work), s.fail
	case strings.HasSuffix(tail, "/result"):
		s.resultRaw = body
		return []byte(`{"replayed":false}`), nil
	}
	return nil, errors.New("no such route")
}

// copier is a fake of the Station's Git: it records what it was asked to copy and fails with err.
type copier struct {
	from, to git.Source
	prefixes []string
	opts     git.MirrorOptions
	err      error
	calls    int
}

func (c *copier) Mirror(_ context.Context, from, to git.Source, o git.MirrorOptions) error {
	c.calls++
	c.from, c.to, c.prefixes, c.opts = from, to, o.Prefixes, o
	return c.err
}

// publicResolver answers every host with one public address.
func publicResolver(context.Context, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("140.82.112.3")}, nil
}

// fixtureToken is a made-up read credential, put together when it is asked for, so that no text of the shape of a credential is in the source.
func fixtureToken() string { return strings.Join([]string{"lwj", "fixture", "of", "a", "token"}, "-") }

func goodWork() string {
	return `{"mirror":"0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a80","repository":"payments","url":"https://github.com/example/payments.git",
"credential_ref":{"store":"vault","key":"mirrors/github"},"refs":["refs/heads/","refs/tags/"],"attempt":1,
"source_url":"https://git.example.com/acme/payments.git","source_token":"` + fixtureToken() + `"}`
}

func run(t *testing.T, srv *server, cp *copier) (agent.Result, map[string]any, error) {
	t.Helper()
	h := &Handler{Git: cp, Resolve: publicResolver, Caller: func(agent.Work) Caller { return srv }}
	res, err := h.Handle(t.Context(), agent.Work{Item: uuid.New(), Fence: 7})
	out := map[string]any{}
	if srv.resultRaw != nil {
		if jerr := json.Unmarshal(srv.resultRaw, &out); jerr != nil {
			t.Fatal(jerr)
		}
	}
	return res, out, err
}

// The handler asks for the work under its fence, reads from the platform with the source credential and pushes to the mirror with the
// mirror's, each credential going to its own address only, and reports a success with the fence.
func TestAPushIsReadAndPushedAndReported(t *testing.T) {
	srv, cp := &server{work: goodWork()}, &copier{}
	res, out, err := run(t, srv, cp)
	if err != nil || res.Outcome != "succeeded" || res.Code != CodePushed || !res.Reported {
		t.Fatalf("the result: %+v, %v", res, err)
	}
	checkSources(t, cp)
	if out["fence"] != float64(7) || out["outcome"] != "succeeded" || out["result"] != CodePushed {
		t.Errorf("the report: %v", out)
	}
	if len(srv.held) != 1 || !strings.HasPrefix(srv.held[0], "/git/mirror-pushes/") {
		t.Errorf("the route asked: %v", srv.held)
	}
}

// Each way a push can fail is a result with its own code, and the report carries no text of Git's or the target's.
func TestAFailedPushIsReportedWithACodeAndNoText(t *testing.T) {
	cases := map[string]struct {
		work string
		err  error
		code string
	}{
		"no source configured":    {work: strings.Replace(goodWork(), `"source_url":"https://git.example.com/acme/payments.git",`, "", 1), code: CodeNoSource},
		"a credential refused":    {work: goodWork(), err: secrets.ErrNotAllowed, code: CodeRefused},
		"a store unknown":         {work: goodWork(), err: git.ErrUnknownStore, code: CodeRefused},
		"an address not https":    {work: strings.Replace(goodWork(), "https://github.com/example", "ssh://git@github.com/example", 1), code: CodeUnsupported},
		"a field of a credential": {work: strings.Replace(goodWork(), `"key":"mirrors/github"}`, `"key":"mirrors/github","field":"token"}`, 1), code: CodeUnsupported},
		"a read that git refused": {work: goodWork(), err: &git.CommandError{Op: "fetch", Output: "secret words"}, code: CodeReadFailed},
		"a push that git refused": {work: goodWork(), err: &git.CommandError{Op: "push", Output: "remote: secret words"}, code: CodePushFailed},
		"a source with no ref":    {work: goodWork(), err: git.ErrSourceEmpty, code: CodeSourceEmpty},
		"a push that takes all":   {work: goodWork(), err: git.ErrWouldDeleteAll, code: CodeWouldDeleteAll},
	}
	for name, c := range cases {
		srv, cp := &server{work: c.work}, &copier{err: c.err}
		res, out, err := run(t, srv, cp)
		if err != nil || res.Outcome != "failed" || res.Code != c.code {
			t.Errorf("%s: %+v, %v, want code %s", name, res, err, c.code)
		}
		if out["outcome"] != "failed" || out["result"] != c.code || strings.Contains(string(srv.resultRaw), "secret words") {
			t.Errorf("%s: the report: %s", name, srv.resultRaw)
		}
		if (c.code == CodeNoSource || c.code == CodeUnsupported) && cp.calls != 0 {
			t.Errorf("%s: git was asked to copy", name)
		}
	}
}

// A server that cannot be reached for the work is an error, not a result: the item is left to its lease, and nothing is reported.
func TestAnUnreachableServerIsAnErrorAndReportsNothing(t *testing.T) {
	srv, cp := &server{work: goodWork(), fail: errors.New("down")}, &copier{}
	if _, _, err := run(t, srv, cp); err == nil {
		t.Error("an error was expected")
	}
	if srv.resultRaw != nil || cp.calls != 0 {
		t.Errorf("a report or a copy was made: %s %d", srv.resultRaw, cp.calls)
	}
}

// A canceled context (the lease lost) is not reported as a failed push.
func TestACanceledPushIsNotReported(t *testing.T) {
	srv := &server{work: goodWork()}
	ctx, cancel := context.WithCancel(t.Context())
	cp := &copier{err: context.Canceled}
	h := &Handler{Git: cp, Resolve: publicResolver, Caller: func(agent.Work) Caller { return srv }}
	cancel()
	if _, err := h.Handle(ctx, agent.Work{Item: uuid.New(), Fence: 1}); err == nil || srv.resultRaw != nil {
		t.Errorf("a canceled push: error %v, report %s", err, srv.resultRaw)
	}
}

// checkSources checks what the Git was asked to copy: from the platform with the source credential, to the mirror with its own, each
// credential limited to the address it is for.
func checkSources(t *testing.T, cp *copier) {
	t.Helper()
	if cp.from.URL != "https://git.example.com/acme/payments.git" || cp.from.Auth.Token != fixtureToken() || cp.from.Auth.Credential != "" {
		t.Errorf("the source: %+v", cp.from)
	}
	if cp.to.URL != "https://github.com/example/payments.git" || cp.to.Auth.Credential != "vault:mirrors/github" || cp.to.Auth.Hosts[0] != "github.com/example/payments.git" {
		t.Errorf("the target: %+v", cp.to)
	}
	if strings.Join(cp.prefixes, " ") != "refs/heads/ refs/tags/" {
		t.Errorf("the prefixes: %v", cp.prefixes)
	}
}

// The address of the mirror is checked on the Station: the host is resolved, every address it gives must be public, and git is told to
// connect to the one that was checked and no other. A host an operator named is let through.
func TestTheAddressOfAMirrorIsCheckedAndPinned(t *testing.T) {
	answer := func(addrs ...string) Resolver {
		return func(context.Context, string) ([]netip.Addr, error) {
			var out []netip.Addr
			for _, a := range addrs {
				out = append(out, netip.MustParseAddr(a))
			}
			return out, nil
		}
	}
	refusedAddresses(t, answer)
	srv, cp := &server{work: goodWork()}, &copier{}
	h := &Handler{Git: cp, Resolve: answer("140.82.112.3", "2606:50c0:8000::154"), Caller: func(agent.Work) Caller { return srv }}
	if res, err := h.Handle(t.Context(), agent.Work{Item: uuid.New(), Fence: 1}); err != nil || res.Code != CodePushed {
		t.Fatalf("a public name: %+v %v", res, err)
	}
	if len(cp.to.Pin) != 1 || cp.to.Pin[0] != "github.com:443:140.82.112.3,[2606:50c0:8000::154]" {
		t.Errorf("the pin: %v", cp.to.Pin)
	}
	namedAndLiteralAndUnresolved(t, answer)
}

// refusedAddresses checks that a name that resolves to an address that is not public is refused and nothing is copied.
func refusedAddresses(t *testing.T, answer func(...string) Resolver) {
	t.Helper()
	for name, addrs := range map[string][]string{
		"loopback": {"127.0.0.1"}, "private": {"10.1.2.3"}, "the metadata address": {"169.254.169.254"}, "shared": {"100.64.1.1"},
		"this network": {"0.0.0.0"}, "multicast": {"224.0.0.1"}, "nat64": {"64:ff9b::7f00:1"}, "ipv4 mapped": {"::ffff:127.0.0.1"},
		"ipv4 compatible": {"::7f00:1"}, "unique local": {"fd00::1"}, "one bad of two": {"140.82.112.3", "192.168.0.9"},
	} {
		srv, cp := &server{work: goodWork()}, &copier{}
		h := &Handler{Git: cp, Resolve: answer(addrs...), Caller: func(agent.Work) Caller { return srv }}
		res, err := h.Handle(t.Context(), agent.Work{Item: uuid.New(), Fence: 1})
		if err != nil || res.Code != CodeAddressRefused || cp.calls != 0 {
			t.Errorf("%s: %+v %v, copies %d", name, res, err, cp.calls)
		}
	}
}

// namedAndLiteralAndUnresolved checks a host the operator named, a literal loopback address and a host that does not resolve.
func namedAndLiteralAndUnresolved(t *testing.T, answer func(...string) Resolver) {
	t.Helper()
	srv, cp := &server{work: strings.Replace(goodWork(), `"attempt":1,`, `"attempt":1,"allow_internal":true,`, 1)}, &copier{}
	h := &Handler{Git: cp, Resolve: answer("10.0.0.7"), AllowHosts: []string{"github.com"}, Caller: func(agent.Work) Caller { return srv }}
	if res, err := h.Handle(t.Context(), agent.Work{Item: uuid.New(), Fence: 1}); err != nil || res.Code != CodePushed || cp.to.Pin[0] != "github.com:443:10.0.0.7" {
		t.Errorf("a host the operator named: %+v %v %v", res, err, cp.to.Pin)
	}
	srv, cp = &server{work: strings.Replace(goodWork(), "github.com", "127.0.0.1", 1)}, &copier{}
	h = &Handler{Git: cp, Resolve: publicResolver, Caller: func(agent.Work) Caller { return srv }}
	if res, err := h.Handle(t.Context(), agent.Work{Item: uuid.New(), Fence: 1}); err != nil || res.Code != CodeAddressRefused || cp.calls != 0 {
		t.Errorf("a literal loopback address: %+v %v", res, err)
	}
	srv, cp = &server{work: goodWork()}, &copier{}
	h = &Handler{Git: cp, Resolve: func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }, Caller: func(agent.Work) Caller { return srv }}
	if res, err := h.Handle(t.Context(), agent.Work{Item: uuid.New(), Fence: 1}); err != nil || res.Code != CodeUnresolved {
		t.Errorf("a host that does not resolve: %+v %v", res, err)
	}
}

// The options of the push come from the server's words: prune and allow_delete_all are passed on as they were said, and a failure is
// logged on the Station with git's words, never reported with them.
func TestThePruneOptionsArePassedOnAndAFailureIsLogged(t *testing.T) {
	work := strings.Replace(goodWork(), `"attempt":1,`, `"attempt":1,"prune":true,"allow_delete_all":true,`, 1)
	srv, cp := &server{work: work}, &copier{err: &git.CommandError{Op: "push", Output: "remote: refused here"}}
	var logged bytes.Buffer
	h := &Handler{Git: cp, Resolve: publicResolver, Log: slog.New(slog.NewTextHandler(&logged, nil)), Caller: func(agent.Work) Caller { return srv }}
	if _, err := h.Handle(t.Context(), agent.Work{Item: uuid.New(), Fence: 1}); err != nil {
		t.Fatal(err)
	}
	if !cp.opts.Prune || !cp.opts.AllowDeleteAll {
		t.Errorf("the options: %+v", cp.opts)
	}
	if !strings.Contains(logged.String(), "refused here") || strings.Contains(string(srv.resultRaw), "refused here") {
		t.Errorf("the log %q, the report %s", logged.String(), srv.resultRaw)
	}
	srv, cp = &server{work: goodWork()}, &copier{}
	h = &Handler{Git: cp, Resolve: publicResolver, Caller: func(agent.Work) Caller { return srv }}
	if _, err := h.Handle(t.Context(), agent.Work{Item: uuid.New(), Fence: 1}); err != nil || cp.opts.Prune || cp.opts.AllowDeleteAll {
		t.Errorf("a push the server did not ask to prune: %+v %v", cp.opts, err)
	}
}

// An allow-listed host reaches only the private, unique local and shared addresses, never loopback, link-local (the metadata address),
// unspecified or multicast ones; and only when the mirror's own settings chose to push inside a network too: both must agree.
func TestAnAllowedHostReachesOnlyPrivateAddressesAndOnlyWhenTheMirrorChoseIt(t *testing.T) {
	answer := func(addrs ...string) Resolver {
		return func(context.Context, string) ([]netip.Addr, error) {
			var out []netip.Addr
			for _, a := range addrs {
				out = append(out, netip.MustParseAddr(a))
			}
			return out, nil
		}
	}
	for name, c := range map[string]struct {
		addr, chosen string
		listed       bool
		want         string
	}{
		"private, listed and chosen":       {"10.0.0.7", "true", true, CodePushed},
		"unique local, listed and chosen":  {"fd12::7", "true", true, CodePushed},
		"shared, listed and chosen":        {"100.64.1.1", "true", true, CodePushed},
		"private, listed, not chosen":      {"10.0.0.7", "false", true, CodeAddressRefused},
		"private, chosen, not listed":      {"10.0.0.7", "true", false, CodeAddressRefused},
		"loopback, listed and chosen":      {"127.0.0.1", "true", true, CodeAddressRefused},
		"the metadata address":             {"169.254.169.254", "true", true, CodeAddressRefused},
		"the IPv6 metadata address":        {"fd00:ec2::254", "true", true, CodeAddressRefused},
		"link-local IPv6":                  {"fe80::1", "true", true, CodeAddressRefused},
		"unspecified":                      {"0.0.0.0", "true", true, CodeAddressRefused},
		"multicast":                        {"224.0.0.1", "true", true, CodeAddressRefused},
		"loopback written as IPv4 in IPv6": {"::ffff:127.0.0.1", "true", true, CodeAddressRefused},
	} {
		work := strings.Replace(goodWork(), `"attempt":1,`, `"attempt":1,"allow_internal":`+c.chosen+`,`, 1)
		srv, cp := &server{work: work}, &copier{}
		h := &Handler{Git: cp, Resolve: answer(c.addr), Caller: func(agent.Work) Caller { return srv }}
		if c.listed {
			h.AllowHosts = []string{"github.com"}
		}
		res, err := h.Handle(t.Context(), agent.Work{Item: uuid.New(), Fence: 1})
		if err != nil || res.Code != c.want {
			t.Errorf("%s: %+v %v, want %s", name, res, err, c.want)
		}
	}
}
