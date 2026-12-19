package gitssh

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// The two services a session may run.
const (
	UploadPack  = "git-upload-pack"
	ReceivePack = "git-receive-pack"
)

// Command is what an exec request asked for: one service, and the repository as the Organization and the name it is written with.
type Command struct {
	Service      string
	Organization string
	Repository   string
	// Protocol is the value of GIT_PROTOCOL the client sent before the command, as it was sent and checked for its shape, or empty.
	Protocol string
}

// ErrCommand is wrapped by the refusal of an exec request that is not one of the two Git commands in their exact form. The text of
// the error is what the person is shown.
var ErrCommand = errors.New("gitssh: the command is not accepted")

// pathText is what a repository path may be made of before the Organization and the repository are told apart; the door that decides
// the access holds each of them to its own rule.
var pathText = regexp.MustCompile(`^/?[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

// ParseCommand reads an exec request: one of the two services, one space and the path of the repository, as "owner/name.git" or
// "/owner/name.git", between single quotes as Git writes it (a path of double quotes or none is read as well, as other clients write
// it). Nothing else follows, and the path holds no character a shell would read.
func ParseCommand(line string) (Command, error) {
	service, rest, ok := strings.Cut(line, " ")
	if !ok || (service != UploadPack && service != ReceivePack) {
		return Command{}, refused("%q is not available: this server runs only %s and %s, and gives no shell", shown(service), UploadPack, ReceivePack)
	}
	path := rest
	if n := len(path); n >= 2 && (path[0] == '\'' && path[n-1] == '\'' || path[0] == '"' && path[n-1] == '"') {
		path = path[1 : n-1]
	}
	if !pathText.MatchString(path) {
		return Command{}, refused("the repository path must be owner/name, for example acme/shop.git")
	}
	org, name, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	name = strings.TrimSuffix(name, ".git")
	if name == "" || name == "." || name == ".." || org == "." || org == ".." {
		return Command{}, refused("the repository path must be owner/name, for example acme/shop.git")
	}
	return Command{Service: service, Organization: org, Repository: name}, nil
}

// CommandError is a refusal of an exec request; it satisfies errors.Is(err, ErrCommand), and its Reason is what the person is shown.
type CommandError struct{ Reason string }

// Error describes the refusal.
func (e *CommandError) Error() string { return ErrCommand.Error() + ": " + e.Reason }

// Is makes a CommandError an ErrCommand.
func (*CommandError) Is(target error) bool { return target == ErrCommand }

func refused(format string, a ...any) error {
	return &CommandError{Reason: fmt.Sprintf(format, a...)}
}

// shown is a word of a command cut to a length that is read in one line.
func shown(s string) string {
	if len(s) > 40 {
		return s[:40] + "..."
	}
	return strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return '?'
		}
		return r
	}, s)
}

// protocolText is the shape of a GIT_PROTOCOL value: the entries of the protocol, key=value, colon separated.
var protocolText = regexp.MustCompile(`^[0-9a-zA-Z]+=[0-9a-zA-Z]+(:[0-9a-zA-Z]+=[0-9a-zA-Z]+)*$`)

// maxProtocol is the longest GIT_PROTOCOL value taken.
const maxProtocol = 64
