package archtest

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"

	"golang.org/x/mod/modfile"
	"golang.org/x/tools/go/packages"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// source is one Go file. Typed is true when the file was type-checked; a file that
// no platform builds is only parsed, and the rules that need types see nothing in it.
type source struct {
	rel    string
	fset   *token.FileSet
	file   *ast.File
	info   *types.Info
	typed  bool
	isTest bool
	// all is the scan this file belongs to, for the checks that follow a call into another file.
	all *scanned
}

// generated reports whether this file is a declared generator output (a file sqlc writes): its path is listed in the
// generated-header rule, whatever header the file carries.
func (s *source) generated() bool { return s.all != nil && s.all.generator[s.rel] }

// keyOf names an object as the rules do, with the module's own packages written as //path
// ("//kernel/clock.Real"), so a rule does not depend on the module's name.
func (s *source) keyOf(obj types.Object) string {
	key := objKey(obj)
	if s.all != nil && s.all.module != "" && strings.HasPrefix(key, s.all.module+"/") {
		return "//" + strings.TrimPrefix(key, s.all.module+"/")
	}
	return key
}

// listedPackage is the part of a loaded package the import rules read.
type listedPackage struct {
	ImportPath string
	Imports    []string
	// IsTestVariant is true for the copy of a package that is built with its test files, and for external test packages.
	IsTestVariant bool
}

// scanned is everything the gates read from one tree.
type scanned struct {
	root    string
	module  string
	sources []*source
	pkgs    []listedPackage
	// generator is the set of files that quality/rules.json declares as generator output (the generated-header rule's
	// targets): paths below the root.
	generator map[string]bool
	// layout holds the findings about the shape of the tree: directories, go.mod files, constraints.
	layout []string
}

// platforms are the operating system and architecture pairs Go supports (go tool dist list). A file
// whose build constraint fits none of them can never be built, so no gate would ever see it.
var platforms = strings.Fields(`linux/amd64 linux/arm64 darwin/arm64 darwin/amd64 windows/amd64 windows/arm64 windows/386
	linux/386 linux/arm linux/loong64 linux/mips linux/mips64 linux/mips64le linux/mipsle linux/ppc64 linux/ppc64le
	linux/riscv64 linux/s390x freebsd/amd64 freebsd/arm64 freebsd/386 freebsd/arm netbsd/amd64 netbsd/arm64 netbsd/386
	netbsd/arm openbsd/amd64 openbsd/arm64 openbsd/386 openbsd/arm openbsd/ppc64 openbsd/riscv64 dragonfly/amd64
	illumos/amd64 solaris/amd64 aix/ppc64 android/amd64 android/arm64 android/386 android/arm ios/amd64 ios/arm64
	js/wasm wasip1/wasm plan9/amd64 plan9/386 plan9/arm`)

// treeFiles holds the files of a tree that the gates care about, by path relative to the root.
type treeFiles struct {
	goFiles  []string
	modFiles []string
	vendor   []string
}

// walkTree lists every .go file and every go.mod or go.work, skipping what is not part of the
// repository: Git's directory, other worktrees, the caches and the installed tools.
func walkTree(root string) (treeFiles, error) {
	var out treeFiles
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if skippedDir(rel) {
				return filepath.SkipDir
			}
			if d.Name() == "vendor" {
				out.vendor = append(out.vendor, rel)
			}
			return nil
		}
		switch {
		case strings.HasSuffix(rel, ".go"):
			out.goFiles = append(out.goFiles, rel)
		case d.Name() == "go.mod" || d.Name() == "go.work":
			out.modFiles = append(out.modFiles, rel)
		}
		return nil
	})
	slices.Sort(out.goFiles)
	return out, err
}

func skippedDir(rel string) bool {
	switch rel {
	case ".git", ".worktrees", ".cache", "bin":
		return true
	}
	return false
}

// hiddenFromTools reports whether the go tool ignores the directory of a file: a name that starts
// with _ or ., or testdata. Code there is never built, never vetted and never scanned by the tools.
func hiddenFromTools(rel string) bool {
	dir := path0(rel)
	for _, part := range strings.Split(dir, "/") {
		if part == "testdata" || strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".") && part != "." {
			return true
		}
	}
	return false
}

func path0(rel string) string {
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		return rel[:i]
	}
	return "."
}

// platformsNeeded returns the platforms that must be loaded so that every file is seen under a
// constraint it builds under, and the files that fit no platform at all.
func platformsNeeded(root string, files []string) (needed []string, never []string) {
	needed = []string{platforms[0]}
	matches := func(platform, rel string) bool {
		goos, goarch, _ := strings.Cut(platform, "/")
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = goos, goarch, false
		// runtime is a lane of its own (see allowedTag): a file that builds only there is built by that lane, not never.
		ctx.BuildTags = []string{"runtime"}
		if scaleHome(rel) {
			ctx.BuildTags = append(ctx.BuildTags, "scale")
		}
		ok, err := ctx.MatchFile(filepath.Join(root, filepath.FromSlash(path0(rel))), filepath.Base(rel))
		return ok && err == nil
	}
	for _, rel := range files {
		if slices.ContainsFunc(needed, func(p string) bool { return matches(p, rel) }) {
			continue
		}
		i := slices.IndexFunc(platforms, func(p string) bool { return matches(p, rel) })
		if i < 0 {
			never = append(never, rel)
			continue
		}
		needed = append(needed, platforms[i])
	}
	return needed, never
}

func loadPlatform(root, platform string) ([]*packages.Package, error) {
	goos, goarch, _ := strings.Cut(platform, "/")
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo |
			packages.NeedImports | packages.NeedModule,
		Dir:   root,
		Tests: true,
		Env:   append(testlib.Env(root), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0"),
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, fmt.Errorf("load packages for %s: %w", platform, err)
	}
	for _, pkg := range pkgs {
		for _, e := range pkg.Errors {
			if e.Kind != packages.TypeError && e.Kind != packages.ListError {
				return nil, fmt.Errorf("package %s: %s", pkg.ID, e.Msg)
			}
		}
	}
	return pkgs, nil
}

// scanTree reads the tree under root: it loads every package under each platform a file needs,
// parses the files no platform builds, and checks the shape of the tree. A file that does not
// parse is an error: a scan must not pass because it could not read.
func scanTree(root string, rules ruleFile) (*scanned, error) {
	tree, err := walkTree(root)
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", root, err)
	}
	s := &scanned{root: root}
	s.generator = map[string]bool{}
	for _, r := range rules.Bans {
		if r.Kind == "generated" {
			for _, t := range r.Targets {
				s.generator[t] = true
			}
		}
	}
	s.module, s.layout = moduleFindings(root, tree.modFiles)
	for _, dir := range tree.vendor {
		s.layout = append(s.layout, dir+": a vendor directory holds copies of dependencies that no one reviewed or scanned; dependencies come from go.mod and go.sum")
	}
	visible := slices.DeleteFunc(slices.Clone(tree.goFiles), hiddenFromTools)
	for _, rel := range tree.goFiles {
		if hiddenFromTools(rel) {
			s.layout = append(s.layout, rel+": Go code in a directory the go tool ignores (a name starting with _ or ., or testdata) is never built or checked")
		}
	}
	needed, never := platformsNeeded(root, visible)
	seen := map[string]bool{}
	for _, platform := range needed {
		pkgs, loadErr := loadPlatform(root, platform)
		if loadErr != nil {
			return nil, loadErr
		}
		s.addPackages(pkgs, seen)
	}
	if err := s.parseRest(tree.goFiles, seen); err != nil {
		return nil, err
	}
	s.layout = append(s.layout, constraintFindings(s, never)...)
	s.layout = append(s.layout, layerFindings(s, rules.Layers)...)
	return s, nil
}

func (s *scanned) addPackages(pkgs []*packages.Package, seen map[string]bool) {
	known := map[string]bool{}
	for _, p := range s.pkgs {
		known[p.ImportPath+fmt.Sprint(p.IsTestVariant)] = true
	}
	for _, pkg := range pkgs {
		if strings.HasSuffix(pkg.ID, ".test") {
			continue // the generated test main package
		}
		lp := listedPackage{ImportPath: strings.TrimSuffix(pkg.PkgPath, "_test"), IsTestVariant: pkg.ID != pkg.PkgPath}
		for imp := range pkg.Imports {
			lp.Imports = append(lp.Imports, imp)
		}
		slices.Sort(lp.Imports)
		if !known[lp.ImportPath+fmt.Sprint(lp.IsTestVariant)] {
			s.pkgs = append(s.pkgs, lp)
		} else {
			s.mergeImports(lp)
		}
		for _, file := range pkg.Syntax {
			name := pkg.Fset.File(file.Pos()).Name()
			rel, err := filepath.Rel(s.root, name)
			rel = filepath.ToSlash(rel)
			if err != nil || strings.HasPrefix(rel, "..") || seen[rel] {
				continue
			}
			seen[rel] = true
			s.sources = append(s.sources, &source{rel: rel, fset: pkg.Fset, file: file, info: pkg.TypesInfo, typed: true,
				isTest: strings.HasSuffix(rel, "_test.go"), all: s})
		}
	}
}

// mergeImports adds the imports a second platform shows for a package already listed.
func (s *scanned) mergeImports(lp listedPackage) {
	for i := range s.pkgs {
		if s.pkgs[i].ImportPath == lp.ImportPath && s.pkgs[i].IsTestVariant == lp.IsTestVariant {
			s.pkgs[i].Imports = slices.Compact(slices.Sorted(slices.Values(append(s.pkgs[i].Imports, lp.Imports...))))
		}
	}
}

// parseRest parses the files that were not type-checked (the ones no platform builds, or that import C), so
// the syntax rules still see them.
func (s *scanned) parseRest(all []string, seen map[string]bool) error {
	for _, rel := range all {
		if seen[rel] {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, filepath.Join(s.root, filepath.FromSlash(rel)), nil, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("parse %s: %w", rel, err)
		}
		s.sources = append(s.sources, &source{rel: rel, fset: fset, file: file, info: &types.Info{}, isTest: strings.HasSuffix(rel, "_test.go"), all: s})
	}
	return nil
}

// moduleFindings reads the root go.mod and refuses a second module, a workspace, and every directive but module, go,
// toolchain, require and tool (replace and exclude get findings of their own).
func moduleFindings(root string, modFiles []string) (module string, findings []string) {
	for _, rel := range modFiles {
		if rel != "go.mod" {
			findings = append(findings, rel+": the repository is one module: no other go.mod and no go.work")
		}
	}
	data, err := os.ReadFile(filepath.Clean(filepath.Join(root, "go.mod")))
	if err != nil {
		return "", append(findings, "go.mod: "+report.Text(err))
	}
	mod, err := modfile.Parse("go.mod", data, nil)
	if err != nil {
		return "", append(findings, "go.mod: "+report.Text(err))
	}
	for _, stmt := range mod.Syntax.Stmt {
		var tokens []string
		switch x := stmt.(type) {
		case *modfile.Line:
			tokens = x.Token
		case *modfile.LineBlock:
			tokens = x.Token
		}
		if len(tokens) > 0 && !slices.Contains([]string{"module", "go", "toolchain", "require", "tool", "replace", "exclude"}, tokens[0]) {
			findings = append(findings, "go.mod: "+tokens[0]+": only the module, go, toolchain, require and tool directives are allowed: "+
				"ignore hides packages from the gates while the build still compiles them, and the others change what is built or how")
		}
	}
	for _, r := range mod.Replace {
		findings = append(findings, fmt.Sprintf("go.mod: replace %s: a replaced dependency is not the code that was reviewed and scanned", r.Old.Path))
	}
	for _, e := range mod.Exclude {
		findings = append(findings, fmt.Sprintf("go.mod: exclude %s: versions are chosen by go.mod, not excluded", e.Mod.Path))
	}
	return mod.Module.Mod.Path, findings
}
