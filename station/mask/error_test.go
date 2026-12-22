package mask

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestAHiddenErrorIsLoggedWithoutItsValuesAndKeepsItsChain(t *testing.T) {
	const value = "s3cret-value-of-a-step"
	m, err := New(value)
	if err != nil {
		t.Fatal(err)
	}
	cause := errors.New("refused for " + value)
	said := m.Hide(cause)
	var log bytes.Buffer
	slog.New(slog.NewTextHandler(&log, nil)).Error("failed", "error", said)
	if !strings.Contains(log.String(), "refused for") || strings.Contains(log.String(), value) || !errors.Is(said, cause) {
		t.Errorf("the log says %q", log.String())
	}
}
