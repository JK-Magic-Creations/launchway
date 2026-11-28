package configstore

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
)

func wrap(sentinel error, f string, a ...any) error {
	return fmt.Errorf("%w: %s", sentinel, fmt.Sprintf(f, a...))
}

// isSame reports the error Set returns for a value that is already what is asked.
func isSame(err error) bool {
	return errors.Is(err, engine.ErrConflict) && strings.Contains(err.Error(), "is already that")
}

func groupByName(ls []store.ConfigLayer) map[string][]store.ConfigLayer {
	out := map[string][]store.ConfigLayer{}
	for _, l := range ls {
		out[l.Name] = append(out[l.Name], l)
	}
	return out
}
