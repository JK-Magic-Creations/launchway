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
	// Flight is the Flight it was read for: its ref, its commit and its number.
	Flight Flight
	Form   string
	Text   string
	// ReadAt is when the Station had read it, nil when that was not kept.
	ReadAt *time.Time
	// normalized is the definition of a file whose text was not kept.
	normalized []byte
}

// FileOf reads the file of the live pipeline with the name given: the one of the Flight with the number when it is not zero, else of the
// newest Flight at the ref whose file was read. With neither it is the default branch's, and when no Flight of that has one, any ref's.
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
	refs := []string{strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/tags/")}
	if ref == "" {
		refs = []string{pr.DefaultBranch, ""}
	} else if err = validRef(refs[0]); err != nil {
		return ReadFile{}, err
	}
	db := pipelinesdb.New(u.Tx())
	for _, at := range refs {
		id, nerr := db.NewestFlightWithFile(ctx, pipelinesdb.NewestFlightWithFileParams{OrgID: u.Organization(), PipelineID: pr.ID, WindowSize: FileWindow, Ref: at})
		if tenancy.IsNoRows(nerr) {
			continue
		}
		if nerr != nil {
			return ReadFile{}, nerr
		}
		fl, gerr := f.GetFlight(ctx, u, id)
		if gerr != nil {
			return ReadFile{}, gerr
		}
		return f.fileOfFlight(ctx, u, pr, fl)
	}
	return ReadFile{}, f.whyNoFile(ctx, u, pr, refs[len(refs)-1])
}

// fileOfFlight is the file of a Flight: its text, or its normalized definition when the text was not kept.
func (*Flights) fileOfFlight(ctx context.Context, u *work.Unit, pr Pipeline, fl Flight) (ReadFile, error) {
	out := ReadFile{Pipeline: pr, Flight: fl, ReadAt: fl.FileReadAt}
	db := pipelinesdb.New(u.Tx())
	switch {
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
	id, err := pipelinesdb.New(u.Tx()).NewestFlightAt(ctx, pipelinesdb.NewestFlightAtParams{OrgID: u.Organization(), PipelineID: pr.ID, WindowSize: FileWindow, Ref: ref})
	if tenancy.IsNoRows(err) {
		if ref == "" {
			return refuse(ErrNoFile, "no Station has read the file of this pipeline yet: it is read when a Flight starts")
		}
		return refuse(ErrNoFile, fmt.Sprintf("no Station has read the file of this pipeline at %q yet: it is read when a Flight starts there", ref))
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

// whyUnread says why a Flight has no file: a Station has not read it yet, or could not, in the words of the Flight's own problem.
func whyUnread(fl Flight) error {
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
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	db, sum := pipelinesdb.New(u.Tx()), sha256.Sum256([]byte(text))
	if id, err = db.KeepDefinitionFile(ctx, pipelinesdb.KeepDefinitionFileParams{
		OrgID: u.Organization(), ID: id, PipelineID: fl.PipelineID, Sha256: sum[:], Body: []byte(text),
	}); err != nil {
		return fmt.Errorf("keeping the file of a Flight: %w", err)
	}
	_, err = db.SetFlightFile(ctx, pipelinesdb.SetFlightFileParams{OrgID: u.Organization(), ID: fl.ID, FileID: id})
	return err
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
