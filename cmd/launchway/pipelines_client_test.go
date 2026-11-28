package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// runs pipelines prints each pipeline with its newest Flight and says how to page on.
func TestCLIListsPipelines(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.String()
		fmt.Fprint(w, `{"pipelines":[{"project":"app","pipeline_file":"","latest":{"id":"run_1","project":"app","number":4,"status":"failed","event":"push","branch":"main","sha":"0123456789abcdef","created_at":1}},{"project":"app","pipeline_file":"nightly","latest":null}],"next_cursor":"abc"}`)
	}))
	defer srv.Close()
	var out bytes.Buffer
	if err := newClient(credentials{Server: srv.URL, Token: "lw_x"}, &out).pipelines([]string{"--project", "shop", "--limit", "10"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"(default)", "failed", "nightly", "never run", "--cursor abc"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	if !strings.Contains(got, "project=shop") || !strings.Contains(got, "limit=10") {
		t.Fatalf("asked %s", got)
	}
}

// runs logs --grep prints step:line: text for each match, and says when the search stopped early.
func TestCLIGrepsLogs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"step":"build","attempt":1,"seq":7,"text":"needle here"}`+"\n"+`{"done":true,"truncated":true,"reason":"matches","matches":1}`+"\n")
	}))
	defer srv.Close()
	var out bytes.Buffer
	if err := newClient(credentials{Server: srv.URL, Token: "lw_x"}, &out).logs([]string{"run_1", "--grep", "needle"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "build:7: needle here") || !strings.Contains(out.String(), "stopped early") {
		t.Fatalf("%s", out.String())
	}
}
