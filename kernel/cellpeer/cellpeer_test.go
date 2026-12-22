package cellpeer_test

import (
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/cellpeer"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
)

const timeout = 5 * time.Second

func identity(t *testing.T, secrets ...byte) *cellpeer.Identity {
	t.Helper()
	// Each byte stands for a version of the key and its secret.
	var all []crypt.Derived
	for _, s := range secrets {
		all = append(all, crypt.Derived{Version: uint32(s), Secret: [32]byte{s}})
	}
	id, err := cellpeer.New(all)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func answering(t *testing.T, cfg *tls.Config) string {
	t.Helper()
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") }))
	s.TLS = cfg
	s.EnableHTTP2 = true
	s.StartTLS()
	t.Cleanup(s.Close)
	return s.URL
}

func ask(t *testing.T, id *cellpeer.Identity, url string) error {
	t.Helper()
	client, err := id.Client(timeout)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	body, err := io.ReadAll(res.Body)
	if err != nil || string(body) != "hello" {
		t.Errorf("the answer: %q %v", body, err)
	}
	return res.Body.Close()
}

// Servers with the cell's key reach each other; anyone without it is refused on either side. A joined role server has no keyring and
// no database, so it has no such key.
func TestOnlyAHolderOfTheCellsKeyIsAnsweredOrBelieved(t *testing.T) {
	ours := identity(t, 1)
	url := answering(t, ours.ServerTLS())
	if err := ask(t, identity(t, 1), url); err != nil {
		t.Errorf("a server of the cell: %v", err)
	}
	// Another key: it neither believes the server, nor is it answered.
	if err := ask(t, identity(t, 9), url); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("a stranger: %v", err)
	}
	// A server that does not prove the cell's key is not believed.
	if err := ask(t, ours, answering(t, identity(t, 9).ServerTLS())); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("an impostor: %v", err)
	}
	// No certificate at all, even from one that trusts whatever it is shown.
	bare := answering(t, ours.ServerTLS())
	plain := httptest.NewTLSServer(http.NotFoundHandler())
	defer plain.Close()
	if res, err := plain.Client().Get(bare); err == nil {
		_ = res.Body.Close()
		t.Error("a caller with no certificate was answered")
	}
}

// While the servers change over to a new key, one that has both is answered by and believes one that still has the old one.
func TestTheKeyBeforeIsStillAccepted(t *testing.T) {
	for _, c := range []struct{ both, old *cellpeer.Identity }{
		{identity(t, 2, 1), identity(t, 1)}, {identity(t, 3, 2), identity(t, 2, 1)},
	} {
		both, old := c.both, c.old
		if err := ask(t, old, answering(t, both.ServerTLS())); err != nil {
			t.Errorf("the old server asking the new one: %v", err)
		}
		if err := ask(t, both, answering(t, old.ServerTLS())); err != nil {
			t.Errorf("the new server asking the old one: %v", err)
		}
	}
}

func TestAnIdentityNeedsASecret(t *testing.T) {
	if _, err := cellpeer.New(nil); err == nil {
		t.Error("an identity with no secret")
	}
}
