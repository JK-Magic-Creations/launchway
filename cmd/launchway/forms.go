package main

// launchway runs form and launchway runs answer: the run form of a Flight and
// the answers to an input step, from the command line. Both are clients of the
// server's form calls (resolve, validate and the answer route), so the checks
// are the server's and the same as the web form's.

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

const formUsage = `Usage:
  launchway runs form <Repository> [--ref R] [--pipeline FILE] [-i name=value ...] [--field NAME] [--search TEXT] [--validate] [--json]
      work out the start form for the answers so far: the fields shown, what each holds, the options
      to pick from, what is missing or wrong. --validate runs every check a start would.
  launchway runs form --run <run-id> --step <step> [-i name=value ...]    the same for an input step that waits
  launchway runs form <Repository> --schema                                   the JSON Schema of the values
  launchway runs answer <run-id> <step> [-i name=value ...] [--json]
      answer an input step that waits (launchway approvals list shows them)
`

// formState is what the resolve call answers.
type formState struct {
	Fields []struct {
		Name     string `json:"name"`
		Visible  bool   `json:"visible"`
		Required bool   `json:"required"`
		Value    string `json:"value"`
		Error    string `json:"error"`
		Cleared  string `json:"cleared"`
		Options  *struct {
			Status     string   `json:"status"`
			Message    string   `json:"message"`
			Total      int      `json:"total"`
			Next       string   `json:"next"`
			WaitingFor []string `json:"waiting_for"`
			Options    []struct {
				Value       string `json:"value"`
				Label       string `json:"label"`
				Description string `json:"description"`
			} `json:"options"`
		} `json:"options"`
	} `json:"fields"`
	Missing []string `json:"missing"`
	Valid   bool     `json:"valid"`
	Plan    []struct {
		ID   string `json:"id"`
		Will string `json:"will"`
		Why  string `json:"why"`
	} `json:"plan"`
}

func (cl *client) form(args []string) error {
	fs := flag.NewFlagSet("runs form", flag.ContinueOnError)
	ref := fs.String("ref", "", "the branch or tag; default the Repository's default branch")
	file := fs.String("pipeline", "", "one of the repository's other pipelines")
	var inputs multi
	fs.Var(&inputs, "i", "an answer, name=value; once for each input")
	field := fs.String("field", "", "list the options of this one field")
	search := fs.String("search", "", "with --field: only options containing this text")
	validate := fs.Bool("validate", false, "check the answers as a start would")
	schema := fs.Bool("schema", false, "print the JSON Schema of the values")
	runID := fs.String("run", "", "instead of a Repository: the Flight whose waiting input step this is")
	stepID := fs.String("step", "", "with --run: the input step")
	asJSON := fs.Bool("json", false, "print JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	vals, err := inputPairs(inputs)
	if err != nil {
		return err
	}
	if *runID != "" {
		if *stepID == "" || len(pos) != 0 {
			return usageErr("--run takes --step and no Repository\n\n%s", formUsage)
		}
		var st formState
		path := "/api/v1/runs/" + url.PathEscape(*runID) + "/steps/" + url.PathEscape(*stepID) + "/inputs/resolve"
		if err := cl.call("POST", path, map[string]any{"inputs": vals, "field": *field, "search": *search}, &st); err != nil {
			return err
		}
		return cl.print(st, *asJSON, func() { st.write(cl) })
	}
	if len(pos) != 1 {
		return usageErr("say which Repository\n\n%s", formUsage)
	}
	if *schema {
		var out map[string]any
		if err := cl.call("GET", "/api/v1/projects/"+url.PathEscape(pos[0])+"/inputs/schema?ref="+url.QueryEscape(*ref)+"&pipeline_file="+url.QueryEscape(*file), nil, &out); err != nil {
			return err
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Fprintln(cl.out, string(b))
		return nil
	}
	body := map[string]any{"ref": *ref, "pipeline_file": *file, "inputs": vals, "field": *field, "search": *search}
	base := "/api/v1/projects/" + url.PathEscape(pos[0]) + "/inputs/"
	if *validate {
		var out map[string]any
		if err := cl.call("POST", base+"validate", body, &out); err != nil {
			return err
		}
		return cl.print(out, *asJSON, func() {
			if out["valid"] == true {
				fmt.Fprintln(cl.out, "The answers are valid.")
				return
			}
			fmt.Fprintln(cl.out, "The answers are not valid:")
			errs, _ := out["errors"].(map[string]any)
			names := make([]string, 0, len(errs))
			for n := range errs {
				names = append(names, n)
			}
			sort.Strings(names)
			for _, n := range names {
				fmt.Fprintf(cl.out, "  %s: %v\n", n, errs[n])
			}
		})
	}
	var st formState
	if err := cl.call("POST", base+"resolve", body, &st); err != nil {
		return err
	}
	return cl.print(st, *asJSON, func() { st.write(cl) })
}

func (st formState) write(cl *client) {
	for _, f := range st.Fields {
		if !f.Visible {
			continue
		}
		mark := " "
		if f.Required {
			mark = "*"
		}
		fmt.Fprintf(cl.out, "%s %-20s %s\n", mark, f.Name, f.Value)
		if f.Error != "" {
			fmt.Fprintf(cl.out, "    problem: %s\n", f.Error)
		}
		if f.Cleared != "" {
			fmt.Fprintf(cl.out, "    %s\n", f.Cleared)
		}
		if o := f.Options; o != nil {
			if o.Status != "ready" {
				fmt.Fprintf(cl.out, "    options: %s\n", o.Message)
				continue
			}
			for _, x := range o.Options {
				fmt.Fprintf(cl.out, "    - %s\n", x.Value)
			}
			if o.Next != "" {
				fmt.Fprintf(cl.out, "    … %d options in all\n", o.Total)
			}
		}
	}
	if len(st.Missing) > 0 {
		fmt.Fprintf(cl.out, "Still to answer: %s\n", strings.Join(st.Missing, ", "))
	}
	for _, p := range st.Plan {
		if p.Will != "run" {
			fmt.Fprintf(cl.out, "step %s will %s: %s\n", p.ID, p.Will, p.Why)
		}
	}
}

func inputPairs(inputs multi) (map[string]string, error) {
	vals := map[string]string{}
	for _, kv := range inputs {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return nil, usageErr("-i takes name=value, not %q", kv)
		}
		if _, dup := vals[k]; dup {
			return nil, usageErr("the input %s is given twice", k)
		}
		vals[k] = v
	}
	return vals, nil
}

func (cl *client) answer(args []string) error {
	fs := flag.NewFlagSet("runs answer", flag.ContinueOnError)
	var inputs multi
	fs.Var(&inputs, "i", "an answer, name=value; once for each field")
	asJSON := fs.Bool("json", false, "print JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return usageErr("say which input step: launchway runs answer <run-id> <step> [-i name=value ...]")
	}
	vals, err := inputPairs(inputs)
	if err != nil {
		return err
	}
	var out map[string]any
	path := "/api/v1/runs/" + url.PathEscape(pos[0]) + "/steps/" + url.PathEscape(pos[1]) + "/answer"
	if err := cl.call("POST", path, map[string]any{"inputs": vals}, &out); err != nil {
		return err
	}
	return cl.print(out, *asJSON, func() { fmt.Fprintf(cl.out, "Answered %s.\n", pos[1]) })
}
