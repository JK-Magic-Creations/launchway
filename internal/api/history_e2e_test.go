package api

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func historyDo(t *testing.T, e *env, method, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	req.Header.Set("X-Launchway-CSRF", "1")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestHistoryEndpoints(t *testing.T) {
	e := setupStore(t)
	code, body := historyDo(t, e, "GET", "/api/v1/history/policy", "")
	if code != 200 || !strings.Contains(body, `"run_days":90`) || !strings.Contains(body, `"audit_days":400`) {
		t.Fatalf("policy %d %s", code, body)
	}
	if code, body = historyDo(t, e, "PUT", "/api/v1/history/policy", `{"run_days":120,"archive":"off"}`); code != 200 || !strings.Contains(body, `"run_days":120`) {
		t.Fatalf("set %d %s", code, body)
	}
	if code, _ = historyDo(t, e, "PUT", "/api/v1/history/policy", `{"project":"demo","run_days":30}`); code != 400 {
		t.Fatalf("a shorter override gave %d", code)
	}
	if code, _ = historyDo(t, e, "PUT", "/api/v1/runs/run_nope/keep", `{}`); code != 404 {
		t.Fatalf("keep an unknown run gave %d", code)
	}
	if code, _ = historyDo(t, e, "GET", "/api/v1/archive/run_nope", ""); code != 404 {
		t.Fatalf("an unknown archived run gave %d", code)
	}
	if code, _ = historyDo(t, e, "GET", "/api/v1/log-search?q=x", ""); code != 400 {
		t.Fatalf("a one letter search gave %d", code)
	}
	code, body = historyDo(t, e, "GET", "/api/v1/log-search?q=needle", "")
	if code != 200 || !strings.Contains(body, `"done"`) {
		t.Fatalf("search %d %s", code, body)
	}
	if code, _ = historyDo(t, e, "GET", "/api/v1/runs?from=nonsense", ""); code != 400 {
		t.Fatalf("a bad date gave %d", code)
	}
	// The audit trail: the policy change above is in it, chained, and the check passes.
	code, body = historyDo(t, e, "GET", "/api/v1/audit/verify", "")
	if code != 200 || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("verify %d %s", code, body)
	}
	code, body = historyDo(t, e, "GET", "/api/v1/audit/export", "")
	if code != 200 {
		t.Fatalf("export %d", code)
	}
	n := 0
	sc := bufio.NewScanner(strings.NewReader(body))
	for sc.Scan() {
		var row struct {
			Action, Hash string
		}
		if json.Unmarshal(sc.Bytes(), &row) != nil || row.Hash == "" {
			t.Fatalf("an exported line without a hash: %s", sc.Text())
		}
		n++
	}
	if n == 0 || !strings.Contains(body, "history.policy.set") {
		t.Fatalf("export has %d entries: %s", n, body)
	}
}

// The Flight's own JSON says whether it is kept, so a page can offer Keep or Unkeep without asking elsewhere.
func TestRunSaysWhetherItIsKept(t *testing.T) {
	e := setupStore(t)
	id := e.start(t, "pipeline: kept\nsteps:\n  one:\n    image: none\n    run: echo hi\n")
	kept := func() bool {
		code, body := historyDo(t, e, "GET", "/api/v1/runs/"+id, "")
		if code != 200 {
			t.Fatalf("run %d %s", code, body)
		}
		var d struct {
			Kept bool `json:"kept"`
		}
		if err := json.Unmarshal([]byte(body), &d); err != nil {
			t.Fatal(err)
		}
		return d.Kept
	}
	if kept() {
		t.Fatal("a new Flight is kept")
	}
	if code, body := historyDo(t, e, "PUT", "/api/v1/runs/"+id+"/keep", `{"kept":true}`); code != 200 {
		t.Fatalf("keep %d %s", code, body)
	}
	if !kept() {
		t.Fatal("a kept Flight does not say so")
	}
	historyDo(t, e, "PUT", "/api/v1/runs/"+id+"/keep", `{"kept":false}`)
	if kept() {
		t.Fatal("an unkept Flight still says kept")
	}
}
