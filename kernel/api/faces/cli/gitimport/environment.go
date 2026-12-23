package gitimport

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces/cli"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

// This file is where the command reaches the person's machine: the one that reads their environment and starts their Git. What is
// passed to Git is the closed list below and nothing else, none of it is sent or printed by the command, and the session's token goes
// to Git in its environment and never in an argument or an address.

// inherited is a name of the person's environment that is passed to their Git, and why.
type inherited struct{ name, why string }

func inheritedNames() []inherited {
	return []inherited{
		{"HOME", "Git's configuration, the credential helper it names and the SSH keys are there"},
		{"PATH", "Git finds ssh and the credential helper on it"},
		{"USER", "ssh signs in as this user when the address names none"},
		{"XDG_CONFIG_HOME", "Git's configuration, where it is not in HOME"},
		{"SSH_AUTH_SOCK", "the agent that holds the SSH key"},
		{"GIT_SSH_COMMAND", "the SSH command the person set, such as one that names a key"},
		{"HTTPS_PROXY", "the way to the source and the server from a network with a proxy"},
		{"HTTP_PROXY", "the same, for an http source"},
		{"NO_PROXY", "the addresses the proxy is not for"},
		{"https_proxy", "the same proxy, as curl spells it"},
		{"http_proxy", "the same proxy, as curl spells it"},
		{"no_proxy", "the same list, as curl spells it"},
		{"DBUS_SESSION_BUS_ADDRESS", "a credential helper that keeps secrets in the desktop's keyring asks for them there"},
		{"XDG_RUNTIME_DIR", "the same helpers, and the sockets of the person's session"},
	}
}

// personal is the environment of a run of the person's Git: it never asks on the terminal, which it has not, and takes no transport but
// the ones that move a repository.
func personal(env func(string) (string, bool)) []string {
	out := []string{"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https:http:ssh:git:file"}
	for _, n := range inheritedNames() {
		if v, ok := env(n.name); ok {
			out = append(out, n.name+"="+v)
		}
	}
	return out
}

// withoutSecrets is what Git said without the session's token and without a proxy's address, which may carry its password.
func withoutSecrets(said, token string, env []string) string {
	if token != "" {
		said = strings.ReplaceAll(said, token, "***")
	}
	for _, entry := range env {
		name, value, _ := strings.Cut(entry, "=")
		if strings.HasSuffix(strings.ToLower(name), "_proxy") && strings.Contains(value, "@") {
			said = strings.ReplaceAll(said, value, "***")
		}
	}
	return said
}

// errLinuxOnly is the answer on a system where Git and what it starts cannot be ended together.
var errLinuxOnly = errors.New("launchway git import runs on Linux only for now")

// ownGit runs the person's Git through kernel/proc, which finds it on the search path. A clone of a large repository outlives the
// limits of a request, so it is run as a long command, here in the command line's own program. It and everything it started are
// ended when the context is, as on an interrupt. It has no terminal: an ssh that would ask on one fails at once.
type ownGit struct{}

func (ownGit) Run(ctx context.Context, c Command) error {
	res, err := proc.RunLong(ctx, proc.Command{Program: "git", Args: c.Args, Env: c.Env, Timeout: c.Timeout, NewSession: true})
	if errors.Is(err, proc.ErrNoGroup) {
		return errLinuxOnly
	}
	_, oerr := c.Stdout.Write(res.Stdout)
	_, serr := c.Stderr.Write(res.Stderr)
	return errors.Join(err, oerr, serr)
}

// Own is Local with the Git and the environment of the machine the command line runs on.
func Own() cli.Local { return Local(ownGit{}, os.LookupEnv) }
