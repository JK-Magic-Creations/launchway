package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

// Env is what a program hands the command line: its streams, where it keeps its files and what it knows of its surroundings. Nothing is
// read from the environment here; the program's main reads what it needs and passes it in.
type Env struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	// ConfigDir is the user's configuration folder, which holds launchway/credentials.json; CacheDir is the user's cache folder, which holds
	// the saved contracts. Either may be empty, and then what needs it says so.
	ConfigDir, CacheDir string
	// Terminal says standard output is a terminal, so a table is the default output.
	Terminal bool
	// StdinTerminal and StderrTerminal say standard input and standard error are terminals. A person is asked to confirm a destructive
	// command only when both are: an answer that comes from a pipe is not a person's, and a question nobody can see is not asked.
	StdinTerminal, StderrTerminal bool
	// Version is the build's version, for the User-Agent and "launchway version".
	Version string
	// Local are the commands that work on the person's machine as well as on the server.
	Local []Local
}

// globals are the flags every command takes.
type globals struct {
	server, org, profile, tokenFile string
	output, outputShort, columns    string
	body                            string
	// in is the file a command that takes one sends, and out where a command that gives one writes it.
	in, out                string
	debug, allowHTTP, help bool
	// idempotencyKey and ifMatch are the two headers a caller controls; fetchETag reads the ETag first; yes answers the question a
	// destructive or decision command asks; all follows the cursors of a list, up to maxPages.
	idempotencyKey, ifMatch string
	fetchETag, yes, all     bool
	maxPages                int
	// noWait ends a command that would wait for what it made with the answer it was given.
	noWait bool
}

// valued are the global flags that take a value, which the first look at a command line must skip over to find the words.
func valued() []string {
	return []string{"server", "org", "profile", "token-file", "output", "o", "columns", "body", "idempotency-key", "if-match", "max-pages", "in", "out"}
}

// runner is one run of the program.
type runner struct {
	env Env
	log *slog.Logger
}

// Run runs the command line args (without the program's name) and returns the exit code.
func Run(ctx context.Context, env Env, args []string) int {
	r := &runner{env: env, log: reporter(env.Stderr)}
	if env.Version == "" {
		r.env.Version = "dev"
	}
	// A credential is never an argument: it would be in the process list and in the shell's history.
	for _, a := range args {
		if scrubbed(a) != a {
			r.log.Error("an argument has the shape of a credential, so it was refused before anything ran: give a token on standard input with auth login --token-stdin, or in a file with --token-file")
			return exitUsage
		}
	}
	// Its flags take values the table of global flags does not know, so it is given the line as it stands.
	if len(args) > 0 && args[0] == "delegate" {
		return r.delegate(args[1:])
	}
	words, rest := firstWords(args, 2)
	switch {
	case len(words) == 0 || words[0] == "help" || words[0] == "--help" || words[0] == "-h":
		return r.top(ctx)
	case words[0] == "version":
		return r.say("launchway " + r.env.Version + "\n")
	case words[0] == "auth":
		return r.auth(ctx, words[1:], rest)
	case len(words) == 1:
		return r.area(ctx, words[0], rest)
	}
	if l, ok := r.local(words[0], words[1]); ok {
		return r.runLocal(ctx, l, rest)
	}
	return r.command(ctx, words[0], words[1], rest)
}

// firstWords takes the first n arguments that are not flags (or the values of global flags) off the front of the command line and
// returns them with the rest, in order. It stops at "--".
func firstWords(args []string, n int) (words, rest []string) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return words, append(rest, args[i:]...)
		case strings.HasPrefix(a, "-") && a != "-":
			rest = append(rest, a)
			if name := strings.TrimLeft(a, "-"); !strings.Contains(name, "=") && slices.Contains(valued(), name) && i+1 < len(args) {
				i++
				rest = append(rest, args[i])
			}
		case len(words) < n:
			words = append(words, a)
		default:
			return words, append(rest, args[i:]...)
		}
	}
	return words, rest
}

// flagValue is a flag whose value is kept as text, in a map, when it is given.
type flagValue struct {
	into   map[string]string
	name   string
	isBool bool
}

func (flagValue) String() string { return "" }

func (v flagValue) Set(s string) error {
	v.into[v.name] = s
	return nil
}

func (v flagValue) IsBoolFlag() bool { return v.isBool }

// joinBools turns "--archived true" into "--archived=true" for the flags that are yes-or-no, since the flag package would otherwise read
// the "true" as an argument of the command.
func joinBools(args, bools []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		name := strings.TrimLeft(args[i], "-")
		if strings.HasPrefix(args[i], "-") && slices.Contains(bools, name) && i+1 < len(args) && (args[i+1] == "true" || args[i+1] == "false") {
			out = append(out, args[i]+"="+args[i+1])
			i++
			continue
		}
		out = append(out, args[i])
	}
	return out
}

// parse reads flags and positional arguments mixed, in any order; everything after "--" is positional. The flags named in bools are
// yes-or-no flags, which may be followed by true or false.
func parse(fs *flag.FlagSet, args, bools []string) ([]string, error) {
	var tail []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, tail = args[:i], args[i+1:]
	}
	args = joinBools(args, bools)
	var positional []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) > 0 {
			positional = append(positional, args[0])
			args = args[1:]
		}
	}
	return append(positional, tail...), nil
}

// globalFlags adds the flags every command takes to a flag set.
func globalFlags(fs *flag.FlagSet, g *globals) {
	fs.StringVar(&g.server, "server", "", "the server's address, with --token-file; sign in with auth login to keep it")
	fs.StringVar(&g.org, "org", "", "the Organization's slug; the profile's when left out")
	fs.StringVar(&g.profile, "profile", "", "the profile to use; the current one when left out")
	fs.StringVar(&g.tokenFile, "token-file", "", "a file that holds a token, readable by its owner only")
	fs.StringVar(&g.output, "output", "", "table, json, jsonl (one item a line, for a list) or yaml")
	fs.StringVar(&g.outputShort, "o", "", "table, json, jsonl or yaml")
	fs.StringVar(&g.idempotencyKey, "idempotency-key", "", "the key to send again after a lost answer, so the change is made once")
	fs.StringVar(&g.ifMatch, "if-match", "", "the ETag of what an update changes, as a read gave it")
	fs.BoolVar(&g.fetchETag, "fetch-etag", false, "read the ETag first and send it with the update")
	fs.BoolVar(&g.noWait, "no-wait", false, "do not wait for what a command makes to be ready")
	fs.BoolVar(&g.yes, "yes", false, "run a command that removes something or settles a decision without asking")
	fs.BoolVar(&g.all, "all", false, "follow the cursors of a list and give every item")
	fs.IntVar(&g.maxPages, "max-pages", defaultMaxPages, "the most pages --all reads")
	fs.StringVar(&g.columns, "columns", "", "the columns of a table, separated by commas")
	fs.StringVar(&g.in, "in", "", "the file a command that takes one sends, at most 16 MiB")
	fs.StringVar(&g.out, "out", "", "where a command that gives a file writes it: a new file, or - for standard output")
	fs.StringVar(&g.body, "body", "", "the request body as JSON, from a file or - for standard input")
	fs.BoolVar(&g.debug, "debug", false, "print each request and answer, with the credential hidden")
	fs.BoolVar(&g.allowHTTP, "allow-http", false, "allow a server reached over plain http that is not this machine")
	fs.BoolVar(&g.help, "help", false, "show help")
	fs.BoolVar(&g.help, "h", false, "show help")
}

func newFlagSet() *flag.FlagSet {
	fs := flag.NewFlagSet("launchway", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return fs
}

// usageError reports a command line the program cannot use, without echoing what was typed, and returns the exit code.
func (r *runner) usageError(err error) int {
	var u *faces.UsageError
	if errors.As(err, &u) {
		r.log.Error(u.Message)
		return exitUsage
	}
	r.log.Error("the command line is not valid: see the help of the command (launchway <area> <command> --help)")
	return exitUsage
}

// top is "launchway", "launchway help": what the program is and what it can do. The areas come from the saved contract when the
// program is signed in and has one.
func (r *runner) top(ctx context.Context) int {
	var b strings.Builder
	b.WriteString(`launchway runs the operations of a Launchway server from the command line.

Usage:
  launchway auth login --server URL --org SLUG --token-stdin
  launchway auth status | switch NAME | logout
  launchway delegate --token-id ID  prints the address where a person lets a token decide in their name
  launchway <area> <command> [arguments] [flags]
  launchway <area>                  lists the commands of an area
  launchway <area> <command> --help shows what a command takes

Flags of every command: --org, --profile, --token-file (with --server), --output table|json|yaml, --columns, --body FILE, --debug, --allow-http.
The token is read from standard input at login and kept in a file only you can read; it is never an argument.
Exit codes: 0 success, 1 the server refused, 2 usage, 3 the server or the network failed, 4 not found.
`)
	if cat, _, code := r.catalog(ctx, globals{}); code == exitOK && cat != nil {
		b.WriteString("\nAreas of the server you are signed in to: " + strings.Join(cat.Areas(), ", ") + "\n")
	}
	return r.say(b.String())
}

// area lists the commands of one area.
func (r *runner) area(ctx context.Context, area string, rest []string) int {
	g := globals{}
	fs := newFlagSet()
	globalFlags(fs, &g)
	if _, err := parse(fs, rest, nil); err != nil {
		return r.usageError(err)
	}
	cat, _, code := r.catalog(ctx, g)
	if code != exitOK {
		return code
	}
	var b strings.Builder
	for _, c := range cat.Commands {
		if c.Area == area {
			fmt.Fprintf(&b, "  %s  %s\n", c.Verb, c.Operation.Summary)
		}
	}
	for _, l := range r.env.Local {
		if l.Area == area {
			fmt.Fprintf(&b, "  %s  %s\n", l.Verb, l.Summary)
		}
	}
	if b.Len() == 0 {
		r.log.Error("there is no such area; the areas are", slog.String("areas", strings.Join(cat.Areas(), ", ")))
		return exitUsage
	}
	return r.say("launchway " + area + " <command>:\n" + b.String())
}

// say writes text to standard output, through the scrubber, and returns the exit code: success, or failure when the text cannot be written.
func (r *runner) say(text string) int {
	if _, err := io.WriteString(r.env.Stdout, faces.CleanText(scrubbed(text))); err != nil {
		return exitFailure
	}
	return exitOK
}

// readBody reads the --body argument: a file, or standard input for "-".
func (r *runner) readBody(name string) ([]byte, error) {
	const limit = 8 << 20
	if name == "-" {
		return readAll(r.env.Stdin, limit)
	}
	f, err := os.Open(filepath.Clean(name))
	if err != nil {
		return nil, fmt.Errorf("cli: %w", err)
	}
	data, err := readAll(f, limit)
	return data, errors.Join(err, f.Close())
}
