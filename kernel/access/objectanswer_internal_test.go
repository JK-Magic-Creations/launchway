package access

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
)

// Why an object takes no more is told by the code of the problem: a Station says it to its operator and to the Flight.
func TestARefusedPartSaysWhyByItsCode(t *testing.T) {
	for want, errs := range map[string][]error{
		"storage_full":          {blob.ErrQuotaExceeded},
		"object_too_large":      {stations.ErrTooBig, fmt.Errorf("%w: %w", blob.ErrInvalid, blob.ErrTooLarge)},
		"object_too_many_parts": {fmt.Errorf("%w: %w", blob.ErrInvalid, blob.ErrTooManyParts)},
		"digest_mismatch":       {blob.ErrIntegrity},
		"unprocessable":         {blob.ErrInvalid, blob.ErrIncomplete, stations.ErrNoObject},
		"conflict":              {blob.ErrFenced, &blob.OffsetError{Received: 3}},
	} {
		for _, err := range errs {
			var got *api.Error
			if !errors.As(objectAnswer(fmt.Errorf("a part: %w", err)), &got) || got.Code() != want {
				t.Errorf("%v is answered with %v, want %s", err, got, want)
			}
		}
	}
}
