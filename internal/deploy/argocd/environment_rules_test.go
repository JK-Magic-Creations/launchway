package argocd

import (
	"context"
	"strings"
	"testing"
)

func TestPathRulesBindToEnvironments(t *testing.T) {
	r := Repo{Paths: []PathRule{
		{Projects: []string{"shop"}, Files: []string{"shop-sandbox/**"}, Environments: []string{"shop-sandbox"}},
		{Projects: []string{"shop"}, Files: []string{"shop-prod/**"}, Environments: []string{"shop-prod"}},
		{Projects: []string{"shop"}, Files: []string{"shared/**"}},
		{Projects: []string{"shop"}, Files: []string{"any/**"}, Environments: []string{"*"}},
	}}
	for _, c := range []struct {
		env, file string
		want      bool
	}{
		{"shop-sandbox", "shop-sandbox/values.yaml", true},
		{"shop-sandbox", "shop-prod/values.yaml", false}, // a lower environment naming a production file
		{"shop-prod", "shop-prod/values.yaml", true},
		{"shop-prod", "shop-sandbox/values.yaml", false},
		{"", "shop-prod/values.yaml", false},        // no environment named: refused by a rule that lists some
		{"unknown", "shop-prod/values.yaml", false}, // an environment the rule does not list
		{"shop-prod", "shared/values.yaml", true},   // a rule with no environments: as before
		{"", "shared/values.yaml", true},
		{"unknown", "shared/values.yaml", true},
		{"shop-prod", "any/x.yaml", true},
		{"", "any/x.yaml", false}, // a pattern that matches everything does not match "no environment"
	} {
		if got := r.FileAllowedIn("shop", c.env, c.file); got != c.want {
			t.Errorf("FileAllowedIn(%q, %q) = %v, want %v", c.env, c.file, got, c.want)
		}
	}
	if r.FileAllowed("shop", "shop-prod/values.yaml") || !r.FileAllowed("shop", "shared/values.yaml") {
		t.Error("FileAllowed (no environment) must refuse a rule that lists environments and keep the others")
	}
}

func TestApplicationRulesBindToEnvironments(t *testing.T) {
	tg := Target{Applications: []AppRule{
		{Projects: []string{"shop"}, Names: []string{"shop-prod"}, Environments: []string{"shop-prod"}},
		{Projects: []string{"shop"}, Names: []string{"shop-sandbox"}},
		{Projects: []string{"shop"}, Names: []string{"any-*"}, Environments: []string{"*"}},
	}}
	for _, c := range []struct {
		env, app string
		want     bool
	}{
		{"shop-prod", "shop-prod", true},
		{"shop-sandbox", "shop-prod", false},
		{"", "shop-prod", false},
		{"unknown", "shop-prod", false},
		{"shop-sandbox", "shop-sandbox", true}, // no environments listed: as before
		{"", "shop-sandbox", true},
		{"shop-prod", "any-x", true},
		{"", "any-x", false},
	} {
		if got := tg.AppAllowedIn("shop", c.env, c.app); got != c.want {
			t.Errorf("AppAllowedIn(%q, %q) = %v, want %v", c.env, c.app, got, c.want)
		}
	}
	// Requests that carry no environment (observing, commands) match by
	// project and name, as before.
	if !tg.AppAllowed("shop", "shop-prod") || tg.AppAllowed("other", "shop-prod") {
		t.Error("AppAllowed")
	}
}

func TestEnvironmentPatternsAreChecked(t *testing.T) {
	c := Config{
		Targets: map[string]Target{"cluster-a": {Kubernetes: Kubernetes{Context: "kind-x"},
			Applications: []AppRule{{Projects: []string{"shop"}, Names: []string{"shop"}, Environments: []string{"shop-["}}}}},
		Repos: map[string]Repo{"gitops": {URL: "https://git.example/gitops.git", Paths: []PathRule{{Projects: []string{"shop"}, Files: []string{"**"}}}}},
	}
	if err := c.Check(); err == nil {
		t.Error("a bad environment pattern in an application rule was accepted")
	}
	c.Targets["cluster-a"] = Target{Kubernetes: Kubernetes{Context: "kind-x"}, Applications: []AppRule{{Projects: []string{"shop"}, Names: []string{"shop"}}}}
	c.Repos["gitops"] = Repo{URL: "https://git.example/gitops.git", Paths: []PathRule{{Projects: []string{"shop"}, Files: []string{"**"}, Environments: []string{"shop-["}}}}
	if err := c.Check(); err == nil {
		t.Error("a bad environment pattern in a path rule was accepted")
	}
}

// The actions refuse a step for another environment before any Git or
// cluster access.
func TestActionsRefuseAnotherEnvironment(t *testing.T) {
	bare, _ := bareRepo(t)
	_, cl := fakeCluster(t, map[string]any{"apiVersion": "argoproj.io/v1alpha1", "kind": "Application",
		"metadata": map[string]any{"name": "shop", "namespace": "argocd"}})
	a := agentFor(t, bare, cl)
	rc := a.Config.Repos["gitops"]
	rc.Paths = []PathRule{
		{Projects: []string{"shop"}, Files: []string{"sandbox.yaml"}, Environments: []string{"shop-sandbox"}},
		{Projects: []string{"shop"}, Files: []string{"a.yaml"}, Environments: []string{"shop-prod"}},
	}
	a.Config.Repos["gitops"] = rc
	log := func(string, ...any) {}
	for env, want := range map[string]string{"shop-sandbox": "may not change a.yaml", "": "may not change a.yaml", "shop-prod": ""} {
		j := applyJob("dep_"+strings.ReplaceAll(env, "-", "_"), "2")
		j.Deploy.Environment = env
		_, err := a.Apply(context.Background(), j, log)
		switch {
		case want == "" && err != nil:
			t.Errorf("environment %q: %v", env, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("environment %q: got %v, want a refusal %q", env, err, want)
		}
	}

	// The application rule.
	t2 := a.Config.Targets["cluster-a"]
	t2.Applications = []AppRule{{Projects: []string{"shop"}, Names: []string{"shop"}, Environments: []string{"shop-prod"}}}
	a.Config.Targets["cluster-a"] = t2
	rc.Paths = []PathRule{{Projects: []string{"shop"}, Files: []string{"**"}}}
	a.Config.Repos["gitops"] = rc
	for env, refused := range map[string]bool{"shop-sandbox": true, "": true, "shop-prod": false} {
		j := applyJob("dep_app_"+strings.ReplaceAll(env, "-", "_"), "3")
		j.Deploy.Environment = env
		_, err := a.Apply(context.Background(), j, log)
		if refused != (err != nil && strings.Contains(err.Error(), "may not deploy application shop")) || (!refused && err != nil) {
			t.Errorf("environment %q: refused=%v, err %v", env, refused, err)
		}
		r := revertOf(j.Deploy.Deployment)
		r.Deploy.Environment = env
		if _, err := a.Revert(context.Background(), r, log); refused != (err != nil && strings.Contains(err.Error(), "may not deploy application shop")) {
			t.Errorf("revert, environment %q: refused=%v, err %v", env, refused, err)
		}
	}
}
