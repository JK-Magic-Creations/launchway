package pipelines

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/plan"
)

// The file of a pipeline as a Station read it. The server never reaches a repository that is hosted elsewhere: what it shows is what a
// Station brought for a Flight, with the commit it was read at and when.

// FileWindow is how many of the newest Flights of a pipeline are looked at for one whose file was read.
const FileWindow = 1000

// The forms a file is shown in.
const (
	// FormFile is the text as it is in the repository.
	FormFile = "file"
	// FormNormalized is the definition as the planner kept it, in JSON: all there is of a Flight that an earlier version of the server planned.
	FormNormalized = "normalized"
)

// filesPage is how many texts a page of a removal takes: each may be as long as the longest file.
const filesPage = 50

// ErrNoFile says that no Station has read a file for the pipeline, or for the Flight or the ref asked for.
var ErrNoFile = errors.New("pipelines: no definition file was read")

// ReadFile is the definition file of a pipeline as a Station read it for a Flight.
type ReadFile struct {
	Pipeline Pipeline
	// Flight is the Flight it was read for, nil for a read that was asked for without one.
	Flight *Flight
	// Read is that read, nil for a Flight's.
	Read *FileRead
	// Ref, RefKind and Commit are where it was read.
	Ref, RefKind, Commit string
	Form                 string
	Text                 string
	// ReadAt is when the Station had read it, nil when that was not kept.
	ReadAt *time.Time
	// normalized is the definition of a file whose text was not kept.
	normalized []byte
}

// FileOf reads the file of the live pipeline with the name given: the one of the Flight with the number when it is not zero, else of the
// newest Flight at the ref whose file was read. With neither it is the default branch's, and when no Flight of that has one, any ref's. A file that
// was read from elsewhere, before the pipeline was pointed at what it reads now, is not given: it is not its file, and who may read this pipeline
// may have no right to that one.
func (f *Flights) FileOf(ctx context.Context, u *work.Unit, pipeline, ref string, number int64) (ReadFile, error) {
	pr, err := f.records.Find(ctx, u, pipeline)
	if err != nil {
		return ReadFile{}, err
	}
	if number != 0 {
		fl, ferr := f.GetFlightByNumber(ctx, u, pipeline, number)
		if ferr != nil {
			return ReadFile{}, ferr
		}
		return f.fileOfFlight(ctx, u, pr, fl)
	}
	refs := []string{shortRef(ref)}
	if ref == "" {
		refs = []string{pr.DefaultBranch, ""}
	} else if err = validRef(refs[0]); err != nil {
		return ReadFile{}, err
	}
	for _, at := range refs {
		if file, found, ferr := f.fileAt(ctx, u, pr, at); ferr != nil || found {
			return file, ferr
		}
	}
	return ReadFile{}, f.whyNoFile(ctx, u, pr, refs[len(refs)-1])
}

// fileAt is the file that was read last at a ref (any when it is empty), for a Flight or because somebody asked, and whether there is one.
func (f *Flights) fileAt(ctx context.Context, u *work.Unit, pr Pipeline, ref string) (file ReadFile, found bool, err error) {
	read, err := newestRead(ctx, u, pr, ref, true)
	if err != nil {
		return ReadFile{}, false, err
	}
	var fl Flight
	id, err := pipelinesdb.New(u.Tx()).NewestFlightWithFile(ctx, pipelinesdb.NewestFlightWithFileParams{OrgID: u.Organization(), PipelineID: pr.ID, WindowSize: FileWindow, Ref: ref, Source: pr.readsFrom()})
	if err == nil {
		fl, err = f.GetFlight(ctx, u, id)
	} else if tenancy.IsNoRows(err) {
		if read == nil {
			return ReadFile{}, false, nil
		}
		err = nil
	}
	if err != nil {
		return ReadFile{}, false, err
	}
	if read != nil && (fl.FileReadAt == nil || read.EndedAt.After(*fl.FileReadAt)) {
		file, err = fileOfRead(ctx, u, pr, *read)
	} else {
		file, err = f.fileOfFlight(ctx, u, pr, fl)
	}
	return file, err == nil, err
}

// newestRead is the newest read of the file that was asked for without a Flight, at a ref (any when it is empty), nil when there is none; with file only
// one that brought the file.
func newestRead(ctx context.Context, u *work.Unit, pr Pipeline, ref string, file bool) (*FileRead, error) {
	row, err := pipelinesdb.New(u.Tx()).NewestFileRead(ctx, pipelinesdb.NewestFileReadParams{OrgID: u.Organization(), PipelineID: pr.ID, Ref: ref, Source: pr.readsFrom(), WithFile: file})
	if tenancy.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	read := fromFileRead(row)
	return &read, nil
}

// fileOfRead is the file a read brought that was asked for without a Flight.
func fileOfRead(ctx context.Context, u *work.Unit, pr Pipeline, r FileRead) (ReadFile, error) {
	body, err := pipelinesdb.New(u.Tx()).GetDefinitionFile(ctx, pipelinesdb.GetDefinitionFileParams{OrgID: u.Organization(), ID: r.fileID})
	if err != nil {
		return ReadFile{}, fmt.Errorf("the file of a read: %w", err)
	}
	return ReadFile{Pipeline: pr, Read: &r, Ref: r.Ref, RefKind: r.RefKind, Commit: r.Commit, Form: FormFile, Text: string(body), ReadAt: r.EndedAt}, nil
}

// shortRef is a ref without the words that say it is a branch or a tag, as a Flight keeps it.
func shortRef(ref string) string {
	return strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/tags/")
}

// fileOfFlight is the file of a Flight: its text, or its normalized definition when the text was not kept.
func (*Flights) fileOfFlight(ctx context.Context, u *work.Unit, pr Pipeline, fl Flight) (ReadFile, error) {
	out := ReadFile{Pipeline: pr, Flight: &fl, Ref: fl.Ref, RefKind: fl.RefKind, Commit: fl.Commit, ReadAt: fl.FileReadAt}
	db := pipelinesdb.New(u.Tx())
	switch {
	case fl.hasFile() && fl.readSource != pr.readsFrom():
		return ReadFile{}, whyUnread(fl)
	case fl.FileID != uuid.Nil:
		body, err := db.GetDefinitionFile(ctx, pipelinesdb.GetDefinitionFileParams{OrgID: u.Organization(), ID: fl.FileID})
		if err != nil {
			return ReadFile{}, fmt.Errorf("the file of a Flight: %w", err)
		}
		out.Form, out.Text = FormFile, string(body)
	case fl.DefinitionID != uuid.Nil:
		row, err := db.GetDefinition(ctx, pipelinesdb.GetDefinitionParams{OrgID: u.Organization(), ID: fl.DefinitionID})
		if err != nil {
			return ReadFile{}, fmt.Errorf("the definition of a Flight: %w", err)
		}
		var text bytes.Buffer
		if err = json.Indent(&text, row.Body, "", "  "); err != nil {
			return ReadFile{}, fmt.Errorf("the definition of a Flight: %w", err)
		}
		out.Form, out.Text, out.normalized = FormNormalized, text.String(), row.Body
	default:
		return ReadFile{}, whyUnread(fl)
	}
	return out, nil
}

// whyNoFile says why there is no file at a ref (any when it is empty), from the newest Flight there.
func (f *Flights) whyNoFile(ctx context.Context, u *work.Unit, pr Pipeline, ref string) error {
	read, err := newestRead(ctx, u, pr, ref, false)
	if err != nil {
		return err
	}
	if read != nil && read.Status == FileReadFailed {
		return refuse(ErrNoFile, fmt.Sprintf("the file could not be read at %q: %s", read.Ref, strings.TrimSuffix(read.Problem, ".")))
	}
	if read != nil && read.Status == FileReadWaiting {
		return refuse(ErrNoFile, fmt.Sprintf("a Station was asked to read the file at %q and has not yet", read.Ref))
	}
	id, err := pipelinesdb.New(u.Tx()).NewestFlightAt(ctx, pipelinesdb.NewestFlightAtParams{OrgID: u.Organization(), PipelineID: pr.ID, WindowSize: FileWindow, Ref: ref})
	if tenancy.IsNoRows(err) {
		if ref == "" {
			return refuse(ErrNoFile, "no Station has read the file of this pipeline yet: it is read when a Flight starts, or when a read of it is asked for")
		}
		return refuse(ErrNoFile, fmt.Sprintf("no Station has read the file of this pipeline at %q yet: it is read when a Flight starts there, or when a read of it is asked for", ref))
	}
	if err != nil {
		return err
	}
	fl, err := f.GetFlight(ctx, u, id)
	if err != nil {
		return err
	}
	return whyUnread(fl)
}

// hasFile says whether a definition was read for the Flight.
func (f Flight) hasFile() bool { return f.FileID != uuid.Nil || f.DefinitionID != uuid.Nil }

// whyUnread says why a Flight has no file to show: it read one from elsewhere, or a Station has not read it yet, or could not, in the words of
// the Flight's own problem.
func whyUnread(fl Flight) error {
	if fl.hasFile() {
		return refuse(ErrNoFile, fmt.Sprintf("Flight %d read its file before the repository, the file or the default branch of the pipeline was changed, or before that was kept: start a Flight or ask for a read of the file to see the one of now", fl.Number))
	}
	if fl.Status == "queued" {
		return refuse(ErrNoFile, fmt.Sprintf("Flight %d still waits for a Station of the pipeline's pool to read the file", fl.Number))
	}
	for _, p := range fl.Problems {
		if p.Severity == definition.SeverityError {
			return refuse(ErrNoFile, fmt.Sprintf("the file could not be read for Flight %d: %s", fl.Number, strings.TrimSuffix(p.Message, ".")))
		}
	}
	return refuse(ErrNoFile, fmt.Sprintf("Flight %d ended before a Station had read the file", fl.Number))
}

// hasSteps finds the key steps at the start of a line, or in a mapping written in braces.
var hasSteps = regexp.MustCompile(`(?m)^["']?steps["']?\s*:|[{,]\s*["']?steps["']?\s*:`)

// keepFile keeps the text a Station read for a Flight, each text once for its pipeline, also when it has mistakes in it: that is the file a
// person wants to see. A text that names no steps is no pipeline file at all, but some other file the path leads to, and is not kept.
func keepFile(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, text string) error {
	if !hasSteps.MatchString(text) {
		return nil
	}
	id, err := keepText(ctx, u, fl.PipelineID, text)
	if err != nil {
		return err
	}
	_, err = pipelinesdb.New(u.Tx()).SetFlightFile(ctx, pipelinesdb.SetFlightFileParams{OrgID: u.Organization(), ID: fl.ID, FileID: id, ReadAt: u.Now()})
	return err
}

// keepText keeps a text a Station read for a pipeline and gives its id, the one it had when the text was read before.
func keepText(ctx context.Context, u *work.Unit, pipeline uuid.UUID, text string) (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	sum := sha256.Sum256([]byte(text))
	id, err = pipelinesdb.New(u.Tx()).KeepDefinitionFile(ctx, pipelinesdb.KeepDefinitionFileParams{
		OrgID: u.Organization(), ID: id, PipelineID: pipeline, Sha256: sum[:], Body: []byte(text),
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("keeping the file of a pipeline: %w", err)
	}
	return id, nil
}

// Checked is what the planner makes of the file: of its text as Check does, of a normalized definition the graph it gives.
func (r ReadFile) Checked(ctx context.Context) (Checked, error) {
	if r.Form == FormFile {
		return Check(ctx, r.Text, r.Pipeline.DefinitionPath, r.Pipeline.Name)
	}
	def, err := definition.Decode(r.normalized)
	if err != nil {
		return Checked{}, fmt.Errorf("the definition of a Flight: %w", err)
	}
	p, err := plan.Manual(def)
	if err != nil {
		return Checked{}, err
	}
	out := Checked{Valid: true, Name: def.Name, StartsOn: startsOn(def)}
	out.Steps, out.Stages = graphOf(p)
	return out, nil
}
