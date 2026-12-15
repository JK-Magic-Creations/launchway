package definition

import "testing"

func TestImageReferences(t *testing.T) {
	digest := "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	good := []struct {
		ref, registry, repo, tag string
		pinned                   bool
	}{
		{"registry.example/team/tool:1.2", "registry.example", "team/tool", "1.2", false},
		{"registry.example/tool@" + digest, "registry.example", "tool", "", true},
		{"registry.example/team/tool:1.2@" + digest, "registry.example", "team/tool", "1.2", true},
		{"registry.example:5000/a/b/c:v1_final-2", "registry.example:5000", "a/b/c", "v1_final-2", false},
		{"localhost/tool:dev", "localhost", "tool", "dev", false},
		{"localhost:5000/tool:dev", "localhost:5000", "tool", "dev", false},
		{"10.0.0.5:5000/tool:1", "10.0.0.5:5000", "tool", "1", false},
		{"[::1]:5000/tool:1", "[::1]:5000", "tool", "1", false},
		{"ghcr.example/org/under_score/dot.name:1", "ghcr.example", "org/under_score/dot.name", "1", false},
	}
	for _, c := range good {
		img, issue := parseImage(c.ref, DefaultLimits())
		if issue != nil {
			t.Errorf("%s was refused: %s", c.ref, issue.message)
			continue
		}
		if img.Ref != c.ref || img.Registry != c.registry || img.Repository != c.repo || img.Tag != c.tag || img.Pinned != c.pinned {
			t.Errorf("%s read as %+v", c.ref, img)
		}
	}
	bad := []struct{ ref, msg string }{
		{"", "the image is empty"},
		{"alpine", "does not say which registry"},
		{"alpine:3.22", "does not say which registry"},
		{"library/alpine:3.22", "does not say which registry"},
		{"registry.example/tool", "names no tag and no digest"},
		{"registry.example/team/tool", "which would silently mean the tag latest"},
		{"https://registry.example/tool:1", "write the reference without the scheme: registry.example/tool:1"},
		{"registry.example/Tool:1", "repository names are lower case"},
		{"registry.example/tool:1 extra", "no spaces"},
		{"registry.example/tool:", "not a valid tag"},
		{"registry.example/tool:-x", "not a valid tag"},
		{"registry.example/tool@sha256:abc", "is not a digest"},
		{"registry.example/tool@sha256:" + "0123456789ABCDEF0123456789abcdef0123456789abcdef0123456789abcdef", "is not a digest"},
		{"registry.example/tool@md5:0123456789abcdef0123456789abcdef", "is not a digest"},
		{"registry.example//tool:1", "empty part"},
		{"registry.example/tool/:1", "empty part"},
		{"registry.example/-tool:1", "not a valid repository name"},
		{"registry.example/to..ol:1", "not a valid repository name"},
		{"reg_istry.example/tool:1", "not a registry address"},
		{"user:pass@registry.example/tool:1", "not a digest"},
		{"registry.example:99999999/tool:1", "not a registry address"},
	}
	for _, c := range bad {
		_, issue := parseImage(c.ref, DefaultLimits())
		if issue == nil {
			t.Errorf("%q was accepted", c.ref)
			continue
		}
		if !containsText(issue.message+" "+issue.suggestion, c.msg) {
			t.Errorf("%q: got %q (%q), want %q", c.ref, issue.message, issue.suggestion, c.msg)
		}
	}
}

func TestAnImageThatIsTooLongNamesTheLimit(t *testing.T) {
	_, issue := parseImage("registry.example/"+string(make([]byte, 0))+"aaaaaaaaaaaaaaaaaaaaaaaa:1", Limits{ImageBytes: 20}.filled())
	if issue == nil || issue.limit != "image_bytes" {
		t.Fatalf("got %+v", issue)
	}
}

func TestAShortNameSuggestsTheFullAddress(t *testing.T) {
	_, issue := parseImage("alpine:3.22", DefaultLimits())
	if issue == nil || issue.suggestion != "write the registry first, for example registry.example/alpine:3.22" {
		t.Fatalf("got %+v", issue)
	}
}
