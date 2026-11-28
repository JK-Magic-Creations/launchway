package source

// Standard changes in Git (docs/guide/changes.md). A standard change is a pre-approved kind of change, written as a CEL
// condition over what a change is. They are files in a library of the server, pinned to a tag or a full commit id, so that
// widening what goes through without a Clearance is a reviewed commit and a new tag. Every server loads them on its own and
// stores what it loaded (engine.StoreChangeTemplates), from which every server judges.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway/internal/change"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/redact"
)

// changeTemplateSource names the stored set the Git source writes.
const changeTemplateSource = "git"

// TemplateLoad is the outcome of loading the standard changes once.
type TemplateLoad struct {
	Commit    string
	Templates []change.Template
	// Refused says why the content at the pinned version cannot be used (a branch, a missing version, a malformed file):
	// the standard changes are then none, which is the stricter way. Unreachable says the library could not be read at all.
	Refused     error
	Unreachable error
}

type templateFile struct {
	Templates []change.Template `yaml:"templates"`
}

// LoadChangeTemplates loads the standard changes of the source.
func (m *Manager) LoadChangeTemplates(ctx context.Context, src change.TemplateSource) TemplateLoad {
	lib := m.c().libraries[src.Library]
	if lib == nil {
		return TemplateLoad{Refused: fmt.Errorf("library %q is not one of the server's libraries (%s)", src.Library, m.c().libraryNames())}
	}
	sha, kind, err := lib.resolveVersion(ctx, src.Version, 0)
	switch {
	case errors.Is(err, engine.ErrNotFound):
		return TemplateLoad{Refused: fmt.Errorf("the library %s has no tag or commit %q", src.Library, src.Version)}
	case err != nil:
		return TemplateLoad{Unreachable: errors.New(redact.URLs(err.Error()))}
	case kind != "commit":
		return TemplateLoad{Commit: sha, Refused: fmt.Errorf("%s is a %s of %s; pin standard changes to a full commit id: a %s can be moved, and a standard change goes without a Clearance", src.Version, kind, src.Library, kind)}
	}
	out := TemplateLoad{Commit: sha}
	dir := src.Path
	if dir == "" {
		dir = change.DefaultTemplatePath
	}
	files, err := lib.yamlFiles(ctx, sha, dir, "standard change")
	if err != nil {
		out.Refused = err
		return out
	}
	seen := map[string]string{}
	for _, f := range files {
		var tf templateFile
		dec := yaml.NewDecoder(bytes.NewReader(f.data))
		dec.KnownFields(true)
		if err := dec.Decode(&tf); err != nil {
			out.Refused = fmt.Errorf("%s: %s", f.name, strings.TrimPrefix(err.Error(), "yaml: "))
			return out
		}
		for _, t := range tf.Templates {
			if err := t.Check(); err != nil {
				out.Refused = fmt.Errorf("%s: %v", f.name, err)
				return out
			}
			if other, dup := seen[t.Name]; dup {
				out.Refused = fmt.Errorf("%s: the standard change %q is also in %s", f.name, t.Name, other)
				return out
			}
			seen[t.Name] = f.name
			out.Templates = append(out.Templates, t)
		}
	}
	return out
}

// RefreshChangeTemplates loads the standard changes the Organization's change policy points at and stores them. With no
// source named, nothing is stored; a source that is refused leaves no standard change, so that nothing is widened by a file
// that cannot be read; an unreachable one keeps what was loaded before.
func (m *Manager) RefreshChangeTemplates(ctx context.Context) error {
	pol, _, _, err := m.eng.ChangePolicy()
	if err != nil {
		return err
	}
	if pol.Templates == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	l := m.LoadChangeTemplates(ctx, *pol.Templates)
	switch {
	case l.Unreachable != nil:
		m.log.Warn("could not reach the library of standard changes; what was loaded before is used", "library", pol.Templates.Library, "err", l.Unreachable)
		return nil
	case l.Refused != nil:
		m.log.Warn("the standard changes were refused, so there are none", "library", pol.Templates.Library, "err", l.Refused)
		return m.eng.StoreChangeTemplates(changeTemplateSource, pol.Templates.Version, nil)
	}
	return m.eng.StoreChangeTemplates(changeTemplateSource, l.Commit, l.Templates)
}

// WatchChangeTemplates keeps the standard changes loaded, once a minute, until ctx ends.
func (m *Manager) WatchChangeTemplates(ctx context.Context) {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			if err := m.RefreshChangeTemplates(ctx); err != nil && ctx.Err() == nil {
				m.log.Error("storing the standard changes", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}
