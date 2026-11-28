package argocd

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/deploy/inspect"
	"github.com/jk-magic-creations/launchway/internal/engine"
)

func TestSessionsAreOffUnlessTheTargetSaysSo(t *testing.T) {
	for _, kind := range []string{engine.InspectExec, engine.InspectDebug, engine.InspectForward} {
		if why := allowSession("a", Target{}, kind); !strings.Contains(why, "inspect.read") {
			t.Errorf("%s with nothing set: %q", kind, why)
		}
		if why := allowSession("a", Target{Inspect: Inspect{Read: true}}, kind); why == "" {
			t.Errorf("%s was allowed with only read on", kind)
		}
	}
	on := Target{Inspect: Inspect{Read: true, Exec: true, Forward: true, Debug: true, DebugImages: []string{"tools:1"}}}
	for _, kind := range []string{engine.InspectExec, engine.InspectDebug, engine.InspectForward} {
		if why := allowSession("a", on, kind); why != "" {
			t.Errorf("%s: %q", kind, why)
		}
	}
	if why := allowSession("a", Target{Inspect: Inspect{Read: true, Debug: true}}, engine.InspectDebug); !strings.Contains(why, "debug_images") {
		t.Errorf("debug with no image listed: %q", why)
	}
}

func TestSessionSpecChecks(t *testing.T) {
	pod := &inspect.Node{Name: "web-1", Namespace: "shop", Containers: []inspect.Container{{Name: "init", Init: true}, {Name: "app"}, {Name: "side"}}}
	s, err := sessionSpec(engine.InspectExec, SessionRequest{Pod: "web-1"}, pod, nil, false)
	if err != nil || s.Container != "app" || len(s.Command) != 1 || s.Command[0] != "/bin/sh" {
		t.Fatalf("%+v %v", s, err)
	}
	for name, c := range map[string]struct {
		kind string
		req  SessionRequest
	}{
		"init container":    {engine.InspectExec, SessionRequest{Container: "init"}},
		"unknown container": {engine.InspectExec, SessionRequest{Container: "nope"}},
		"long word":         {engine.InspectExec, SessionRequest{Command: []string{strings.Repeat("a", 2000)}}},
		"many words":        {engine.InspectExec, SessionRequest{Command: make([]string, 40)}},
		"image not listed":  {engine.InspectDebug, SessionRequest{Image: "evil:1"}},
		"port 0":            {engine.InspectForward, SessionRequest{Port: 0}},
		"port too big":      {engine.InspectForward, SessionRequest{Port: 70000}},
		"mode":              {engine.InspectForward, SessionRequest{Port: 80, Mode: "udp"}},
		"kind":              {"sudo", SessionRequest{}},
		"not by digest":     {engine.InspectDebug, SessionRequest{Image: "tools:1"}},
		"read-only command": {engine.InspectExec, SessionRequest{ReadOnly: true, Command: []string{"sh", "-c", "id"}}},
		"read-only debug":   {engine.InspectDebug, SessionRequest{ReadOnly: true, Image: "tools@sha256:abc"}},
	} {
		if _, err := sessionSpec(c.kind, c.req, pod, []string{"tools:1", "tools@sha256:abc"}, false); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if s, err := sessionSpec(engine.InspectDebug, SessionRequest{Image: "tools@sha256:abc", Container: "side"}, pod, []string{"tools:1", "tools@sha256:abc"}, false); err != nil || s.Target != "side" || s.Image != "tools@sha256:abc" || s.AsRoot {
		t.Fatalf("%+v %v", s, err)
	}
	if s, err := sessionSpec(engine.InspectForward, SessionRequest{Port: 8080}, pod, nil, false); err != nil || s.Mode != "http" {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestReadOnlyShellTakesNoCommand(t *testing.T) {
	pod := &inspect.Node{Name: "web-1", Namespace: "shop", Containers: []inspect.Container{{Name: "app"}}}
	s, err := sessionSpec(engine.InspectExec, SessionRequest{ReadOnly: true}, pod, nil, false)
	if err != nil || !s.ReadOnly || s.Command[0] != "/bin/sh" {
		t.Fatalf("%+v %v", s, err)
	}
	if s, err := sessionSpec(engine.InspectDebug, SessionRequest{Image: "tools@sha256:abc"}, pod, []string{"tools@sha256:abc"}, true); err != nil || !s.AsRoot {
		t.Fatalf("root debug allowed by the target: %+v %v", s, err)
	}
}
