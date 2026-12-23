package cellpeer_test

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/cellpeer"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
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
	id, err := cellpeer.New(all, clock.NewFake(time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func answering(t *testing.T, cfg *tls.Config) string {
	t.Helper()
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := io.WriteString(w, "hello"); err != nil {
			t.Error(err)
		}
	}))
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
	var unproven *tls.CertificateVerificationError
	// Another key: it neither believes the server, nor is it answered.
	if err := ask(t, identity(t, 9), url); !errors.As(err, &unproven) {
		t.Errorf("a stranger: %v", err)
	}
	// A server that does not prove the cell's key is not believed.
	if err := ask(t, ours, answering(t, identity(t, 9).ServerTLS())); !errors.As(err, &unproven) {
		t.Errorf("an impostor: %v", err)
	}
	// No certificate at all, even from one that trusts whatever it is shown.
	bare := answering(t, ours.ServerTLS())
	plain := httptest.NewTLSServer(http.NotFoundHandler())
	defer plain.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, bare, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res, derr := plain.Client().Do(req); derr == nil {
		t.Error("a caller with no certificate was answered", res.Body.Close())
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
	if _, err := cellpeer.New(nil, clock.NewFake(time.Now())); err == nil {
		t.Error("an identity with no secret")
	}
}

// A certificate lives a month, and a server makes itself a new one when half of that has passed.
func TestACertificateIsShortLivedAndMadeAgain(t *testing.T) {
	clk := clock.NewFake(time.Now().Add(-20 * 24 * time.Hour))
	id, err := cellpeer.New([]crypt.Derived{{Version: 1, Secret: [32]byte{1}}}, clk)
	if err != nil {
		t.Fatal(err)
	}
	url := answering(t, id.ServerTLS())
	shown := func() *x509.Certificate {
		client, cerr := id.Client(timeout) // a client of its own, so each look is a new handshake
		if cerr != nil {
			t.Fatal(cerr)
		}
		req, cerr := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		if cerr != nil {
			t.Fatal(cerr)
		}
		res, cerr := client.Do(req)
		if cerr != nil {
			t.Fatal(cerr)
		}
		defer func() {
			if err := res.Body.Close(); err != nil {
				t.Error(err)
			}
		}()
		return res.TLS.PeerCertificates[0]
	}
	first := shown()
	if last := first.NotAfter.Sub(clk.Now()); last > 31*24*time.Hour {
		t.Errorf("the certificate lasts %s", last)
	}
	clk.Advance(20 * 24 * time.Hour)
	if again := shown(); again.SerialNumber.Cmp(first.SerialNumber) == 0 || !again.NotAfter.After(first.NotAfter) {
		t.Errorf("after twenty days the certificate is the same one, good until %s", again.NotAfter)
	}
}
