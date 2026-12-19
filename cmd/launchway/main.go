// Command launchway is the command line of a Launchway server. Every operation a token can reach is a command, made at run time from the
// contract the server serves; "launchway auth login" signs in, and "launchway <area> <command> --help" shows what a command takes.
// The program is in kernel/api/faces/cli; this file only tells it where the user's folders are and what its streams are.
package main

import (
	"context"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// A user with no home has no folder to keep a token in: the program then says so when a command needs one.
	configDir, err := os.UserConfigDir()
	if err != nil {
		configDir = ""
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		cacheDir = ""
	}
	version := "dev"
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		version = info.Main.Version
	}
	terminal := false
	if st, err := os.Stdout.Stat(); err == nil {
		terminal = st.Mode()&os.ModeCharDevice != 0
	}
	code := cli.Run(ctx, cli.Env{
		Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr,
		ConfigDir: configDir, CacheDir: cacheDir, Terminal: terminal, Version: version,
	}, os.Args[1:])
	stop()
	os.Exit(code)
}
