package api_test

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

func TestShutdownLetsTheRequestInFlightFinishAndRefusesNewConnections(t *testing.T) {
	w := newWorld(t, options{})
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan error, 1)
	go func() { served <- w.srv.Serve(ln) }()
	client, err := httpclient.New(30*time.Second, httpclient.WithAllowedRange(httpclient.Range{Name: "loopback", Prefix: netip.MustParsePrefix("127.0.0.0/8")}))
	if err != nil {
		t.Fatal(err)
	}
	answered := make(chan int, 1)
	go func() { answered <- post(t, client, "http://"+ln.Addr().String()+thingsPath, `{"name":"hold"}`) }()
	<-w.things.started

	down := make(chan error, 1)
	go func() { down <- w.srv.Shutdown(t.Context()) }()
	select {
	case err = <-down:
		t.Fatalf("Shutdown returned while a request was in flight: %v", err)
	default:
	}
	close(w.things.release)
	if status := <-answered; status != 201 {
		t.Errorf("the request in flight was answered %d", status)
	}
	if err = <-down; err != nil {
		t.Errorf("Shutdown: %v", err)
	}
	if err = <-served; err != nil {
		t.Errorf("Serve: %v", err)
	}
	var dialer net.Dialer
	if conn, derr := dialer.DialContext(t.Context(), "tcp", ln.Addr().String()); derr == nil {
		t.Errorf("a new connection was accepted after the shutdown")
		if cerr := conn.Close(); cerr != nil {
			t.Log(cerr)
		}
	}
}

func post(t *testing.T, client *httpclient.Client, url, body string) int {
	req, err := http.NewRequestWithContext(t.Context(), "POST", url, strings.NewReader(body))
	if err != nil {
		t.Error(err)
		return 0
	}
	req.Header.Set("Authorization", "Bearer alice")
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(t.Context(), req)
	if err != nil {
		t.Error(err)
		return 0
	}
	if cerr := res.Body.Close(); cerr != nil {
		t.Error(cerr)
	}
	return res.StatusCode
}
