package definition

import "time"

// Limits bound what one definition file may cost to read and to run. Every limit is a visible setting: the
// pipelines module hands the Organization's values in, and a zero field takes the default below. A refusal
// names the limit it hit (Problem.Limit), so a person can find the setting.
type Limits struct {
	// FileBytes is the largest definition file.
	FileBytes int
	// YAMLDepth is how deeply the file may nest mappings and lists.
	YAMLDepth int
	// YAMLNodes is the most values (scalars, mappings and lists, keys included) the file may hold.
	YAMLNodes int
	// KeyBytes is the longest key of a mapping.
	KeyBytes int
	// Problems is the most problems one file reports; the rest are counted, not listed.
	Problems int
	// SuggestionSearches is the most "did you mean" searches one file may make.
	SuggestionSearches int
	// Steps is the most steps a file may write.
	Steps int
	// Parts is the most parts one step may be divided into.
	Parts int
	// ImplicitNeeds is the most needs the order of a list of steps may make for the steps that write none. A
	// step after a parallel block waits for every step of it, so two large blocks multiply.
	ImplicitNeeds int
	// NeedsDepth is the longest chain of needs: a step with no needs has depth 1.
	NeedsDepth int
	// DescriptionRunes is the longest description of a step, in characters.
	DescriptionRunes int
	// EnvVars is the most variables one step may end up with, defaults included.
	EnvVars int
	// EnvBytes is the most bytes of names and values one step may end up with, defaults included.
	EnvBytes int
	// Secrets is the most secret references one step may name.
	Secrets int
	// ReferenceBytes is the longest store, key or field of a secret reference.
	ReferenceBytes int
	// InlineLines is the most lines of commands a step may write in run before a warning says to move them into a
	// file of the repository. It is a warning: the commands still run.
	InlineLines int
	// Artifacts is the most sets of files one step may keep.
	Artifacts int
	// Patterns is the most patterns in one list (branches, tags, paths, sparse paths, artifact paths).
	Patterns int
	// PatternBytes is the longest single pattern or path.
	PatternBytes int
	// ImageBytes is the longest image reference.
	ImageBytes int
	// Containers is the most containers a file may name, its services included.
	Containers int
	// Services is the most services among them, and the most one step may name.
	Services int
	// MinTimeout, DefaultTimeout and MaxTimeout bound a step's timeout.
	MinTimeout, DefaultTimeout, MaxTimeout time.Duration
	// NormalizedBytes is the most the definition may hold once defaults are applied to every step, counted in
	// the bytes of its text. It stops a small file from growing into a large definition.
	NormalizedBytes int
}

// DefaultLimits returns the limits a zero field takes. The file, depth, node, step and timeout values are the
// original product's (see docs/architecture/pipelines/definition.md#limits); the rest are set here.
func DefaultLimits() Limits {
	return Limits{
		FileBytes:          256 << 10,
		YAMLDepth:          32,
		YAMLNodes:          20_000,
		KeyBytes:           256,
		Problems:           100,
		SuggestionSearches: 50,
		Steps:              500,
		Parts:              100,
		ImplicitNeeds:      10_000,
		NeedsDepth:         100,
		DescriptionRunes:   200,
		EnvVars:            100,
		EnvBytes:           64 << 10,
		Secrets:            50,
		ReferenceBytes:     512,
		InlineLines:        10,
		Artifacts:          10,
		Patterns:           100,
		PatternBytes:       256,
		ImageBytes:         512,
		Containers:         20,
		Services:           10,
		MinTimeout:         time.Second,
		DefaultTimeout:     time.Hour,
		MaxTimeout:         24 * time.Hour,
		NormalizedBytes:    4 << 20,
	}
}

// filled returns l with every zero field replaced by its default.
func (l Limits) filled() Limits {
	d := DefaultLimits()
	fill := func(v *int, def int) {
		if *v == 0 {
			*v = def
		}
	}
	fillTime := func(v *time.Duration, def time.Duration) {
		if *v == 0 {
			*v = def
		}
	}
	fill(&l.FileBytes, d.FileBytes)
	fill(&l.YAMLDepth, d.YAMLDepth)
	fill(&l.YAMLNodes, d.YAMLNodes)
	fill(&l.KeyBytes, d.KeyBytes)
	fill(&l.Problems, d.Problems)
	fill(&l.SuggestionSearches, d.SuggestionSearches)
	fill(&l.Steps, d.Steps)
	fill(&l.Parts, d.Parts)
	fill(&l.ImplicitNeeds, d.ImplicitNeeds)
	fill(&l.NeedsDepth, d.NeedsDepth)
	fill(&l.DescriptionRunes, d.DescriptionRunes)
	fill(&l.EnvVars, d.EnvVars)
	fill(&l.EnvBytes, d.EnvBytes)
	fill(&l.Secrets, d.Secrets)
	fill(&l.ReferenceBytes, d.ReferenceBytes)
	fill(&l.InlineLines, d.InlineLines)
	fill(&l.Artifacts, d.Artifacts)
	fill(&l.Patterns, d.Patterns)
	fill(&l.PatternBytes, d.PatternBytes)
	fill(&l.ImageBytes, d.ImageBytes)
	fill(&l.Containers, d.Containers)
	fill(&l.Services, d.Services)
	fill(&l.NormalizedBytes, d.NormalizedBytes)
	fillTime(&l.MinTimeout, d.MinTimeout)
	fillTime(&l.DefaultTimeout, d.DefaultTimeout)
	fillTime(&l.MaxTimeout, d.MaxTimeout)
	return l
}
