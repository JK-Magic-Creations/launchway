package load

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// LocalServer is a Launchway server the harness started on this machine, on
// a data directory of its own and a project made from a repository of its
// own. Close stops it.
type LocalServer struct {
	URL        string
	MetricsURL string
	PID        int
	Database   string // "sqlite" or "postgres"
	Project    string
	Dir        string

	cmd *exec.Cmd
}

// SpawnOptions say how to start a local server.
type SpawnOptions struct {
	Binary   string // the launchway executable
	Dir      string // a directory for the data and the repository; the caller removes it
	Pipeline string // the pipeline file of the project
	Postgres string // a postgres:// address for the database; empty uses SQLite in Dir
}

// freePort asks the operating system for a free port on the loopback address.
func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

// Spawn makes the project's repository and the configuration, starts the
// server, and returns when it is ready.
func Spawn(ctx context.Context, o SpawnOptions) (*LocalServer, error) {
	repo := filepath.Join(o.Dir, "repo")
	if err := makeRepo(ctx, repo, o.Pipeline); err != nil {
		return nil, err
	}
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	mport, err := freePort()
	if err != nil {
		return nil, err
	}
	db := "sqlite"
	database := ""
	if o.Postgres != "" {
		db, database = "postgres", "database: "+yamlQuote(o.Postgres)+"\n"
	}
	cfg := fmt.Sprintf(`listen: 127.0.0.1:%d
data: %s
%segress:
  allow_local: true
observability:
  metrics:
    listen: 127.0.0.1:%d
projects:
  - name: load
    repo: %s
    branch: main
    poll: 1h
runner:
  enabled: false
`, port, yamlQuote(filepath.Join(o.Dir, "data")), database, mport, yamlQuote(repo))
	cfgPath := filepath.Join(o.Dir, "launchway.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		return nil, err
	}
	logFile, err := os.Create(filepath.Join(o.Dir, "server.log"))
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(o.Binary, "server", "--config", cfgPath) //nolint:gosec // the harness starts the server binary it was given
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	ls := &LocalServer{URL: fmt.Sprintf("http://127.0.0.1:%d", port), MetricsURL: fmt.Sprintf("http://127.0.0.1:%d/metrics", mport),
		PID: cmd.Process.Pid, Database: db, Project: "load", Dir: o.Dir, cmd: cmd}
	api := &API{Server: ls.URL, HTTP: Client(1)}
	deadline := time.Now().Add(90 * time.Second)
	for !api.Healthy(ctx) {
		if time.Now().After(deadline) || ctx.Err() != nil {
			ls.Close()
			return nil, fmt.Errorf("the server did not become ready; see %s", filepath.Join(o.Dir, "server.log"))
		}
		time.Sleep(200 * time.Millisecond)
	}
	return ls, nil
}

// Close stops the server.
func (l *LocalServer) Close() {
	if l.cmd == nil || l.cmd.Process == nil {
		return
	}
	_ = l.cmd.Process.Signal(os.Interrupt)
	done := make(chan struct{})
	go func() { _ = l.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		_ = l.cmd.Process.Kill()
		<-done
	}
}

func yamlQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// makeRepo makes a Git repository with the pipeline file on its branch main.
func makeRepo(ctx context.Context, dir, pipeline string) error {
	if err := os.MkdirAll(filepath.Join(dir, ".launchway"), 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, ".launchway", "pipeline.yaml"), []byte(pipeline), 0o600); err != nil {
		return err
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"},
		{"-c", "user.name=load", "-c", "user.email=load@example.invalid", "commit", "-q", "-m", "load test pipeline"}} {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %v: %s", args[0], err, out)
		}
	}
	return nil
}
