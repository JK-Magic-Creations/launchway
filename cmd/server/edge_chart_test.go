package main

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The proxy holds no request body: a connection holds its bounded buffers, so that what the proxy holds is bounded by its counts of
// connections and requests, and slow and unfinished bodies are the server's to end.
func TestTheEdgeProxyReadsNoBodyWhole(t *testing.T) {
	template, err := os.ReadFile("../../deploy/chart/templates/edge-proxy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, holding := range []string{"http.buffer", "max_request_bytes", "with_request_body", "request_body_buffer_limit"} {
		if strings.Contains(string(template), holding) {
			t.Errorf("the edge proxy holds a body: %s", holding)
		}
	}
	if !strings.Contains(string(template), "alpn_protocols: [http/1.1]") {
		t.Error("the edge proxy offers more than HTTP/1.1, so that one connection may hold many requests")
	}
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

// The proxy lets through far more than the server holds, so that the server is the one to choose who waits: the least the chart
// takes is twice the bodies the server holds of callers with no sign-in.
func TestTheEdgeProxyHoldsMoreThanTheServerDoes(t *testing.T) {
	source, err := os.ReadFile("../../kernel/api/bodies.go")
	if err != nil {
		t.Fatal(err)
	}
	held := regexp.MustCompile(`anonymousBodies\s+= (\d+)`).FindStringSubmatch(string(source))
	schema, err := os.ReadFile("../../deploy/chart/values.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	least := regexp.MustCompile(`"maxUpstream": \{"type": "integer", "minimum": (\d+)\}`).FindStringSubmatch(string(schema))
	if held == nil || least == nil {
		t.Fatalf("the two numbers are not where the test reads them: %v %v", held, least)
	}
	server, err := strconv.Atoi(held[1])
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := strconv.Atoi(least[1])
	if err != nil {
		t.Fatal(err)
	}
	if proxy < 2*server {
		t.Errorf("the chart takes a proxy that holds %d requests to a server that holds %d bodies", proxy, server)
	}
	template, err := os.ReadFile("../../deploy/chart/templates/edge-proxy.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(template), "max_pending_requests: {{ int $e.maxUpstream }}"); got != 2 {
		t.Errorf("%d of the two clusters have the limit", got)
	}
}
