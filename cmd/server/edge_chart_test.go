package main

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Every operation whose body may be larger than the edge proxy reads whole has a route of its own there: a new one that is left out
// would be refused at the edge, though the server takes it.
func TestTheEdgeProxyLetsEveryLargeBodyThrough(t *testing.T) {
	var doc struct {
		Classes map[string]struct {
			MaxBodyBytes int64 `yaml:"max-body-bytes"`
		} `yaml:"x-launchway-classes"`
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	raw, err := os.ReadFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err = yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	template, err := os.ReadFile("../../deploy/chart/templates/edge-proxy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var routes []*regexp.Regexp
	for _, m := range regexp.MustCompile(`safe_regex: \{regex: "([^"]+)"\}`).FindAllStringSubmatch(string(template), -1) {
		routes = append(routes, regexp.MustCompile("^(?:"+m[1]+")$"))
	}
	whole := regexp.MustCompile(`http\.buffer\.v3\.Buffer, max_request_bytes: (\d+)`).FindStringSubmatch(string(template))
	if len(routes) == 0 || whole == nil || whole[1] != "1048576" {
		t.Fatalf("the proxy's routes and limit are not where the test reads them: %d routes, %v", len(routes), whole)
	}
	parameter := regexp.MustCompile(`\{[^}]+\}`)
	large := 0
	for path, operations := range doc.Paths {
		for method, node := range operations {
			if method != "post" && method != "put" && method != "patch" {
				continue
			}
			var operation struct {
				Class string `yaml:"x-launchway-class"`
			}
			if err = node.Decode(&operation); err != nil {
				t.Fatal(err)
			}
			if doc.Classes[operation.Class].MaxBodyBytes <= 1<<20 {
				continue
			}
			large++
			sample := parameter.ReplaceAllString(path, "x")
			if !strings.HasPrefix(sample, "/v1/") || !matchesAny(routes, sample) {
				t.Errorf("%s %s takes more than the edge proxy reads whole and has no route there", method, path)
			}
		}
	}
	if large == 0 {
		t.Fatal("no operation takes a large body: the test reads the contract wrongly")
	}
}

func matchesAny(routes []*regexp.Regexp, path string) bool {
	for _, r := range routes {
		if r.MatchString(path) {
			return true
		}
	}
	return false
}

// The name a client certificate must carry is part of how the certificate is checked: set beside it, the proxy ignores it and
// takes any certificate of the authority.
func TestTheEdgeProxyChecksTheNameOfAClientCertificate(t *testing.T) {
	raw, err := os.ReadFile("testdata/chart/edge.yaml")
	if err != nil {
		t.Fatal(err)
	}
	decoder := yaml.NewDecoder(strings.NewReader(string(raw)))
	for {
		var object struct {
			Data map[string]string `yaml:"data"`
		}
		if err = decoder.Decode(&object); err != nil {
			t.Fatalf("the render has no list of the authority of client certificates: %v", err)
		}
		text, ok := object.Data["clients.yaml"]
		if !ok {
			continue
		}
		var clients struct {
			Resources []struct {
				Context struct {
					Names []struct {
						Matcher struct {
							Exact string `yaml:"exact"`
						} `yaml:"matcher"`
					} `yaml:"match_typed_subject_alt_names"`
				} `yaml:"validation_context"`
			} `yaml:"resources"`
		}
		if err = yaml.Unmarshal([]byte(text), &clients); err != nil {
			t.Fatal(err)
		}
		if len(clients.Resources) != 1 || len(clients.Resources[0].Context.Names) != 1 || clients.Resources[0].Context.Names[0].Matcher.Exact != "launchway.example.com" {
			t.Errorf("the client certificate's name is not checked: %s", text)
		}
		return
	}
}
