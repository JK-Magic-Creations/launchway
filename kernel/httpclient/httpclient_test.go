package httpclient_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// expect is a server that checks the request it gets and answers "ok".
func expect(t *testing.T, method, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, err := io.ReadAll(r.Body)
		if err != nil || r.Method != method || string(got) != body {
			t.Errorf("server got %s %q (%v), want %s %q", r.Method, got, err, method, body)
		}
		if _, err := io.WriteString(w, "ok"); err != nil {
			t.Errorf("write: %v", err)
		}
	})
}

func TestGetAndPost(t *testing.T) {
	c, err := httpclient.New(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	get := httptest.NewServer(expect(t, http.MethodGet, ""))
	defer get.Close()
	resp, err := c.Get(t.Context(), get.URL)
	if err != nil {
		t.Fatal(err)
	}
	if got, readErr := io.ReadAll(resp.Body); readErr != nil || string(got) != "ok" {
		t.Fatalf("got %q, %v", got, readErr)
	}
	if closeErr := resp.Body.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	post := httptest.NewServer(expect(t, http.MethodPost, "hi"))
	defer post.Close()
	resp, err = c.Post(t.Context(), post.URL, "text/plain", strings.NewReader("hi"))
	if err != nil {
		t.Fatal(err)
	}
	if closeErr := resp.Body.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
}

func TestNewRefusesNoTimeout(t *testing.T) {
	if _, err := httpclient.New(0); !errors.Is(err, httpclient.ErrNoTimeout) {
		t.Fatalf("got %v", err)
	}
}

func TestASlowServerIsCutOff(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	c, err := httpclient.New(50 * time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Get(t.Context(), srv.URL)
	if err == nil {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Error(closeErr)
		}
		t.Fatal("a server that never answers was waited for")
	}
}

func TestBadURLsAreRefused(t *testing.T) {
	c, err := httpclient.New(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Get(t.Context(), "://bad")
	if err == nil {
		t.Error("a bad get url was accepted")
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}
	resp, err = c.Post(t.Context(), "://bad", "x", nil)
	if err == nil {
		t.Error("a bad post url was accepted")
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}
}

func TestSurfaceIsPinned(t *testing.T) {
	testlib.PinSurface(t, ".", []string{"Client", "Client.Do", "Client.Get", "Client.Post", "ErrNoTimeout", "New"})
}
