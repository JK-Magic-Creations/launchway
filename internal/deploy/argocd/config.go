// Package argocd is the deploy runner's side of deploy and rollback steps
// with Argo CD: what it may touch (Config), how it reaches a cluster through
// the Kubernetes API (Cluster), the actions it does (commit and sync,
// revert and sync), and what it observes.
//
// Everything goes through the Kubernetes API with the runner's own
// identity: no Argo CD token, no step container, no kubectl. The operations
// are a closed set: read Applications, Rollouts and AnalysisRuns; set an
// Application's operation (to sync) and its refresh annotation.
package argocd

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// Config is the deploy section of a deploy runner's configuration.
type Config struct {
	// Targets this runner serves, by name: the names environments give in
	// the server's configuration.
	Targets map[string]Target `yaml:"targets"`
	// Repos are the GitOps repositories deploy steps may commit to, by the
	// name pipelines use (write_back.repo).
	Repos map[string]Repo `yaml:"repos"`
}

// Target is one cluster and what in it deploy steps may touch.
type Target struct {
	Kubernetes Kubernetes `yaml:"kubernetes"`
	// ArgoCDNamespace is where the Applications are; default argocd.
	ArgoCDNamespace string `yaml:"argocd_namespace"`
	// Applications lists which projects may deploy which applications.
	Applications []AppRule `yaml:"applications"`
	// RolloutNamespaces are the namespaces whose Rollouts deploy steps may
	// watch.
	RolloutNamespaces []string `yaml:"rollout_namespaces"`
	// ConfigNamespaces are the namespaces where the runner may write the
	// ConfigMaps Launchway owns (application configuration) and roll the
	// workloads that read them. None: it delivers no configuration.
	ConfigNamespaces []string `yaml:"config_namespaces"`
	// RefreshAnnotation, true unless set to false, asks Argo CD to look at
	// the repository at once after a commit (the refresh annotation), so
	// that it notices the commit without waiting for its next poll. It needs
	// patch on the Application; without that right it is skipped, with a
	// note in the step's log.
	RefreshAnnotation *bool `yaml:"refresh"`
	// Inspect says what people may look at and do through this runner in
	// the namespaces above. Everything is off unless set: the runner's
	// cluster role must grant the matching rights (the chart value
	// delivery.deployRunner.rbac.inspect).
	Inspect Inspect `yaml:"inspect"`
}

// Inspect is what a target lets people see and do (see inspect.go).
type Inspect struct {
	// Read lets the runner build the tree of a delivery's objects and show
	// manifests (names and keys of Secrets only, never their values).
	Read bool `yaml:"read"`
	// Logs lets it read pods' logs.
	Logs bool `yaml:"logs"`
	// Control lets it pause, resume, restart and scale a delivery's workload.
	Control bool `yaml:"control"`
	// ScaleMax is the most replicas a person may scale a workload to; 0
	// turns scaling off.
	ScaleMax int `yaml:"scale_max"`
	// Exec lets it open an interactive shell in a pod of the delivery,
	// Forward open a port of one, and Debug add a debug container to one
	// (access to running workloads). Each is off unless set, and needs the
	// matching rights in the cluster role (the chart values
	// delivery.deployRunner.rbac.inspect.exec, forward and debug).
	Exec    bool `yaml:"exec"`
	Forward bool `yaml:"forward"`
	Debug   bool `yaml:"debug"`
	// DebugImages are the images a debug container may use, exactly as
	// written; none means debug containers are refused.
	// Each must be pinned by digest (name@sha256:...), so what runs next to a
	// production container is the image that was reviewed.
	DebugImages []string `yaml:"debug_images"`
	// DebugAsRoot lets a debug container run as root; by default it must
	// not (the pod refuses an image that would).
	DebugAsRoot bool `yaml:"debug_as_root"`
}

// Kubernetes says how to reach a target's cluster. It must say so
// explicitly: a deploy runner never uses whatever context happens to be
// current.
type Kubernetes struct {
	InCluster  bool   `yaml:"in_cluster"`
	Kubeconfig string `yaml:"kubeconfig"` // default: the usual kubeconfig files
	Context    string `yaml:"context"`
}

// AppRule lets projects deploy applications.
type AppRule struct {
	Projects []string `yaml:"projects"` // names or patterns
	Names    []string `yaml:"names"`    // application names or patterns
	// Environments, when set, limits the rule to deploy steps for these
	// environments (names or patterns). A step for another environment, or one
	// that names none, is refused. Empty: any environment, as before. It binds
	// deploy and revert actions only; observing, commands and looking into a
	// delivery carry no environment and match the rule by project and name.
	Environments []string `yaml:"environments"`
}

// Repo is a GitOps repository.
type Repo struct {
	URL string `yaml:"url"` // what the runner clones and pushes to
	// ArgoCDURL is the repository's address as Argo CD's Applications write
	// it (spec.source.repoURL), when it differs from URL; default URL.
	ArgoCDURL string `yaml:"argocd_url"`
	// Credentials name a secret in one of the runner's secret stores: the
	// token or password for HTTP basic authentication. Never in this file.
	Credentials *pipeline.SecretRef `yaml:"credentials"`
	Username    string              `yaml:"username"` // default launchway
	// Hosted says Launchway itself hosts the repository, and url is its
	// address. Deploy steps then write to it with the step's own credential
	// (the environment's write_back) and never with a stored one; credentials
	// here, if any, only read (observing what Argo CD has synced).
	Hosted bool `yaml:"hosted"`
	// Paths lists which projects may change which files (patterns, where
	// ** matches any number of directories).
	Paths  []PathRule `yaml:"paths"`
	Author Author     `yaml:"author"`
}

// PathRule lets projects change files.
type PathRule struct {
	Projects []string `yaml:"projects"`
	Files    []string `yaml:"files"`
	// Environments, when set, limits the rule to deploy steps for these
	// environments (names or patterns): a step for another environment, or
	// one that names none, may not change the files. Empty: any environment.
	Environments []string `yaml:"environments"`
}

// Author is who the runner's commits are by.
type Author struct {
	Name  string `yaml:"name"`  // default Launchway
	Email string `yaml:"email"` // default launchway@localhost
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// Check checks the configuration and fills in defaults.
func (c *Config) Check() error {
	if len(c.Targets) == 0 {
		return errors.New("deploy: list at least one target under targets")
	}
	for name, t := range c.Targets {
		where := "deploy.targets." + name
		if !nameRe.MatchString(name) {
			return fmt.Errorf("%s: use lower-case letters, digits and hyphens", where)
		}
		k := t.Kubernetes
		switch {
		case k.InCluster && (k.Kubeconfig != "" || k.Context != ""):
			return fmt.Errorf("%s.kubernetes: give in_cluster: true, or a context (and optionally a kubeconfig), not both", where)
		case !k.InCluster && k.Context == "":
			return fmt.Errorf("%s.kubernetes: say which cluster: in_cluster: true, or context: <a kubeconfig context>; the current context is never used", where)
		}
		if t.ArgoCDNamespace == "" {
			t.ArgoCDNamespace = "argocd"
		}
		if len(t.Applications) == 0 {
			return fmt.Errorf("%s: list which projects may deploy which applications under applications", where)
		}
		for _, r := range t.Applications {
			if len(r.Projects) == 0 || len(r.Names) == 0 {
				return fmt.Errorf("%s.applications: every rule needs projects and names", where)
			}
			if err := checkPatterns(slices.Concat(r.Projects, r.Names, r.Environments)); err != nil {
				return fmt.Errorf("%s.applications: %w", where, err)
			}
		}
		c.Targets[name] = t
	}
	for name, r := range c.Repos {
		where := "deploy.repos." + name
		if !nameRe.MatchString(name) {
			return fmt.Errorf("%s: use lower-case letters, digits, hyphens and underscores", where)
		}
		if r.URL == "" {
			return fmt.Errorf("%s: url is required", where)
		}
		if err := r.checkAddress(where); err != nil {
			return err
		}
		if r.ArgoCDURL == "" {
			r.ArgoCDURL = r.URL
		}
		if r.Username == "" {
			r.Username = "launchway"
		}
		if r.Author.Name == "" {
			r.Author.Name = "Launchway"
		}
		if r.Author.Email == "" {
			r.Author.Email = "launchway@localhost"
		}
		if r.Credentials != nil && (!pipeline.ValidStoreName(r.Credentials.Store) || r.Credentials.Key == "") {
			return fmt.Errorf("%s.credentials: name a store and a key, as in { store: vault, key: ci/gitops, field: token }", where)
		}
		if len(r.Paths) == 0 {
			return fmt.Errorf("%s: list which projects may change which files under paths", where)
		}
		for _, p := range r.Paths {
			if len(p.Projects) == 0 || len(p.Files) == 0 {
				return fmt.Errorf("%s.paths: every rule needs projects and files", where)
			}
			if err := checkPatterns(slices.Concat(p.Projects, p.Environments)); err != nil {
				return fmt.Errorf("%s.paths: %w", where, err)
			}
		}
		c.Repos[name] = r
	}
	return nil
}

// checkAddress checks a repository's address: no credentials in it, and a
// hosted repository's is Launchway's, over http or https.
func (r Repo) checkAddress(where string) error {
	if strings.Contains(r.URL, "@") && strings.Contains(r.URL, "://") {
		return fmt.Errorf("%s: the url must not hold credentials; name them under credentials", where)
	}
	if r.Hosted && !strings.HasPrefix(r.URL, "https://") && !strings.HasPrefix(r.URL, "http://") {
		return fmt.Errorf("%s: a hosted repository's url is Launchway's address over http or https", where)
	}
	return nil
}

func checkPatterns(ps []string) error {
	for _, p := range ps {
		if _, err := path.Match(p, ""); err != nil {
			return fmt.Errorf("%q is not a valid pattern", p)
		}
	}
	return nil
}

func matchAny(patterns []string, v string) bool {
	for _, p := range patterns {
		if ok, _ := path.Match(p, v); ok {
			return true
		}
	}
	return false
}

// envAllowed reports whether a rule's environments let a step for env
// through: no environments listed means any; otherwise env must be named, and
// match one of them. An empty env never matches a list (not even "*"): a step
// that does not say where it deploys is refused by a rule that does.
func envAllowed(environments []string, env string) bool {
	if len(environments) == 0 {
		return true
	}
	return env != "" && matchAny(environments, env)
}

// AppAllowed reports whether a project may deploy an application on the
// target, whatever the environment. It is for requests that carry no
// environment (observing a deployment, a command on a rollout, looking into a
// delivery); a deploy or revert action asks AppAllowedIn.
func (t Target) AppAllowed(project, app string) bool {
	for _, r := range t.Applications {
		if matchAny(r.Projects, project) && matchAny(r.Names, app) {
			return true
		}
	}
	return false
}

// AppAllowedIn reports whether a project may deploy an application on the
// target for an environment: a rule that lists environments applies only to
// those, and refuses an empty one.
func (t Target) AppAllowedIn(project, env, app string) bool {
	for _, r := range t.Applications {
		if matchAny(r.Projects, project) && matchAny(r.Names, app) && envAllowed(r.Environments, env) {
			return true
		}
	}
	return false
}

// RolloutAllowed reports whether rollouts of a namespace may be watched.
func (t Target) RolloutAllowed(namespace string) bool {
	return slices.Contains(t.RolloutNamespaces, namespace)
}

// ConfigAllowed reports whether application configuration may be delivered to a
// namespace.
func (t Target) ConfigAllowed(namespace string) bool {
	return slices.Contains(t.ConfigNamespaces, namespace)
}

// Refresh reports whether to set the refresh annotation after a commit.
func (t Target) Refresh() bool { return t.RefreshAnnotation == nil || *t.RefreshAnnotation }

// FileAllowed reports whether a project may change a file of the repository
// in a step that names no environment: only rules that list none apply.
func (r Repo) FileAllowed(project, file string) bool { return r.FileAllowedIn(project, "", file) }

// FileAllowedIn reports whether a project may change a file of the
// repository in a step for an environment: a rule that lists environments
// applies only to those, and refuses an empty one.
func (r Repo) FileAllowedIn(project, env, file string) bool {
	for _, rule := range r.Paths {
		if !matchAny(rule.Projects, project) || !envAllowed(rule.Environments, env) {
			continue
		}
		for _, f := range rule.Files {
			if globMatch(f, file) {
				return true
			}
		}
	}
	return false
}

// AllowsProject reports whether any path rule of the repository lets the
// project change files in it.
func (r Repo) AllowsProject(project string) bool {
	for _, rule := range r.Paths {
		if matchAny(rule.Projects, project) && len(rule.Files) > 0 {
			return true
		}
	}
	return false
}

// globMatch matches a path against a pattern where a part ** matches any
// number of directories (none included).
func globMatch(pattern, name string) bool {
	return matchParts(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

func matchParts(ps, ns []string) bool {
	for len(ps) > 0 {
		if ps[0] == "**" {
			for i := 0; i <= len(ns); i++ {
				if matchParts(ps[1:], ns[i:]) {
					return true
				}
			}
			return false
		}
		if len(ns) == 0 {
			return false
		}
		if ok, _ := path.Match(ps[0], ns[0]); !ok {
			return false
		}
		ps, ns = ps[1:], ns[1:]
	}
	return len(ns) == 0
}
