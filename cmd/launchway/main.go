// Command launchway is the command line of a Launchway server. Every operation a token can reach is a command, made at run time from the
// contract the server serves; "launchway auth login" signs in, and "launchway <area> <command> --help" shows what a command takes.
// The program is in kernel/api/faces/cli; this file only tells it where the user's folders are and what its streams are.
package main

import (
	"context"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces/cli"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces/cli/gitimport"
)

func main() {
	os.Exit(entry(os.Args[1:]))
}

// entry runs the command line on this machine until it ends or the user interrupts it, and returns the exit code.
func entry(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return systemHost().run(ctx, args)
}

// host is what the program learns from the machine it runs on, kept apart so the program can be run in a test with other folders and
// streams.
type host struct {
	stdin  io.Reader
	stdout interface {
		io.Writer
		Stat() (fs.FileInfo, error)
	}
	stderr              io.Writer
	configDir, cacheDir func() (string, error)
	build               func() (*debug.BuildInfo, bool)
}

func systemHost() host {
	return host{stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr, configDir: os.UserConfigDir, cacheDir: os.UserCacheDir, build: debug.ReadBuildInfo}
}

// run runs the command line args and returns the exit code.
func (h host) run(ctx context.Context, args []string) int {
	return cli.Run(ctx, cli.Env{
		Stdin: h.stdin, Stdout: h.stdout, Stderr: h.stderr,
		ConfigDir: folder(h.configDir), CacheDir: folder(h.cacheDir), Terminal: onTerminal(h.stdout.Stat), StdinTerminal: isTerminal(h.stdin), StderrTerminal: isTerminal(h.stderr),
		Version: versionOf(h.build),
		Local:   []cli.Local{gitimport.Local(gitRunner{}, lookupEnv)},
	}, args)
}

// folder is the user's folder, or none: a user with no home has no folder to keep a token in, and the program then says so when a
// command needs one.
func folder(find func() (string, error)) string {
	dir, err := find()
	if err != nil {
		return ""
	}
	return dir
}

// versionOf is the version the build says it is, or dev for a build of a working copy.
func versionOf(build func() (*debug.BuildInfo, bool)) string {
	if info, ok := build(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// onTerminal says the output is a character device, which is what a terminal is.
func onTerminal(stat func() (fs.FileInfo, error)) bool {
	st, err := stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// isTerminal says whether a stream is a terminal: a file that is a character device. A stream with no file behind it, as in a test, is not.
func isTerminal(stream any) bool {
	f, ok := stream.(interface{ Stat() (fs.FileInfo, error) })
	return ok && onTerminal(f.Stat)
}
