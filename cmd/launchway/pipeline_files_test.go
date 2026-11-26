package main

import (
	"os"
	"path/filepath"
	"testing"
)

const goodPipeline = "pipeline: ok\nsteps:\n  a: {image: alpine, run: echo ok}\n"

// inTree runs a test in a directory holding the given files.
func inTree(t *testing.T, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(old) })
}

func TestValidateChecksEveryPipelineFile(t *testing.T) {
	inTree(t, map[string]string{
		".launchway/pipeline.yaml":          goodPipeline,
		".launchway/pipelines/release.yaml": goodPipeline,
	})
	if got := pipelineFilesIn(nil); len(got) != 2 || got[0] != ".launchway/pipeline.yaml" || got[1] != ".launchway/pipelines/release.yaml" {
		t.Fatalf("files %v", got)
	}
	if err := cmdValidate(nil); err != nil {
		t.Fatalf("all good: %v", err)
	}
	// A broken extra file fails the command though the default is fine.
	os.WriteFile(".launchway/pipelines/zeta.yaml", []byte("pipeline: z\nsteps:\n  a: {image: x}\n"), 0o644)
	os.WriteFile(".launchway/pipelines/alpha.yaml", []byte(goodPipeline), 0o644)
	if got := pipelineFilesIn(nil); len(got) != 4 || got[1] != ".launchway/pipelines/alpha.yaml" {
		t.Fatalf("files %v", got)
	}
	if err := cmdValidate(nil); err != exitErr(1) {
		t.Fatalf("one broken file: %v", err)
	}
	// Naming a file checks only that file.
	if err := cmdValidate([]string{".launchway/pipelines/alpha.yaml"}); err != nil {
		t.Fatalf("named: %v", err)
	}
}

func TestInitWritesAKeyedPipeline(t *testing.T) {
	inTree(t, map[string]string{"go.mod": "module x\n\ngo 1.26\n", "main.go": "package main\n"})
	if err := cmdInit([]string{"--write", "--pipeline", "release"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(".launchway/pipelines/release.yaml"); err != nil {
		t.Fatalf("not written: %v", err)
	}
	if _, err := os.Stat(".launchway/pipeline.yaml"); err == nil {
		t.Fatal("the default was written too")
	}
	if err := cmdInit([]string{"--write", "--pipeline", "Bad Key"}); err == nil {
		t.Fatal("a bad key was accepted")
	}
	if err := cmdInit([]string{"--write"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(".launchway/pipeline.yaml"); err != nil {
		t.Fatalf("default not written: %v", err)
	}
}
