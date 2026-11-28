package main

import (
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"github.com/jk-magic-creations/launchway/internal/source"
)

// pipelineKeyRe is what a pipeline key may be: the name of a file in
// .launchway/pipelines/ without its extension.
var pipelineKeyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// initPaths are the paths a pipeline file of a key may have; the first is
// the one written. Key "" is the default pipeline.
func initPaths(key string) []string {
	if key == "" {
		return source.PipelinePaths
	}
	return []string{".launchway/pipelines/" + key + ".yaml", ".launchway/pipelines/" + key + ".yml"}
}

// pipelineFilesIn is the files a command acts on: the one named, or else
// every pipeline file of the work tree, the default first, then those in
// .launchway/pipelines/ by name. With none there is the default's path, so
// that the command reports it missing.
func pipelineFilesIn(args []string) []string {
	if len(args) > 0 {
		return args[:1]
	}
	files := []string{pipelineFile(nil)}
	if _, err := os.Stat(files[0]); err != nil {
		files = nil
	}
	for _, ext := range []string{"yaml", "yml"} {
		more, _ := filepath.Glob(".launchway/pipelines/*." + ext)
		sort.Strings(more)
		files = append(files, more...)
	}
	if len(files) == 0 {
		return []string{pipelineFile(nil)}
	}
	return files
}

// validateEach runs check on each file, keeping going after a file with
// problems so that every file's problems are printed. With one file its error
// is returned as it is; with several, any failure is exit status 1.
func validateEach(paths []string, check func(string) error) error {
	if len(paths) == 1 {
		return check(paths[0])
	}
	failed := 0
	for _, p := range paths {
		if err := check(p); err != nil {
			failed++
			if _, quiet := err.(exitErr); !quiet {
				fmt.Fprintf(os.Stderr, "%s: %v\n", p, err)
			}
		}
	}
	if failed > 0 {
		fmt.Fprintf(os.Stderr, "%d of %d pipeline files have problems\n", failed, len(paths))
		return exitErr(1)
	}
	return nil
}

// cmdPipelines is launchway pipelines <project>: the pipeline files of a
// Flight's repository on the server.
func cmdPipelines(args []string) error {
	return runClient(func() error {
		fl := flag.NewFlagSet("pipelines", flag.ContinueOnError)
		ref := fl.String("ref", "", "a branch or tag (default: the default branch)")
		asJSON := fl.Bool("json", false, "print JSON")
		pos, err := parseArgs(fl, args)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return usageErr("say which Repository: launchway pipelines <flight> [--ref BRANCH] [--json]")
		}
		c, err := loadCredentials()
		if err != nil {
			return err
		}
		cl := newClient(c, os.Stdout)
		var list []source.PipelineInfo
		if err := cl.call("GET", "/api/v1/projects/"+url.PathEscape(pos[0])+"/pipelines?ref="+url.QueryEscape(*ref), nil, &list); err != nil {
			return err
		}
		return cl.print(list, *asJSON, func() {
			if len(list) == 0 {
				fmt.Fprintln(cl.out, "no pipeline files")
			}
			for _, f := range list {
				key := f.Key
				if key == "" {
					key = "(default)"
				}
				line := fmt.Sprintf("%-20s %s", key, f.Path)
				switch {
				case f.Problem != "":
					line += "  PROBLEM: " + f.Problem
				case f.Name != "":
					line += "  " + f.Name
				}
				fmt.Fprintln(cl.out, line)
			}
		})
	})
}
