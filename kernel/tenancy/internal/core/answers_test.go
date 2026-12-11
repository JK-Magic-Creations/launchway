package core

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

func TestAnIdleTransactionIsRecognisedWhateverWrapsIt(t *testing.T) {
	if !IsIdleInTransaction(fmt.Errorf("handler: %w", data.ErrIdleInTransaction)) {
		t.Error("a wrapped idle-in-transaction error was not recognised")
	}
	if IsIdleInTransaction(errors.New("another")) || IsIdleInTransaction(nil) {
		t.Error("an error that is not one was recognised")
	}
}
