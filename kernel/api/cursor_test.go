package api_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

func TestTheCursorCodecRefusesWeakKeysAndRotatesKeys(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if _, err := api.NewCursorCodec(clk); err == nil {
		t.Error("a codec with no key")
	}
	if _, err := api.NewCursorCodec(clk, []byte("short")); err == nil {
		t.Error("a codec with a short key")
	}
	oldKey, newKey := bytes.Repeat([]byte("o"), 32), bytes.Repeat([]byte("n"), 32)
	scope := api.CursorScope{Operation: "x", Organization: "o", Sort: "s", Filter: "f"}
	before, err := api.NewCursorCodec(clk, oldKey)
	if err != nil {
		t.Fatal(err)
	}
	after, err := api.NewCursorCodec(clk, newKey, oldKey)
	if err != nil {
		t.Fatal(err)
	}
	token, err := before.Encode(scope, []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	pos, err := after.Decode(scope, token)
	if err != nil || len(pos) != 2 || pos[1] != "b" {
		t.Errorf("a cursor made with the old key after the rotation: %v %v", pos, err)
	}
	only, err := api.NewCursorCodec(clk, newKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = only.Decode(scope, token); !errors.Is(err, api.ErrCursor) {
		t.Errorf("a cursor made with a key that was retired: %v", err)
	}
	other := scope
	other.Filter = "g"
	if _, err = before.Decode(other, token); !errors.Is(err, api.ErrCursor) {
		t.Errorf("a cursor under another filter: %v", err)
	}
}
