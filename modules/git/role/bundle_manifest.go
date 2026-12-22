package role

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ManifestName is the file of a bundle directory that lists what its bundles hold, and BundlesDir the directory of the bundles.
const (
	ManifestName = "manifest.tsv"
	BundlesDir   = "bundles"
	manifestHead = "launchway-git-bundles"
)

// Manifest says, as of the time it was written, every repository of a Git disk: its formats, HEAD, every ref with its object, and the
// bundle that holds them. It is plain text of tab-separated lines, so that a script with no program of Launchway reads it:
//
//	launchway-git-bundles <TAB> 1
//	written <TAB> <UTC time, RFC 3339>
//	repo <TAB> org <TAB> repository <TAB> object format <TAB> ref storage <TAB> HEAD or - <TAB> bundle file or - <TAB> sha256 or - <TAB> bytes <TAB> number of refs <TAB> current or carried
//	ref <TAB> org <TAB> repository <TAB> object <TAB> ref name        (the refs of the repo line above, in order)
//	missed <TAB> org <TAB> repository     (a repository on the disk that could not be bundled and has no earlier entry)
//	end <TAB> repositories <TAB> refs <TAB> repositories carried over from an earlier run <TAB> repositories missed
//
// written is the time the run began: a repository made before it is in the manifest, as an entry or as missed.
//
// A manifest without its end line, or with an end line that does not count what came before it, is not read.
type Manifest struct {
	Written time.Time
	Entries []BundleEntry
	// Missed are the repositories the run could not bundle and no earlier run had.
	Missed []RepositoryID
}

// RepositoryID names one repository of a disk.
type RepositoryID struct{ Organization, Repository uuid.UUID }

// Carried is how many entries could not be made again by the run that wrote the manifest and are the ones of an earlier run.
func (m Manifest) Carried() int {
	n := 0
	for _, e := range m.Entries {
		if e.Failed {
			n++
		}
	}
	return n
}

// ErrManifest is a manifest that is not one the server writes.
var ErrManifest = errors.New("role: the bundle manifest is not one the server writes")

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func undash(s string) string {
	if s == "-" {
		return ""
	}
	return s
}

// Encode writes the manifest.
func (m Manifest) Encode(w io.Writer) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\t1\nwritten\t%s\n", manifestHead, m.Written.UTC().Format(time.RFC3339))
	refs := 0
	for _, e := range m.Entries {
		state := "current"
		if e.Failed {
			state = "carried"
		}
		fmt.Fprintf(&b, "repo\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%d\t%s\n", e.Organization, e.Repository, e.Object, e.RefStorage, dash(e.Head),
			dash(e.File), dash(e.Sha256), e.Bytes, len(e.Refs), state)
		for _, r := range e.Refs {
			fmt.Fprintf(&b, "ref\t%s\t%s\t%s\t%s\n", e.Organization, e.Repository, r.Hash, r.Name)
		}
		refs += len(e.Refs)
	}
	for _, r := range m.Missed {
		fmt.Fprintf(&b, "missed\t%s\t%s\n", r.Organization, r.Repository)
	}
	fmt.Fprintf(&b, "end\t%d\t%d\t%d\t%d\n", len(m.Entries), refs, m.Carried(), len(m.Missed))
	_, err := io.WriteString(w, b.String())
	return err
}

// ReadManifest reads a manifest and refuses one that does not add up.
func ReadManifest(r io.Reader) (Manifest, error) {
	p := manifestReader{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		p.line++
		if err := p.read(strings.Split(sc.Text(), "\t")); err != nil {
			return Manifest{}, fmt.Errorf("%w: line %d: %w", ErrManifest, p.line, err)
		}
	}
	if err := sc.Err(); err != nil {
		return Manifest{}, err
	}
	if !p.ended {
		return Manifest{}, fmt.Errorf("%w: it has no end line", ErrManifest)
	}
	return p.m, nil
}

// manifestReader is a manifest half read.
type manifestReader struct {
	m     Manifest
	line  int
	refs  int
	want  int // the refs the last repo line said follow it
	ended bool
}

var errManifestLine = errors.New("not a line of a manifest, or not in its place")

// read takes one line, split at its tabs.
func (p *manifestReader) read(f []string) error {
	switch {
	case p.ended:
		return errManifestLine
	case p.line == 1:
		return exactly(len(f) == 2 && f[0] == manifestHead && f[1] == "1")
	case p.line == 2:
		return p.written(f)
	case len(f) == 11 && f[0] == "repo":
		return p.repository(f)
	case len(f) == 5 && f[0] == "ref":
		return p.ref(f)
	case len(f) == 3 && f[0] == "missed":
		return p.missed(f)
	case len(f) == 5 && f[0] == "end":
		return p.end(f)
	default:
		return errManifestLine
	}
}

func exactly(ok bool) error {
	if !ok {
		return errManifestLine
	}
	return nil
}

func (p *manifestReader) written(f []string) error {
	if len(f) != 2 || f[0] != "written" {
		return errManifestLine
	}
	t, err := time.Parse(time.RFC3339, f[1])
	p.m.Written = t
	return err
}

// whole says the last repository has as many refs as its line said.
func (p *manifestReader) whole() error {
	if n := len(p.m.Entries); n > 0 && len(p.m.Entries[n-1].Refs) != p.want {
		return fmt.Errorf("a repository has %d refs and says %d", len(p.m.Entries[n-1].Refs), p.want)
	}
	return nil
}

func (p *manifestReader) repository(f []string) error {
	if err := p.whole(); err != nil {
		return err
	}
	e, n, err := repoLine(f)
	if err != nil {
		return err
	}
	p.m.Entries, p.want = append(p.m.Entries, e), n
	return nil
}

func (p *manifestReader) ref(f []string) error {
	n := len(p.m.Entries)
	if n == 0 {
		return errManifestLine
	}
	e := &p.m.Entries[n-1]
	if f[1] != e.Organization.String() || f[2] != e.Repository.String() {
		return errors.New("a ref of another repository than the line above")
	}
	e.Refs = append(e.Refs, BundleRef{Hash: f[3], Name: f[4]})
	p.refs++
	return nil
}

func (p *manifestReader) missed(f []string) error {
	org, err1 := uuid.Parse(f[1])
	repo, err2 := uuid.Parse(f[2])
	p.m.Missed = append(p.m.Missed, RepositoryID{org, repo})
	return errors.Join(err1, err2)
}

func (p *manifestReader) end(f []string) error {
	if err := p.whole(); err != nil {
		return err
	}
	want := []int{len(p.m.Entries), p.refs, p.m.Carried(), len(p.m.Missed)}
	for i, w := range want {
		if f[i+1] != strconv.Itoa(w) {
			return fmt.Errorf("the end line counts %v, the manifest holds %v", f[1:], want)
		}
	}
	p.ended = true
	return nil
}

func repoLine(f []string) (BundleEntry, int, error) {
	org, err1 := uuid.Parse(f[1])
	repo, err2 := uuid.Parse(f[2])
	size, err3 := strconv.ParseInt(f[8], 10, 64)
	n, err4 := strconv.Atoi(f[9])
	if err := errors.Join(err1, err2, err3, err4); err != nil || n < 0 || size < 0 {
		return BundleEntry{}, 0, errors.New("a number or an id is not one")
	}
	if f[10] != "current" && f[10] != "carried" {
		return BundleEntry{}, 0, errors.New("a repository is neither current nor carried over")
	}
	e := BundleEntry{Organization: org, Repository: repo, Object: f[3], RefStorage: f[4], Head: undash(f[5]), File: undash(f[6]),
		Sha256: undash(f[7]), Bytes: size, Failed: f[10] == "carried"}
	if e.File != "" && e.File != e.Sha256+".bundle" {
		return BundleEntry{}, 0, errors.New("the bundle's name is not its checksum")
	}
	return e, n, nil
}
