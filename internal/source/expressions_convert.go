package source

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/expression"
	"github.com/jk-magic-creations/launchway/internal/expression/legacy"
)

// ConvertSavedExpressions converts, once, the event sources and run triggers that were saved with expressions in the
// old syntax (see internal/expression/legacy): the filter becomes CEL, the mapping and the dedupe key become expr.
// The old text is kept with the definition (schema 71). A definition is converted all together or not at all, and
// the result must pass the same check as a new one; a definition that cannot be converted keeps its old text, says so
// when it is used, and is named in the log. It returns how many were converted and how many were not.
func ConvertSavedExpressions(eng *engine.Engine, log *slog.Logger) (converted, refused int, err error) {
	rows, err := eng.LegacyExpressions()
	if err != nil {
		return 0, 0, err
	}
	for _, old := range rows {
		now, cerr := convertSaved(old)
		if cerr != nil {
			refused++
			if _, seen := warned.LoadOrStore(old.ID+"\x00"+old.Filter+"\x00"+old.DedupeKey+"\x00"+old.RawMapping, true); seen {
				continue // said once for this text; the conversion runs every few minutes
			}
			log.Warn("a saved definition keeps expressions in the retired syntax; edit it (docs/reference/expressions.md)",
				"kind", old.Kind, "project", old.Project, "name", old.Name, "reason", cerr.Error())
			continue
		}
		ok, serr := eng.SetConvertedExpressions(old, now)
		if serr != nil {
			return converted, refused, serr
		}
		if ok {
			converted++
			log.Info("converted the expressions of a saved definition to CEL and expr; the old text is kept",
				"kind", old.Kind, "project", old.Project, "name", old.Name)
		}
	}
	return converted, refused, nil
}

// warned remembers the definitions that the log has named, so that the periodic conversion does not repeat itself.
var warned sync.Map

// convertSaved converts the expressions of one definition.
func convertSaved(old engine.SavedExpressions) (engine.SavedExpressions, error) {
	if old.Problem != "" {
		return engine.SavedExpressions{}, errors.New(old.Problem)
	}
	now := engine.SavedExpressions{Kind: old.Kind, ID: old.ID, Project: old.Project, Name: old.Name, Mapping: map[string]string{}}
	env := expression.EventEnv
	if old.Kind == engine.SavedRunTrigger {
		env = expression.ResultEnv
	}
	one := func(what, text string, to legacy.Target, kind expression.FieldKind) (string, error) {
		if strings.TrimSpace(text) == "" {
			return "", nil
		}
		out, err := legacy.Convert(text, to)
		if err != nil {
			return "", fmt.Errorf("%s: %w", what, err)
		}
		if err := expression.Check(env, kind, what, out); err != nil {
			return "", fmt.Errorf("%s was converted to %q, which is not accepted: %w", what, out, err)
		}
		return out, nil
	}
	var err error
	if now.Filter, err = one("the filter", old.Filter, legacy.ToCELText, expression.Decides); err != nil {
		return now, err
	}
	if now.DedupeKey, err = one("the dedupe key", old.DedupeKey, legacy.ToExprText, expression.Produces); err != nil {
		return now, err
	}
	names := make([]string, 0, len(old.Mapping))
	for k := range old.Mapping {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		if now.Mapping[k], err = one("the mapping of input "+k, old.Mapping[k], legacy.ToExprText, expression.Produces); err != nil {
			return now, err
		}
	}
	return now, nil
}

// convertEvery is how often the conversion runs after the start: a server of an older version that is still running
// during a rolling update may save a definition in the old syntax, and a newer server converts it within this time.
const convertEvery = 3 * time.Minute

// convertLoop converts saved expressions now and then until ctx ends. The conversion is guarded by a comparison of
// the text it read, so any number of servers may run it.
func (m *Manager) convertLoop(ctx context.Context) {
	t := time.NewTicker(convertEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, _, err := ConvertSavedExpressions(m.eng, m.log); err != nil {
				m.log.Warn("converting saved expressions", "error", err.Error())
			}
		}
	}
}
