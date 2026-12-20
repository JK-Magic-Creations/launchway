package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
	"github.com/jk-magic-creations/launchway-kernel/station/mirror"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// mirrorFlags are the flags of `station run` that turn on the push of mirrors: which git program, and where its scratch space is.
type mirrorFlags struct {
	gitProgram, workDir string
	// allowHosts are the hosts, comma separated, whose addresses may be in a range that is not public: the operator names the in-house
	// Git hosts a mirror may be pushed to. It is empty by default.
	allowHosts string
	// caFile is the bundle of certificate authorities the Git of mirror pushes verifies HTTPS servers with.
	caFile string
}

// addMirrorFlags registers the flags of mirror pushes on fs.
func addMirrorFlags(fs *flag.FlagSet) *mirrorFlags {
	f := &mirrorFlags{}
	fs.StringVar(&f.gitProgram, "mirror-git", "", "the absolute path of the git program that pushes mirrors; with --mirror-work-dir it turns on the push of mirrors (git.mirror_push items)")
	fs.StringVar(&f.workDir, "mirror-work-dir", "", "the absolute directory mirror pushes keep their temporary repositories in; needs --mirror-git")
	fs.StringVar(&f.allowHosts, "mirror-allow-host", "", "hosts, separated by commas, that a mirror may be pushed to although they resolve to an address that is not public (an in-house Git host); empty allows none")
	return f
}

// fault says what is wrong with the flags of mirror pushes, or "" when nothing is.
func (f mirrorFlags) fault() string {
	switch {
	case f.gitProgram == "" && f.workDir == "":
		return ""
	case f.gitProgram == "" || !filepath.IsAbs(f.gitProgram):
		return "--mirror-git is the absolute path of the git program, and goes with --mirror-work-dir"
	case f.workDir == "" || !filepath.IsAbs(f.workDir):
		return "--mirror-work-dir is an absolute path, and goes with --mirror-git"
	}
	return ""
}

// registerMirror gives the agent the handler of the items of kind git.mirror_push, when the flags turn it on. It reads and writes only
// through the Station's store layer: a push that needs a credential the layer cannot give is a result with a code.
func registerMirror(a *agent.Agent, f mirrorFlags, layer *secrets.Layer, log *slog.Logger) error {
	if f.gitProgram == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	gc, err := git.New(ctx, git.Config{Runner: gitRunner{}, Program: f.gitProgram, Scratch: filepath.Join(f.workDir, "mirror"), Secrets: layer, CAFile: f.caFile})
	if err != nil {
		return fmt.Errorf("the git client of mirror pushes: %w", err)
	}
	// What a Station that was stopped in the middle of a copy left in its scratch directory goes before the first copy.
	if err = gc.SweepMirrorScratch(); err != nil {
		return fmt.Errorf("sweeping the scratch directory of mirror pushes: %w", err)
	}
	a.Register(mirror.Kind, &mirror.Handler{Git: gc, AllowHosts: splitHosts(f.allowHosts), Log: log})
	return nil
}

// splitHosts is the list of hosts of a comma separated flag, in lower case, with the empty ones left out.
func splitHosts(list string) []string {
	var out []string
	for _, h := range strings.Split(list, ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			out = append(out, h)
		}
	}
	return out
}
