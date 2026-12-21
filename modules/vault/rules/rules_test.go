package rules

import (
	"errors"
	"strings"
	"testing"
)

const (
	projA = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a30"
	projB = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a31"
)

func TestValidName(t *testing.T) {
	for name, want := range map[string]bool{
		"deploy-token": true, "acme.registry_1": true, "0": true, "a": true, strings.Repeat("a", 63): true,
		"": false, "Deploy": false, "-a": false, ".a": false, "a b": false, "a/b": false, "a\x00": false, "é": false, strings.Repeat("a", 64): false,
	} {
		if got := ValidName(name); got != want {
			t.Errorf("ValidName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestEntryValidate(t *testing.T) {
	ok := Entry{Name: "deploy", StoreKind: StoreVault, StoreName: "corp-vault", Key: "apps/payments/deploy", Field: "token", Use: UseEnv, Description: "Deploy token"}
	if err := ok.Validate(); err != nil {
		t.Fatalf("a good entry is refused: %v", err)
	}
	for name, tc := range map[string]struct {
		edit func(*Entry)
		want error
	}{
		"bad name":        {func(e *Entry) { e.Name = "Deploy" }, ErrInvalidName},
		"bad use":         {func(e *Entry) { e.Use = "other" }, ErrInvalidUse},
		"empty use":       {func(e *Entry) { e.Use = "" }, ErrInvalidUse},
		"bad kind":        {func(e *Entry) { e.StoreKind = "file" }, ErrInvalidStore},
		"bad store name":  {func(e *Entry) { e.StoreName = "Corp" }, ErrInvalidStore},
		"empty key":       {func(e *Entry) { e.Key = "" }, ErrInvalidKey},
		"dot segment":     {func(e *Entry) { e.Key = "a/../b" }, ErrInvalidKey},
		"empty segment":   {func(e *Entry) { e.Key = "a//b" }, ErrInvalidKey},
		"leading slash":   {func(e *Entry) { e.Key = "/a" }, ErrInvalidKey},
		"star in key":     {func(e *Entry) { e.Key = "a/*" }, ErrInvalidKey},
		"long key":        {func(e *Entry) { e.Key = strings.Repeat("k", 201) }, ErrInvalidKey},
		"bad field":       {func(e *Entry) { e.Field = "a b" }, ErrInvalidField},
		"control in text": {func(e *Entry) { e.Description = "a\x1bb" }, ErrInvalidAbout},
		"long text":       {func(e *Entry) { e.Description = strings.Repeat("d", 501) }, ErrInvalidAbout},
	} {
		e := ok
		tc.edit(&e)
		if err := e.Validate(); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
	}
}

func TestParseDestination(t *testing.T) {
	for in, want := range map[string]Destination{
		"git.example.com":             {"git.example.com", "443", ""},
		"Git.Example.com:8443":        {"git.example.com", "8443", ""},
		"git.example.com/acme":        {"git.example.com", "443", "/acme"},
		"git.example.com:80/acme/app": {"git.example.com", "80", "/acme/app"},
		"[::1]:8080":                  {"::1", "8080", ""},
	} {
		got, ok := ParseDestination(in)
		if !ok || got != want {
			t.Errorf("ParseDestination(%q) = %v %v, want %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "*", "*.example.com", "u@example.com", "example.com:0", "example.com:65536", "example.com:x", "example.com/", "example.com/a/../b",
		"example.com/a//b", "example.com/a%2fb", "example..com", "::1", "[::1", "example.com/a b", "exa mple.com"} {
		if d, ok := ParseDestination(in); ok {
			t.Errorf("ParseDestination(%q) accepted as %v", in, d)
		}
	}
}

func TestMatchDestinationIsAtASegmentBoundary(t *testing.T) {
	hosts := []string{"git.example.com/acme", "registry.example.com:5000"}
	for _, tc := range []struct {
		host, port, path string
		want             bool
	}{
		{"git.example.com", "443", "/acme", true},
		{"git.example.com", "443", "/acme/app", true},
		{"git.example.com", "443", "/acme-evil", false},
		{"git.example.com", "443", "", false},
		{"git.example.com", "80", "/acme", false},
		{"registry.example.com", "5000", "/any/path", true},
		{"registry.example.com", "443", "", false},
		{"other.example.com", "443", "/acme", false},
	} {
		if got := MatchDestination(hosts, tc.host, tc.port, tc.path); got != tc.want {
			t.Errorf("%+v: got %v, want %v", tc, got, tc.want)
		}
	}
	if MatchDestination([]string{"not a host"}, "not a host", "443", "") {
		t.Error("an entry that does not parse covered an address")
	}
}

func goodBinding() Binding {
	return Binding{Projects: []string{projA}, Refs: []string{"refs/heads/main", "refs/heads/release-*"}, Events: []string{"push"}}
}

func TestBindingValidate(t *testing.T) {
	cred := goodBinding()
	cred.Hosts = []string{"git.example.com/acme"}
	if err := goodBinding().Validate(UseEnv); err != nil {
		t.Errorf("a good variable binding is refused: %v", err)
	}
	if err := cred.Validate(UseGit); err != nil {
		t.Errorf("a good credential binding is refused: %v", err)
	}
	if err := (Binding{Projects: []string{Any}, Refs: []string{Any}, Events: []string{Any}}).Validate(UseEnv); err != nil {
		t.Errorf("an explicit any is refused: %v", err)
	}
	bad := map[string]struct {
		b   Binding
		use Use
		err error
	}{
		"bad use":             {goodBinding(), "x", ErrInvalidUse},
		"no projects":         {Binding{Refs: []string{Any}, Events: []string{Any}}, UseEnv, ErrBinding},
		"no refs":             {Binding{Projects: []string{Any}, Events: []string{Any}}, UseEnv, ErrBinding},
		"no events":           {Binding{Projects: []string{Any}, Refs: []string{Any}}, UseEnv, ErrBinding},
		"project not an id":   {Binding{Projects: []string{"acme"}, Refs: []string{Any}, Events: []string{Any}}, UseEnv, ErrBinding},
		"project upper case":  {Binding{Projects: []string{strings.ToUpper(projA)}, Refs: []string{Any}, Events: []string{Any}}, UseEnv, ErrBinding},
		"ref without refs/":   {Binding{Projects: []string{Any}, Refs: []string{"main"}, Events: []string{Any}}, UseEnv, ErrBinding},
		"ref the whole space": {Binding{Projects: []string{Any}, Refs: []string{"refs/*"}, Events: []string{Any}}, UseEnv, ErrBinding},
		"ref pattern broken":  {Binding{Projects: []string{Any}, Refs: []string{"refs/heads/[a"}, Events: []string{Any}}, UseEnv, ErrBinding},
		"event upper case":    {Binding{Projects: []string{Any}, Refs: []string{Any}, Events: []string{"Push"}}, UseEnv, ErrBinding},
		"variable with hosts": {Binding{Projects: []string{Any}, Refs: []string{Any}, Events: []string{Any}, Hosts: []string{"git.example.com"}}, UseEnv, ErrBinding},
		"credential no hosts": {goodBinding(), UseGit, ErrBinding},
		"credential any host": {Binding{Projects: []string{Any}, Refs: []string{Any}, Events: []string{Any}, Hosts: []string{Any}}, UseRegistry, ErrBinding},
		"empty list entry":    {Binding{Projects: []string{""}, Refs: []string{Any}, Events: []string{Any}}, UseEnv, ErrBinding},
		"too many":            {Binding{Projects: make([]string, MaxListLen+1), Refs: []string{Any}, Events: []string{Any}}, UseEnv, ErrBinding},
	}
	for name, tc := range bad {
		if err := tc.b.Validate(tc.use); !errors.Is(err, tc.err) {
			t.Errorf("%s: got %v, want %v", name, err, tc.err)
		}
	}
}

func TestBindingAllows(t *testing.T) {
	b := Binding{Projects: []string{projA}, Refs: []string{"refs/heads/main", "refs/heads/release-*", "refs/tags/v*"}, Events: []string{"push"},
		Hosts: []string{"git.example.com/acme"}}
	push := Request{Project: projA, Ref: "refs/heads/main", RefKind: "branch", Event: "push", Host: "git.example.com", Port: "443", Path: "/acme/app"}
	for name, tc := range map[string]struct {
		edit func(*Request)
		use  Use
		want Why
	}{
		"the named branch":           {func(*Request) {}, UseGit, Allowed},
		"a variable ignores host":    {func(r *Request) { r.Host, r.Port, r.Path = "", "", "" }, UseEnv, Allowed},
		"a pattern branch":           {func(r *Request) { r.Ref = "refs/heads/release-1.2" }, UseGit, Allowed},
		"a tag":                      {func(r *Request) { r.Ref, r.RefKind = "refs/tags/v1", "tag" }, UseGit, Allowed},
		"another project":            {func(r *Request) { r.Project = projB }, UseGit, WhyProject},
		"no project":                 {func(r *Request) { r.Project = "" }, UseGit, WhyProject},
		"another branch":             {func(r *Request) { r.Ref = "refs/heads/feature" }, UseGit, WhyRef},
		"a star never crosses slash": {func(r *Request) { r.Ref = "refs/heads/release-1/x" }, UseGit, WhyRef},
		"a commit":                   {func(r *Request) { r.RefKind = "commit" }, UseGit, WhyRef},
		"no ref":                     {func(r *Request) { r.Ref = "" }, UseGit, WhyRef},
		"no kind":                    {func(r *Request) { r.RefKind = "" }, UseGit, WhyRef},
		"a pull request ref":         {func(r *Request) { r.Ref = "refs/pull/1/head" }, UseGit, WhyRef},
		"another event":              {func(r *Request) { r.Event = "manual" }, UseGit, WhyEvent},
		"no event":                   {func(r *Request) { r.Event = "" }, UseGit, WhyEvent},
		"another host":               {func(r *Request) { r.Host = "evil.example.com" }, UseGit, WhyHost},
		"another path":               {func(r *Request) { r.Path = "/other/app" }, UseGit, WhyHost},
		"no host for a credential":   {func(r *Request) { r.Host, r.Port = "", "" }, UseGit, WhyHost},
	} {
		r := push
		tc.edit(&r)
		if got := b.Allows(tc.use, r); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestAnyStandsForEveryProjectBranchTagAndEventButNeverACommit(t *testing.T) {
	b := Binding{Projects: []string{Any}, Refs: []string{Any}, Events: []string{Any}}
	if got := b.Allows(UseEnv, Request{Project: projB, Ref: "refs/tags/v1", RefKind: "tag", Event: "manual"}); got != Allowed {
		t.Errorf("any refused: %q", got)
	}
	if got := b.Allows(UseEnv, Request{Project: projB, Ref: "refs/heads/x", RefKind: "commit", Event: "manual"}); got != WhyRef {
		t.Errorf("a commit was allowed by any: %q", got)
	}
}

func TestAnEmptyBindingAllowsNothing(t *testing.T) {
	r := Request{Project: projA, Ref: "refs/heads/main", RefKind: "branch", Event: "push", Host: "git.example.com", Port: "443"}
	if got := (Binding{}).Allows(UseEnv, r); got == Allowed {
		t.Error("an empty binding allowed a request")
	}
}
