package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// heldRequest is a request whose headers the server has read and whose body it is waiting for: it said "100 Continue", which it does
// only after it let the caller in.
type heldRequest struct {
	op   contract.Operation
	conn net.Conn
	in   *bufio.Reader
	body []byte
}

// writingOperations are the operations of the contract that a member calls, in their Organization or for their own account, and that take
// a body.
func writingOperations(t *testing.T) []contract.Operation {
	t.Helper()
	doc, err := contract.Parse(builtContract(t))
	if err != nil {
		t.Fatal(err)
	}
	var out []contract.Operation
	for _, op := range doc.Operations() {
		if op.Method != http.MethodGet && op.Body != nil && op.Auth == "required" && (op.Scope == "organization" && op.Credential == "" || op.Credential == contract.CredentialPerson) {
			out = append(out, op)
		}
	}
	if len(out) < 50 {
		t.Fatalf("only %d operations write with a body: the table is not made from the contract", len(out))
	}
	return out
}

// sampleOf is a value a parameter takes.
func sampleOf(p contract.Param) string {
	if enum, ok := p.Schema["enum"].([]any); ok {
		return fmt.Sprint(enum[0])
	}
	switch {
	case p.Name == "organization":
		return "acme"
	case p.Schema["format"] == "uuid":
		return uuid.NewString()
	}
	form, ok := p.Schema["pattern"].(string)
	for _, s := range []string{"sample-1", "1", strings.Repeat("a", 40), strings.Repeat("a", 64)} {
		if p.Schema["type"] == "integer" && s == "1" || p.Schema["type"] != "integer" && (!ok || regexp.MustCompile(form).MatchString(s)) {
			return s
		}
	}
	return "no value of the form is known"
}

// headersOf are the request line and the headers of the operation, with everything the contract requires, and a body for it.
func headersOf(t *testing.T, cookies map[string]string, op contract.Operation) (head string, body []byte) {
	t.Helper()
	body = []byte("{}")
	if len(op.Body.Examples) > 0 {
		var err error
		if body, err = json.Marshal(op.Body.Examples[0]); err != nil {
			t.Fatal(err)
		}
	}
	path, query, text := op.Path, []string{}, strings.Builder{}
	for _, p := range op.Params {
		switch {
		case p.In == "path":
			path = strings.ReplaceAll(path, "{"+p.Name+"}", sampleOf(p))
		case p.In == "query" && p.Required:
			query = append(query, p.Name+"="+sampleOf(p))
		}
	}
	if len(query) > 0 {
		path += "?" + strings.Join(query, "&")
	}
	kind := "application/json"
	if op.Body.Raw {
		kind = "application/octet-stream"
	}
	fmt.Fprintf(&text, "%s %s HTTP/1.1\r\nHost: launchway.test\r\nOrigin: %s\r\n%s: 1\r\nContent-Type: %s\r\nContent-Length: %d\r\nExpect: 100-continue\r\nConnection: close\r\n", op.Method, path, publicOrigin, access.CSRFHeader, kind, len(body))
	if op.Idempotency != "none" {
		fmt.Fprintf(&text, "Idempotency-Key: %s\r\n", uuid.NewString())
	}
	if op.Concurrency == "etag" {
		text.WriteString("If-Match: \"1\"\r\n")
	}
	for name, value := range cookies {
		fmt.Fprintf(&text, "Cookie: %s=%s\r\n", name, value)
	}
	return text.String() + "\r\n", body
}

// hold sends the headers of the operation as the browser of the cookies and waits until the server asks for the body; nil, with the test
// failed, when it was refused before.
func (r *running) hold(t *testing.T, cookies map[string]string, op contract.Operation) *heldRequest {
	t.Helper()
	head, body := headersOf(t, cookies, op)
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", strings.TrimPrefix(r.base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := conn.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	h := &heldRequest{op: op, conn: conn, in: bufio.NewReader(conn), body: body}
	if _, err = io.WriteString(conn, head); err != nil {
		t.Fatal(err)
	}
	line, err := h.in.ReadString('\n')
	if err != nil || !strings.Contains(line, "100 Continue") {
		rest, rerr := io.ReadAll(h.in)
		t.Errorf("%s was not let in: %q %v %v\n%s", op.ID, line, err, rerr, rest)
		return nil
	}
	if _, err = h.in.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	return h
}

// answer sends the body that was held and returns the answer.
func (h *heldRequest) answer(t *testing.T) (int, string) {
	t.Helper()
	if _, err := h.conn.Write(h.body); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(h.in, nil)
	if err != nil {
		t.Fatalf("%s: %v", h.op.ID, err)
	}
	body, err := io.ReadAll(res.Body)
	if cerr := res.Body.Close(); err != nil || cerr != nil {
		t.Fatalf("%s: %v %v", h.op.ID, err, cerr)
	}
	return res.StatusCode, string(body)
}

// Whoever sends a request decides how long its body takes. A request of a member that was let in before they were removed, or before they
// lost the right, does nothing once its body comes: for every operation of the contract that writes, so for the next one too.
func TestABodyThatComesAfterTheCallerLostTheRightChangesNothing(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	operator := map[string]string{}
	r.registerWith(operator, hostCodeOf(t, s))
	owner := aNamedOrganizationWithItsOwner(t, r, operator, "acme")
	doc, err := contract.Parse(builtContract(t))
	if err != nil {
		t.Fatal(err)
	}
	viewerMay := func(op contract.Operation) bool {
		p, ok := doc.Permission(op.Permission)
		return ok && slices.Contains(p.Roles, access.RoleViewer)
	}
	for name, c := range map[string]struct {
		lose    func(member string) (int, []byte)
		refused func(op contract.Operation) int
	}{
		"removed": {
			lose: func(member string) (int, []byte) {
				return r.browse(owner.cookies, "DELETE", "/v1/organizations/acme/members/"+member, nil)
			},
			refused: func(op contract.Operation) int {
				if op.Scope != "organization" {
					return http.StatusUnauthorized
				}
				return http.StatusNotFound
			},
		},
		"made a viewer": {
			lose: func(member string) (int, []byte) {
				return r.browse(owner.cookies, "PUT", "/v1/organizations/acme/members/"+member+"/role", map[string]string{"role": access.RoleViewer})
			},
			refused: func(op contract.Operation) int {
				if op.Scope != "organization" || viewerMay(op) {
					return 0 // still theirs to do
				}
				return http.StatusNotFound
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			for ops := range slices.Chunk(writingOperations(t), 20) {
				o, me := r.invited(t, owner.cookies, "acme", "Sam Example", access.RoleOwner)
				held := make([]*heldRequest, 0, len(ops))
				for _, op := range ops {
					if h := r.hold(t, o.cookies, op); h != nil {
						held = append(held, h)
					}
				}
				if status, body := c.lose(me.Member.String()); status != 204 && status != 200 {
					t.Fatalf("take the right: %d %s", status, body)
				}
				for _, h := range held {
					status, body := h.answer(t)
					if want := c.refused(h.op); want != 0 && status != want {
						t.Errorf("%s (%s %s, %s) answers %d %s", h.op.ID, h.op.Method, h.op.Path, h.op.Permission, status, body)
					}
				}
			}
		})
	}
	r.stop()
	<-r.done
}

// ownChanges are the changes a person makes to their own account, outside the operations of an Organization, and what keeps each from
// doing something for a person who is removed meanwhile. Inside an Organization nothing need be listed: the door holds the caller of every
// operation that changes something (api.CallerHolder).
var ownChanges = map[string]string{
	"addMemberSSHKey":      "holds the member (byMember)",
	"finishMemberPasskey":  "holds the member (byMember)",
	"finishMemberStepUp":   "holds the member (byMember)",
	"removeMemberIdentity": "holds the member (holdSelf)",
	"removeMemberPasskey":  "holds the member (byMember)",
	"removeMemberSSHKey":   "holds the member (byMember)",
	"renameMember":         "holds the member (byMember)",
	"revokeMemberSession":  "only ends a session",
	"signOutMember":        "only ends a session",
	"startIdentityLink":    "gives nothing: the end of the trip reads the session again (liveMember)",
	"startMemberPasskey":   "gives nothing: its finish holds the member",
	"startMemberStepUp":    "gives nothing: its finish holds the member",
	"startProviderStepUp":  "gives nothing: the end of the trip reads the session again (liveMember)",
}

// An operation a member calls that changes something either runs through the door that holds its caller, or is listed above with what does
// it instead: a new one fails here until somebody has thought about it.
func TestEveryChangeAMemberMakesHoldsItsCaller(t *testing.T) {
	doc, err := contract.Parse(builtContract(t))
	if err != nil {
		t.Fatal(err)
	}
	listed := maps.Clone(ownChanges)
	for _, op := range doc.Operations() {
		switch {
		case op.Safety == contract.SafetyRead || op.Auth != "required":
		case op.Scope == "organization":
			if op.Credential == "" && (op.NoUnit || op.Safe()) {
				t.Errorf("%s changes something in an Organization without the door's transaction, which holds its caller", op.ID)
			}
		case op.Credential == contract.CredentialPerson:
			if listed[op.ID] == "" {
				t.Errorf("%s changes something of a person and nothing says how its caller is held: make it with byMember, and list it", op.ID)
			}
			delete(listed, op.ID)
		}
	}
	for id := range listed {
		t.Errorf("%s is listed and not in the contract", id)
	}
}

var _ api.CallerHolder = (*access.Service)(nil)
