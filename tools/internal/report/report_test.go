package report

import (
	"errors"
	"testing"
)

func TestTextIsTheTextOfTheError(t *testing.T) {
	if got := Text(errors.New("boom")); got != "boom" {
		t.Fatalf("got %q", got)
	}
}
