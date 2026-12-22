package main

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

// Any answer of a metadata service counts, a refusal of the request included; nobody listening does not.
func TestAnyAnswerCountsAsAMetadataService(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer server.Close()
	client, err := metadataClient([]netip.Addr{netip.MustParseAddr("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	if found := answersAt(t.Context(), client, server.URL); !found.answers {
		t.Errorf("a 401 does not count: %s %v", found.why, found.cause)
	}
	server.Close()
	if found := answersAt(t.Context(), client, server.URL); found.answers {
		t.Errorf("nobody listening counts: %s %v", found.why, found.cause)
	}
}

func TestTheFlagForcesTheBlockEitherWay(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	if program, err := guardProgram(t.Context(), "on", false, log); err != nil || program == "" {
		t.Errorf("on: %q, %v", program, err)
	}
	if program, err := guardProgram(t.Context(), "off", true, log); err != nil || program != "" {
		t.Errorf("off: %q, %v", program, err)
	}
}
