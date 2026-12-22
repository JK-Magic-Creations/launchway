package faces

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Help is the help text of a command: its usage, the operation's summary and description, its arguments and flags with their
// descriptions, and the example of its body when the contract has one.
func (c Command) Help() string {
	var b strings.Builder
	usageLine := "launchway " + c.Name()
	for _, p := range c.Positionals {
		usageLine += " <" + Kebab(p.Name) + ">"
	}
	usageLine += " [flags]"
	fmt.Fprintf(&b, "%s\n\n%s\n", usageLine, c.Operation.Summary)
	if d := strings.TrimSpace(c.Operation.Description); d != "" {
		fmt.Fprintf(&b, "\n%s\n", d)
	}
	if len(c.Positionals) > 0 {
		b.WriteString("\nArguments:\n")
		for _, p := range c.Positionals {
			fmt.Fprintf(&b, "  <%s>  %s\n", Kebab(p.Name), p.Description)
		}
	}
	if len(c.Flags) > 0 || c.TakesBody || c.FileIn || c.FileOut {
		b.WriteString("\nFlags:\n")
		for _, f := range c.Flags {
			fmt.Fprintf(&b, "  --%s %s%s  %s\n", f.Name, f.Type, flagNotes(f), f.Description)
		}
		if c.FileIn {
			b.WriteString("  --in FILE  the file to send, at most 16 MiB (required)\n")
		}
		if c.FileOut {
			b.WriteString("  --out FILE  where to write the file, which must not exist, or - for standard output (required)\n")
		}
		if c.TakesBody {
			b.WriteString("  --body FILE  the request body as JSON, from a file or - for standard input; flags are laid over it\n")
		}
	}
	if c.BodyExample != nil {
		if text, err := json.MarshalIndent(c.BodyExample, "  ", "  "); err == nil {
			fmt.Fprintf(&b, "\nExample body:\n  %s\n", text)
		}
	}
	b.WriteString(c.waitNote())
	fmt.Fprintf(&b, "\nPermission: %s\n", orNone(c.Operation.Permission))
	return b.String()
}

// waitNote says what the command waits for, and nothing for a command that does not wait.
func (c Command) waitNote() string {
	if c.Wait == nil {
		return ""
	}
	return fmt.Sprintf("\nThe command waits up to 30 seconds while %s is %s, and prints what it reads then; --no-wait prints the first answer.\n", c.Wait.Field, c.Wait.While)
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func flagNotes(f Flag) string {
	var notes []string
	if f.Required {
		notes = append(notes, "required")
	}
	if f.List {
		notes = append(notes, "comma-separated")
	}
	if len(f.Enum) > 0 {
		notes = append(notes, "one of "+strings.Join(f.Enum, "|"))
	}
	if len(notes) == 0 {
		return ""
	}
	return " (" + strings.Join(notes, "; ") + ")"
}
