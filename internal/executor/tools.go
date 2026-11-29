package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Tools are programs of Launchway's own that a Station puts into the
// containers of the steps it runs (the Station setting tools). A Station with
// none changes nothing: no file is read, no byte is sent.
//
// A tool is placed at ToolsMount/<name> with mode 0555 and the step gets
// LAUNCHWAY_TOOLS=ToolsMount. The Station reads the file from ToolsSource
// (the directory the Launchway image keeps them in) when it starts, to check
// it, and again for each step that is given it.
const (
	// ToolsMount is where, inside a step's container, the tools are.
	ToolsMount = "/launchway/bin"
	// ToolsSource is where the Launchway image keeps the tools.
	ToolsSource = "/usr/libexec/launchway"
	// toolMode is the mode of a placed tool: read and run, never written.
	toolMode = 0o555
	// maxToolSize bounds what a Station reads and sends for one tool.
	maxToolSize = 64 << 20
)

// KnownTools are the names a Station may list in tools.
var KnownTools = []string{"launchway-db"}

// CheckToolNames says whether every name is a tool this version has, and none
// is listed twice.
func CheckToolNames(names []string) error {
	seen := map[string]bool{}
	for _, n := range names {
		if !slices.Contains(KnownTools, n) {
			return fmt.Errorf("tools: %q is not a tool this version has (it has: %s)", n, strings.Join(KnownTools, ", "))
		}
		if seen[n] {
			return fmt.Errorf("tools: %q is listed twice", n)
		}
		seen[n] = true
	}
	return nil
}

// Tools is the set of tools one Station places. The zero value and nil place
// nothing.
type Tools struct {
	names []string
	dir   string
}

// NewTools returns the tools of a Station, or nil when it has none. dir is
// where the files are (ToolsSource when empty).
func NewTools(names []string, dir string) (*Tools, error) {
	if len(names) == 0 {
		return nil, nil
	}
	if err := CheckToolNames(names); err != nil {
		return nil, err
	}
	if dir == "" {
		dir = ToolsSource
	}
	return &Tools{names: slices.Clone(names), dir: dir}, nil
}

// Names are the tools, in the order they were listed.
func (t *Tools) Names() []string {
	if t == nil {
		return nil
	}
	return slices.Clone(t.names)
}

// envValue is the value of LAUNCHWAY_TOOLS.
func (t *Tools) envValue() string { return ToolsMount }

// set puts LAUNCHWAY_TOOLS into env after whatever env had: the step cannot
// choose it. It returns a new map.
func (t *Tools) set(env map[string]string) map[string]string {
	out := make(map[string]string, len(env)+1)
	for k, v := range env {
		out[k] = v
	}
	out["LAUNCHWAY_TOOLS"] = t.envValue()
	return out
}

// read returns the file of a tool. It must be a regular file, not empty and
// not larger than maxToolSize.
func (t *Tools) read(name string) ([]byte, error) {
	p := filepath.Join(t.dir, name)
	st, err := os.Stat(p)
	if err != nil {
		return nil, fmt.Errorf("the tool %s is not at %s: %v", name, p, err)
	}
	if !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > maxToolSize {
		return nil, fmt.Errorf("the tool %s at %s is not a regular file of up to %d MiB", name, p, maxToolSize>>20)
	}
	return os.ReadFile(p)
}

// files reads every tool, by name.
func (t *Tools) files() (map[string][]byte, error) {
	out := make(map[string][]byte, len(t.names))
	for _, n := range t.names {
		b, err := t.read(n)
		if err != nil {
			return nil, err
		}
		out[n] = b
	}
	return out, nil
}

// Check is what the Station does when it starts: every tool must be there and
// must answer its own self-check, so that a Station that cannot place a tool
// does not take work.
func (t *Tools) Check(ctx context.Context) error {
	if t == nil {
		return nil
	}
	for _, n := range t.names {
		if _, err := t.read(n); err != nil {
			return err
		}
		p := filepath.Join(t.dir, n)
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		cmd := exec.CommandContext(cctx, p, "self-check")
		cmd.Env = []string{"PATH=" + os.Getenv("PATH")} // nothing of the Station's environment
		var out strings.Builder
		cmd.Stdout, cmd.Stderr = limitWriter{&out, 4096}, limitWriter{&out, 4096}
		err := cmd.Run()
		cancel()
		if err != nil {
			return fmt.Errorf("the tool %s failed its self-check: %v: %s", n, err, strings.TrimSpace(out.String()))
		}
	}
	return nil
}

// limitWriter keeps at most n bytes.
type limitWriter struct {
	b *strings.Builder
	n int
}

func (w limitWriter) Write(p []byte) (int, error) {
	if room := w.n - w.b.Len(); room > 0 {
		if len(p) > room {
			w.b.Write(p[:room])
		} else {
			w.b.Write(p)
		}
	}
	return len(p), nil
}

var _ io.Writer = limitWriter{}

// placeInDir writes the tools into dir (a host directory that a Podman or
// Docker step gets at ToolsMount) with mode 0555, replacing what is there.
func (t *Tools) placeInDir(dir string) error {
	files, err := t.files()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for n, b := range files {
		p := filepath.Join(dir, n)
		_ = os.Remove(p)
		if err := os.WriteFile(p, b, 0o700); err != nil {
			return err
		}
		if err := os.Chmod(p, toolMode); err != nil {
			return err
		}
	}
	return nil
}

var errHostTools = errors.New("the host executor cannot place tools (the Station setting tools): it runs steps as processes of the Station, with no container to put them in; use the podman, docker or kubernetes executor")
