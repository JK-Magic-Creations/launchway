package secrets

import "testing"

func TestParseEntry(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Entry
		ok   bool
	}{
		{"git.example.invalid", Entry{Host: "git.example.invalid", Port: "443"}, true},
		{" GIT.Example.Invalid:8443 ", Entry{Host: "git.example.invalid", Port: "8443"}, true},
		{"git.example.invalid:8443/team/app", Entry{Host: "git.example.invalid", Port: "8443", Prefix: "/team/app"}, true},
		{"[::1]:8443/a", Entry{Host: "::1", Port: "8443", Prefix: "/a"}, true},
		{"", Entry{}, false},
		{"git.example.invalid/", Entry{}, false},
		{"git.example.invalid//a", Entry{}, false},
		{"git.example.invalid/a/../b", Entry{}, false},
		{"git.example.invalid/a%2fb", Entry{}, false},
		{"git.example.invalid/a b", Entry{}, false},
		{"git.example.invalid/a\\b", Entry{}, false},
		{"user@git.example.invalid", Entry{}, false},
	} {
		got, ok := ParseEntry(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("%q: got %+v %v, want %+v %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestMatchPicksTheMostSpecificPrefixAtASegmentBoundary(t *testing.T) {
	list := []string{"h.example.invalid", "h.example.invalid/team", "h.example.invalid/team/app", "bad entry", "other.example.invalid"}
	for _, tc := range []struct {
		host, path, want string
		ok               bool
	}{
		{"h.example.invalid", "/team/app/x", "/team/app", true},
		{"h.example.invalid", "/team/app", "/team/app", true},
		{"h.example.invalid", "/team/lib", "/team", true},
		{"h.example.invalid", "/team-evil", "", true},
		{"h.example.invalid", "", "", true},
		{"x.example.invalid", "/team", "", false},
	} {
		got, ok := Match(list, tc.host, "443", tc.path)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s%s: got %q %v, want %q %v", tc.host, tc.path, got, ok, tc.want, tc.ok)
		}
	}
	if _, ok := Match(list, "h.example.invalid", "8443", "/team"); ok {
		t.Error("another port is another host")
	}
	if _, ok := Match([]string{"h.example.invalid/team"}, "h.example.invalid", "443", "/other"); ok {
		t.Error("a path outside the only prefix is not covered")
	}
}
