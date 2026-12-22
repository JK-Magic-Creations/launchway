package api_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// oneAddress is one address served by a route for each thing done to it, each with a permission of its own.
func oneAddress() []api.ProtocolRoute {
	return []api.ProtocolRoute{
		{Name: "manifest.get", Pattern: "{org}/{name...}/manifests/{reference}", Methods: []string{http.MethodGet}, Permission: "example.read"},
		{Name: "manifest.put", Pattern: "{org}/{name...}/manifests/{reference}", Methods: []string{http.MethodPut}, MaxBody: 1 << 10, Permission: "example.push"},
		{Name: "manifest.delete", Pattern: "{org}/{name...}/manifests/{reference}", Methods: []string{http.MethodDelete}, Permission: "example.delete"},
	}
}

const oneManifest = "/v2/acme/team/app/manifests/latest"

func TestRoutesOfOneAddressWithDifferentMethodsEachAskTheirOwnPermissionAndHeadAsksWhatGetAsks(t *testing.T) {
	w := newProtocolWorld(t)
	var asked []string
	w.authz = func(req api.AuthzRequest) error {
		asked = append(asked, req.Method+" "+req.Permission+" "+req.Safety)
		return nil
	}
	cfg := w.config()
	cfg.Routes = oneAddress()
	door, err := api.NewProtocol(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPut, http.MethodDelete} {
		if res := w.do(door, method, oneManifest, "Bearer good", nil); res.Code != http.StatusNoContent {
			t.Errorf("%s: %d", method, res.Code)
		}
	}
	want := []string{"GET example.read read", "HEAD example.read read", "PUT example.push change", "DELETE example.delete destructive"}
	if !slices.Equal(asked, want) {
		t.Errorf("asked %q, want %q", asked, want)
	}
}

func TestAMethodNoRouteAnswersIsRefusedOnlyAfterWhatAReadOfTheAddressAsks(t *testing.T) {
	w := newProtocolWorld(t)
	held := true
	var asked []string
	w.authz = func(req api.AuthzRequest) error {
		asked = append(asked, req.Method+" "+req.Permission+" "+req.Safety)
		if !held {
			return api.ErrDenied
		}
		return nil
	}
	for name, routes := range map[string][]api.ProtocolRoute{"the read declared first": oneAddress(), "the read declared last": reversed(oneAddress())} {
		cfg := w.config()
		cfg.Routes = routes
		door, err := api.NewProtocol(cfg)
		if err != nil {
			t.Fatal(err)
		}
		held, asked = true, nil
		res := w.do(door, http.MethodPost, oneManifest, "Bearer good", strings.NewReader("a body no route of a read takes"))
		if res.Code != http.StatusMethodNotAllowed || !slices.Equal(res.Header().Values("Allow"), []string{"DELETE", "GET", "HEAD", "PUT"}) {
			t.Errorf("%s: %d, Allow %q", name, res.Code, res.Header().Values("Allow"))
		}
		if !slices.Equal(asked, []string{"GET example.read read"}) {
			t.Errorf("%s: asked %q", name, asked)
		}
		held = false
		for what, try := range map[string]struct {
			target, auth string
			status       int
		}{
			"a caller who may not read":                 {oneManifest, "Bearer good", http.StatusNotFound},
			"an Organization that is not there":         {"/v2/nobody/app/manifests/latest", "Bearer good", http.StatusNotFound},
			"a caller with no credential":               {oneManifest, "", http.StatusUnauthorized},
			"a credential that is refused":              {oneManifest, "Bearer bad", http.StatusUnauthorized},
			"an address no route answers by any method": {"/v2/acme/app/other/x", "Bearer good", http.StatusNotFound},
		} {
			if res := w.do(door, http.MethodPost, try.target, try.auth, nil); res.Code != try.status || res.Header().Get("Allow") != "" {
				t.Errorf("%s, %s: %d, Allow %q, want %d and none", name, what, res.Code, res.Header().Values("Allow"), try.status)
			}
		}
	}
	if w.reached != 0 {
		t.Errorf("%d refused requests reached the handler", w.reached)
	}
}

func reversed(routes []api.ProtocolRoute) []api.ProtocolRoute {
	slices.Reverse(routes)
	return routes
}

func TestAHeadCannotBeGivenToAnotherRouteThanTheGetOfItsAddress(t *testing.T) {
	w := newProtocolWorld(t)
	cfg := w.config()
	cfg.Routes = []api.ProtocolRoute{
		{Name: "a", Pattern: "{org}/{name}", Methods: []string{http.MethodGet}, Permission: "example.read"},
		{Name: "b", Pattern: "{org}/{name}", Methods: []string{http.MethodHead}, Permission: "example.push"},
	}
	if _, err := api.NewProtocol(cfg); !errors.Is(err, api.ErrProtocolAmbiguous) {
		t.Errorf("NewProtocol = %v, want ErrProtocolAmbiguous", err)
	}
	// A route of HEAD alone, over addresses no GET answers, is one like any other.
	cfg.Routes = cfg.Routes[1:]
	door, err := api.NewProtocol(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var got context.Context
	w.handle = func(rw http.ResponseWriter, r *http.Request, _ *api.ProtocolCall) {
		got = r.Context()
		rw.WriteHeader(http.StatusNoContent)
	}
	if res := w.do(door, http.MethodHead, "/v2/acme/app", "Bearer good", nil); res.Code != http.StatusNoContent || got == nil {
		t.Errorf("HEAD: %d", res.Code)
	}
}
