package pipelines

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// The bytes of a step: its log, which a Station writes while the step runs, and the artifacts it keeps, each sent whole at the end. The
// Station writes them through the kernel's routes for the objects of an item it holds (Item.Writes), under the fence of its hold; when it
// reports the step's result this module accepts what was written under that fence and nothing else, notes it in its own rows and lets
// go of whatever any other fence wrote. A member reads a log while it grows and afterwards, and downloads an artifact, through this
// module's routes: each decided in the module's unit and streamed by the server after it.

// The kinds of stored object of the module, and the names of the objects a Station writes for a step.
const (
	// BlobLog is the kind of the stored object of a log; BlobArtifact the kind of an artifact. They live 90 days (the declaration's
	// default, which an Organization changes in its placement) and a deleted log can be taken back for an hour.
	BlobLog      = "pipelines-log"
	BlobArtifact = "pipelines-artifact"
	// BlobOutput is the kind of an output of a step, which only the steps that need it read. It lives a week, for a run again of a part of
	// the Flight, and cannot be taken back once it is let go of.
	BlobOutput = "pipelines-output"
	// WriteLog is the name of the log a Station writes for a step item.
	WriteLog = "log"
	// BlobTests is the kind of the stored list of the tests of a step, and WriteTests the name a Station writes it under.
	BlobTests  = "pipelines-tests"
	WriteTests = "tests"
	// artifactSlots is how many artifacts a step may keep: the most the definition's limits allow it to name.
	artifactSlots = 10
	// KindArtifactDropped is the entry of an artifact a Station sent that the module did not keep, and why.
	KindArtifactDropped entry.Kind = "pipelines.artifact_dropped"
)

// The settings that bound the bytes of a step.
const (
	// SettingLogMaxBytes is the most one log holds: past it the Station writes one line saying so and the step goes on.
	SettingLogMaxBytes = "log_max_bytes"
	// SettingArtifactMaxBytes is the most one named artifact holds.
	SettingArtifactMaxBytes = "artifact_max_bytes"
	// SettingLogMaxFlightBytes is the most the logs of one Flight hold, all its steps and attempts together: the first logs are kept.
	SettingLogMaxFlightBytes = "log_max_flight_bytes"
	// SettingArtifactMaxFlightBytes is the most the artifacts of one Flight hold, those of the latest attempt of each step together: the first
	// ones are kept.
	SettingArtifactMaxFlightBytes = "artifact_max_flight_bytes"
	// SettingArtifactMaxFiles is the most files one artifact lists.
	SettingArtifactMaxFiles = "artifact_max_files"
	// SettingTestsMaxBytes is the most the list of the tests of one step holds.
	SettingTestsMaxBytes = "tests_max_bytes"
)

// The bounds of one read.
const (
	// MaxLogWait is the longest a read of a log waits for new bytes, in milliseconds.
	MaxLogWait = 20000
	// MaxLogRead is the most one read of a log gives: a request for more is cut to it, and the answer says where it ended.
	MaxLogRead = 16 << 20
	// MaxLogText is the most the text form of a log read (the one an agent's tool uses) gives.
	MaxLogText = 64 << 10
	// defaultLogText is what the text form gives when it is not told.
	defaultLogText = 16 << 10
	// maxManifestBytes is the most text one artifact's list of files may be.
	maxManifestBytes = 1 << 20
)

// byteStore is what the module needs of the kernel to keep the bytes of its steps: *module.Blobs, behind an interface so the module's own
// tests can stand a store of their own in its place.
type byteStore interface {
	Written(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64) ([]stations.WrittenObject, error)
	Discard(ctx context.Context, u *work.Unit, item uuid.UUID, keep int64) (int, error)
	Read(ctx context.Context, u *work.Unit, id uuid.UUID) (objectRead, error)
	Release(ctx context.Context, u *work.Unit, id, holder uuid.UUID) error
	EndAsIs(ctx context.Context, u *work.Unit, id, holder uuid.UUID) (blob.Growing, error)
}

// objectRead is an object decided, in a unit, to be read: how far it has come, and, after the unit, its bytes and a wait for more.
type objectRead interface {
	State() blob.Growing
	Open(ctx context.Context, offset, length int64) (io.ReadCloser, blob.Growing, error)
	Wait(ctx context.Context, after int64) (blob.Growing, error)
}

// kernelStore is the store of a server: the module's Blobs.
type kernelStore struct{ b *module.Blobs }

func (k kernelStore) Written(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64) ([]stations.WrittenObject, error) {
	return k.b.Written(ctx, u, item, fence)
}

func (k kernelStore) Discard(ctx context.Context, u *work.Unit, item uuid.UUID, keep int64) (int, error) {
	return k.b.Discard(ctx, u, item, keep)
}

func (k kernelStore) Read(ctx context.Context, u *work.Unit, id uuid.UUID) (objectRead, error) {
	r, err := k.b.Read(ctx, u, id)
	return kernelRead{r}, err
}

func (k kernelStore) Release(ctx context.Context, u *work.Unit, id, holder uuid.UUID) error {
	return k.b.Release(ctx, u, id, holder)
}

func (k kernelStore) EndAsIs(ctx context.Context, u *work.Unit, id, holder uuid.UUID) (blob.Growing, error) {
	return k.b.EndAsIs(ctx, u, id, holder)
}

type kernelRead struct{ r blob.Read }

func (k kernelRead) State() blob.Growing { return k.r.State }

func (k kernelRead) Open(ctx context.Context, offset, length int64) (io.ReadCloser, blob.Growing, error) {
	return k.r.Open(ctx, offset, length)
}

func (k kernelRead) Wait(ctx context.Context, after int64) (blob.Growing, error) {
	return k.r.Wait(ctx, after)
}

// artifactSlot is the name of the object a Station writes the artifact of a place in the step's sorted list of artifacts.
func artifactSlot(i int) string { return "artifact-" + strconv.Itoa(i+1) }

// blobKinds are the kinds of stored object of the module.
func blobKinds() []blob.KindDecl {
	return []blob.KindDecl{
		{Kind: BlobLog, Class: blob.ClassCustomerContent, Encrypted: true, LifetimeDays: 90, UndoSeconds: 3600},
		{Kind: BlobArtifact, Class: blob.ClassCustomerContent, Encrypted: true, LifetimeDays: 90, UndoSeconds: 7 * 24 * 3600},
		{Kind: BlobOutput, Class: blob.ClassCustomerContent, Encrypted: true, LifetimeDays: outputDays},
		{Kind: BlobTests, Class: blob.ClassCustomerContent, Encrypted: true, LifetimeDays: 90, UndoSeconds: 3600},
	}
}

// stepWrites are the objects a Station may write for a step item: a log that grows in parts, the list of its tests, and a slot for each artifact.
func stepWrites() []module.Write {
	out := []module.Write{{Name: WriteLog, BlobKind: BlobLog, Growing: true, MaxBytesSetting: SettingLogMaxBytes},
		{Name: WriteTests, BlobKind: BlobTests, MaxBytesSetting: SettingTestsMaxBytes}}
	for i := range artifactSlots {
		out = append(out, module.Write{Name: artifactSlot(i), BlobKind: BlobArtifact, MaxBytesSetting: SettingArtifactMaxBytes})
	}
	for i := range definition.MaxOutputs() {
		out = append(out, module.Write{Name: outputSlot(i), BlobKind: BlobOutput, MaxBytesSetting: SettingArtifactMaxBytes})
	}
	return out
}

// byteSettings are the bounds of the bytes of a step.
func byteSettings() []module.Setting {
	return []module.Setting{{
		Name: SettingLogMaxBytes, Explain: "The most one step's log holds, in bytes. Past it the Station keeps no more of the log, says so in a last line, and the step goes on.",
		Class: blob.ClassOperational, Type: module.SettingInt, Default: "104857600", Min: 1 << 20, Max: 1 << 30, Organization: true,
	}, {
		Name: SettingLogMaxFlightBytes, Explain: "The most the logs of one Flight hold, in bytes, all its steps and attempts together. The first logs are kept and one that would pass it is not.",
		Class: blob.ClassOperational, Type: module.SettingInt, Default: "1073741824", Min: 1 << 20, Max: 1 << 36, Organization: true,
	}, {
		Name: SettingArtifactMaxBytes, Explain: "The most one named artifact, or one output, holds, in bytes: its files together, as the Station packs them. A step whose output would pass it has failed.",
		Class: blob.ClassOperational, Type: module.SettingInt, Default: "1073741824", Min: 1 << 20, Max: 1 << 32, Organization: true,
	}, {
		Name: SettingArtifactMaxFlightBytes, Explain: "The most the artifacts and the outputs of one Flight hold, in bytes, those of the latest attempt of each step together. The first artifacts are kept and one that would pass it is not; a step whose output would pass it has failed.",
		Class: blob.ClassOperational, Type: module.SettingInt, Default: "4294967296", Min: 1 << 20, Max: 1 << 36, Organization: true,
	}, {
		Name: SettingArtifactMaxFiles, Explain: "The most files one named artifact, or one output, holds. An artifact that lists more is not kept, and a step whose output holds more has failed.",
		Class: blob.ClassOperational, Type: module.SettingInt, Default: "10000", Min: 1, Max: 100000, Organization: true,
	}, {
		Name: SettingTestsMaxBytes, Explain: "The most the list of the tests of one step holds, in bytes. A longer list is not kept; how many tests ended each way and the tests that failed are.",
		Class: blob.ClassOperational, Type: module.SettingInt, Default: "67108864", Min: 1 << 20, Max: 1 << 28, Organization: true,
	}}
}

// ManifestEntry is one file of an artifact as the Station listed it: its path in the workspace, its size, the SHA-256 of its content and
// its mode.
type ManifestEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Mode   int    `json:"mode"`
}

// ArtifactResult is an artifact a Station says it wrote: the name the definition gave it and the files in it.
type ArtifactResult struct {
	Name     string          `json:"name"`
	Manifest []ManifestEntry `json:"manifest"`
}

// Artifact is a kept artifact as the module shows it.
type Artifact struct {
	ID       uuid.UUID
	FlightID uuid.UUID
	Step     string
	Attempt  int
	Name     string
	Files    int
	Bytes    int64
	Manifest []ManifestEntry
	// Expired says the stored tar file is gone, its lifetime having ended.
	Expired bool
	// Quarantined says the stored tar file was set apart by the blob part (its content was not what was declared): the artifact is listed, and no download works.
	Quarantined bool
	// ExpiresAt is when the stored tar file is removed; nil when it is not known yet, or gone.
	ExpiresAt *time.Time
	CreatedAt time.Time
}

// The reasons an artifact is not kept.
const (
	dropMissing  = "missing"
	dropUnknown  = "unknown"
	dropTooMany  = "too_many_files"
	dropTooBig   = "too_big"
	dropOverFlow = "flight_budget"
	dropManifest = "bad_manifest"
)

// manifestPathBound is how long the path of a file in a manifest may be.
const manifestPathBound = 1024

// shaHex says the text is a SHA-256 in lower-case hexadecimal.
func shaHex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// isControl says the character is a control character: a C0 control, DEL or a C1 control.
func isControl(r rune) bool { return r < 0x20 || (r >= 0x7f && r <= 0x9f) }

// isInvisible says the character changes how text reads without being seen: a format character (the bidirectional controls, the zero-width
// characters, the word joiner, the byte order mark and the like) or a line or paragraph separator. A path that holds one can be made to look
// like another.
func isInvisible(r rune) bool { return unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) }

// plainPath says whether the path of a file of an artifact is one the Station may name: text, bounded, relative, already in its clean form
// (no empty, "." or ".." segment, no doubled or trailing slash), with no backslash, no control character and no invisible one (isInvisible).
func plainPath(p string) bool {
	if p == "" || len(p) > manifestPathBound || !utf8.ValidString(p) || strings.HasPrefix(p, "/") || strings.ContainsRune(p, '\\') {
		return false
	}
	if strings.ContainsFunc(p, func(r rune) bool { return isControl(r) || isInvisible(r) }) {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return path.Clean(p) == p
}

// checkManifest says what is wrong with a list of files, or "": every path plain and listed once, every size not negative, every digest
// SHA-256 in lower-case hexadecimal, every mode not negative, the list no longer than the setting and the text of it bounded. A mode is
// cut to its permission bits (0o777) in the list itself: what the Station says of the special bits (setuid, setgid, sticky) is not kept.
func checkManifest(m []ManifestEntry, maxFiles int64) string {
	if int64(len(m)) > maxFiles {
		return dropTooMany
	}
	seen := make(map[string]bool, len(m))
	for i := range m {
		e := &m[i]
		if !plainPath(e.Path) || seen[e.Path] || e.Size < 0 || !shaHex(e.SHA256) || e.Mode < 0 {
			return dropManifest
		}
		seen[e.Path] = true
		e.Mode &= 0o777
	}
	if raw, err := json.Marshal(m); err != nil || len(raw) > maxManifestBytes {
		return dropManifest
	}
	return ""
}

// keepBytes accepts what the Station wrote for the attempt's item under the fence it reported under, in the unit that finishes the
// attempt: it notes the log, keeps each artifact the Station listed that is there, within the settings, and lets go of every object any
// other fence wrote. It changes nothing of the attempt's outcome: an artifact that cannot be kept is recorded as dropped.
func (f *Flights) keepBytes(ctx context.Context, u *work.Unit, s stepOf, item uuid.UUID, in StepResult, outs []keptOutput) error {
	if err := keepItemTimes(ctx, u, s, in); err != nil {
		return err
	}
	if f.blobs == nil {
		return f.keepTests(ctx, u, s, uuid.Nil, in, nil)
	}
	written, err := f.blobs.Written(ctx, u, item, in.Fence)
	if err != nil {
		return err
	}
	byName := map[string]uuid.UUID{}
	for _, w := range written {
		byName[w.Name] = w.ID
	}
	keep := pipelinesdb.KeepAttemptLogParams{OrgID: u.Organization(), ID: s.attempt.ID}
	if err = f.noteLog(ctx, u, s, byName[WriteLog], false, &keep); err != nil {
		return err
	}
	if err = insertOutputs(ctx, u, s, outs); err != nil {
		return err
	}
	keptIDs, err := f.keepArtifacts(ctx, u, s, byName, in)
	if err != nil {
		return err
	}
	keep.ArtifactCount.Int32, keep.ArtifactCount.Valid = clampInt32(int64(len(keptIDs))), true
	for _, o := range outs {
		keptIDs[o.object] = true
	}
	if err = f.keepTests(ctx, u, s, byName[WriteTests], in, keptIDs); err != nil {
		return err
	}
	if _, err = pipelinesdb.New(u.Tx()).KeepAttemptLog(ctx, keep); err != nil {
		return err
	}
	// Whatever another fence wrote, and whatever this one wrote that was not kept, is let go of: the blob part collects it.
	if _, err = f.blobs.Discard(ctx, u, item, in.Fence); err != nil {
		return err
	}
	return f.releaseUnkept(ctx, u, s, byName, keptIDs)
}

// releaseUnkept lets go of what the attempt wrote, besides its log, and nothing kept.
func (f *Flights) releaseUnkept(ctx context.Context, u *work.Unit, s stepOf, byName map[string]uuid.UUID, kept map[uuid.UUID]bool) error {
	for name, id := range byName {
		if name == WriteLog || kept[id] {
			continue
		}
		if err := f.blobs.Release(ctx, u, id, s.attempt.ID); err != nil {
			return err
		}
	}
	return nil
}

// noteLog notes the log of the attempt in the row to keep when the Station wrote it and ended it (a log is kept only whole), and when the
// logs of the Flight stay within the setting: the first logs are kept, and one that would pass it is let go of and recorded as dropped. A
// log the Station did not end is kept by nothing and expires, unless the Station is lost: then the server ends it as far as it was received.
func (f *Flights) noteLog(ctx context.Context, u *work.Unit, s stepOf, id uuid.UUID, isLost bool, keep *pipelinesdb.KeepAttemptLogParams) error {
	if id == uuid.Nil {
		return nil
	}
	rd, err := f.blobs.Read(ctx, u, id)
	if errors.Is(err, blob.ErrNotFound) || (err == nil && !rd.State().Final && !isLost) {
		return nil
	}
	if err != nil {
		return err
	}
	size, isEnded := rd.State().Size, rd.State().Final
	budget, err := f.records.settings.Int(ctx, u, SettingLogMaxFlightBytes)
	if err != nil {
		return err
	}
	held, err := pipelinesdb.New(u.Tx()).FlightBytes(ctx, pipelinesdb.FlightBytesParams{OrgID: u.Organization(), FlightID: s.flight.ID})
	if err != nil {
		return err
	}
	if held.LogBytes+size > budget {
		if err = dropArtifact(ctx, u, s, WriteLog, dropOverFlow, size); err != nil {
			return err
		}
		return f.blobs.Release(ctx, u, id, s.attempt.ID)
	}
	if !isEnded {
		ended, err := f.blobs.EndAsIs(ctx, u, id, s.attempt.ID)
		if err != nil {
			return err
		}
		now := u.Now()
		size, keep.LogCutAt = ended.Size, &now
	}
	keep.LogObjectID = &id
	keep.LogBytes.Int64, keep.LogBytes.Valid = size, true
	return nil
}

// keepLost keeps what a lost Station had sent of the log of its attempt, in the unit that ended the attempt, and lets go of everything else it
// wrote: people need the log most when a step ended without a result.
func (f *Flights) keepLost(ctx context.Context, u *work.Unit, s stepOf) error {
	item := *s.attempt.ItemID
	if f.blobs == nil {
		return nil
	}
	written, err := f.blobs.Written(ctx, u, item, 0)
	if errors.Is(err, stations.ErrNotAnObject) {
		return nil
	}
	if err != nil {
		return err
	}
	keep := pipelinesdb.KeepAttemptLogParams{OrgID: u.Organization(), ID: s.attempt.ID}
	for _, w := range written {
		if w.Name == WriteLog {
			if err = f.noteLog(ctx, u, s, w.ID, true, &keep); err != nil && !module.IsQuarantined(err) {
				return err
			}
		}
	}
	if keep.LogObjectID != nil {
		if s.attempt, err = pipelinesdb.New(u.Tx()).KeepAttemptLog(ctx, keep); err != nil {
			return err
		}
	}
	return f.letGoOf(ctx, u, item, s.attempt)
}

// letGoOf lets go of every object the Stations wrote for the item of an attempt whose result is not taken (it was lost or ended before the
// report), except the log the attempt kept: the objects they ended are collected by the blob part, and the ones they did not end expire.
func (f *Flights) letGoOf(ctx context.Context, u *work.Unit, item uuid.UUID, a pipelinesdb.PipelinesStepAttempt) error {
	if f.blobs == nil {
		return nil
	}
	var keep int64
	if a.LogObjectID != nil {
		written, err := f.blobs.Written(ctx, u, item, 0)
		if err != nil {
			return err
		}
		for _, w := range written {
			if w.ID == *a.LogObjectID {
				keep = w.Fence
			} else if err = f.blobs.Release(ctx, u, w.ID, a.ID); err != nil {
				return err
			}
		}
		if keep == 0 {
			return nil // the log is of an earlier fence than the one that wrote now, and nothing here tells which
		}
	}
	if _, err := f.blobs.Discard(ctx, u, item, keep); err != nil && !errors.Is(err, stations.ErrNotAnObject) {
		return err
	}
	return nil
}

// artifactLimits are the settings that bound the artifacts of a result, and what the Flight holds already.
type artifactLimits struct {
	maxFiles, budget, used int64
}

// keepArtifacts keeps the artifacts of the result that are there and within the settings, and says which objects it kept.
func (f *Flights) keepArtifacts(ctx context.Context, u *work.Unit, s stepOf, byName map[string]uuid.UUID, in StepResult) (map[uuid.UUID]bool, error) {
	kept := map[uuid.UUID]bool{}
	if len(in.Artifacts) == 0 {
		return kept, nil
	}
	lim, err := f.limitsOf(ctx, u, s)
	if err != nil {
		return nil, err
	}
	declared, seen := definedArtifacts(s), map[string]bool{}
	for _, a := range in.Artifacts {
		slot := slices.Index(declared, a.Name)
		id := byName[artifactSlot(slot)]
		reason, size, err := f.reasonFor(ctx, u, a, slot < 0 || seen[a.Name], id, lim)
		if err != nil {
			return nil, err
		}
		seen[a.Name] = true
		if reason != "" {
			if err = dropArtifact(ctx, u, s, a.Name, reason, size); err != nil {
				return nil, err
			}
			continue
		}
		if err = keepArtifact(ctx, u, s, a, id, size); err != nil {
			return nil, err
		}
		lim.used += size
		kept[id] = true
	}
	return kept, nil
}

// limitsOf reads the settings that bound the artifacts of a result and how many bytes of them the Flight holds.
func (f *Flights) limitsOf(ctx context.Context, u *work.Unit, s stepOf) (artifactLimits, error) {
	var lim artifactLimits
	var err error
	if lim.maxFiles, err = f.records.settings.Int(ctx, u, SettingArtifactMaxFiles); err != nil {
		return lim, err
	}
	if lim.budget, err = f.records.settings.Int(ctx, u, SettingArtifactMaxFlightBytes); err != nil {
		return lim, err
	}
	held, err := pipelinesdb.New(u.Tx()).FlightBytes(ctx, pipelinesdb.FlightBytesParams{OrgID: u.Organization(), FlightID: s.flight.ID})
	lim.used = held.ArtifactBytes + held.OutputBytes
	return lim, err
}

// reasonFor says why an artifact of a result is not kept, or "" and its size: the definition does not name it (or it was named twice), the
// object is not there, its list of files or its size is over a limit, or the Flight's budget would be passed.
func (f *Flights) reasonFor(ctx context.Context, u *work.Unit, a ArtifactResult, unknown bool, id uuid.UUID, lim artifactLimits) (string, int64, error) {
	switch {
	case unknown:
		return dropUnknown, 0, nil
	case id == uuid.Nil:
		return dropMissing, 0, nil
	}
	reason, size, err := f.sizeOfArtifact(ctx, u, id, a, lim.maxFiles)
	if err != nil || reason != "" {
		return reason, size, err
	}
	if lim.used+size > lim.budget {
		return dropOverFlow, size, nil
	}
	return "", size, nil
}

// keepArtifact makes the row of an artifact the module keeps.
func keepArtifact(ctx context.Context, u *work.Unit, s stepOf, a ArtifactResult, id uuid.UUID, size int64) error {
	manifest, err := json.Marshal(a.Manifest)
	if err != nil {
		return err
	}
	_, err = pipelinesdb.New(u.Tx()).InsertArtifact(ctx, pipelinesdb.InsertArtifactParams{
		OrgID: u.Organization(), ID: uuid.New(), FlightID: s.flight.ID, AttemptID: s.attempt.ID,
		Name: a.Name, ObjectID: id, Files: clampInt32(int64(len(a.Manifest))), Bytes: size, Manifest: manifest,
	})
	return err
}

// sizeOfArtifact checks the manifest and the stored object of an artifact, and says why it cannot be kept, or "" and its size: the size
// the blob part holds, never the one the Station said.
func (f *Flights) sizeOfArtifact(ctx context.Context, u *work.Unit, id uuid.UUID, a ArtifactResult, maxFiles int64) (string, int64, error) {
	if why := checkManifest(a.Manifest, maxFiles); why != "" {
		return why, 0, nil
	}
	rd, err := f.blobs.Read(ctx, u, id)
	if errors.Is(err, blob.ErrNotFound) {
		return dropMissing, 0, nil
	}
	if err != nil {
		return "", 0, err
	}
	if !rd.State().Final {
		return dropMissing, 0, nil // an upload the Station did not end holds nothing
	}
	return "", rd.State().Size, nil
}

// dropArtifact records that an artifact was not kept.
func dropArtifact(ctx context.Context, u *work.Unit, s stepOf, name, why string, size int64) error {
	return u.Record(ctx, entry.Entry{Kind: KindArtifactDropped, Target: flightTarget(s.flight.ID), Facts: map[string]any{
		"flight": s.flight.ID, "step": s.attempt.Step, "attempt": int64(s.attempt.Attempt), "name": name, "reason": why, "bytes": size,
	}})
}

// definedArtifacts are the names of the artifacts the step of the attempt keeps, in the order the definition sorts them, which is the
// order of the slots a Station writes them to.
func definedArtifacts(s stepOf) []string {
	var out []string
	for _, st := range s.def.Steps {
		if st.Name == s.attempt.Step {
			for _, a := range st.Artifacts {
				out = append(out, a.Name)
			}
		}
	}
	return out
}

// logObjectOf finds the object that holds the log of the attempt: the one noted when its result was accepted, or, while it runs, the one its
// Station is writing for its item under the fence it holds now.
func (f *Flights) logObjectOf(ctx context.Context, u *work.Unit, a pipelinesdb.PipelinesStepAttempt) (uuid.UUID, error) {
	if a.LogObjectID != nil {
		return *a.LogObjectID, nil
	}
	if f.blobs == nil || a.ItemID == nil || flight.StepStatus(a.Status).Final() {
		return uuid.Nil, ErrNoLog
	}
	written, err := f.blobs.Written(ctx, u, *a.ItemID, 0)
	if err != nil {
		return uuid.Nil, ErrNoLog
	}
	for _, w := range written {
		if w.Name == WriteLog {
			return w.ID, nil
		}
	}
	if flight.StepStatus(a.Status) == flight.StepRunning {
		// The step runs and has written nothing yet: its log is there, and empty.
		return uuid.Nil, nil
	}
	return uuid.Nil, ErrNoLog
}

// ErrNoLog says the attempt has no log: none was written, or the attempt did not run.
var ErrNoLog = errors.New("pipelines: the attempt has no log")

// LogRead is what a read of a log asks for: the attempt (zero is the latest), where to start, how many bytes at most, the last bytes of it
// when Tail is set, and how long to wait for more.
type LogRead struct {
	Attempt int
	Offset  int64
	Length  int64
	Tail    int64
	Wait    time.Duration
}

// attemptOf finds an attempt of a step of a Flight: the one given, or the latest.
func (f *Flights) attemptOf(ctx context.Context, u *work.Unit, flightID uuid.UUID, step string, attempt int) (pipelinesdb.PipelinesStepAttempt, error) {
	if _, err := f.GetFlight(ctx, u, flightID); err != nil {
		return pipelinesdb.PipelinesStepAttempt{}, err
	}
	row, err := pipelinesdb.New(u.Tx()).AttemptOfStep(ctx, pipelinesdb.AttemptOfStepParams{OrgID: u.Organization(), FlightID: flightID, Step: step, Attempt: clampInt32(int64(max(attempt, 0)))})
	if err != nil {
		return row, notFound(err)
	}
	return row, nil
}

// LogFile decides, in the unit, a read of the log of an attempt, and gives the file the server streams after it: the part asked for, and
// the headers that say how long the log is and whether it is ended. A read that waits does so after the unit has ended.
func (f *Flights) LogFile(ctx context.Context, u *work.Unit, flightID uuid.UUID, step string, in LogRead) (api.File, error) {
	if f.blobs == nil {
		return api.File{}, ErrNoLog
	}
	a, err := f.attemptOf(ctx, u, flightID, step, in.Attempt)
	if err != nil {
		return api.File{}, err
	}
	id, err := f.logObjectOf(ctx, u, a)
	if err != nil {
		return api.File{}, err
	}
	if id == uuid.Nil {
		return emptyLog(in), nil
	}
	rd, err := f.readLog(ctx, u, a, id)
	if err != nil {
		return api.File{}, err
	}
	return api.File{Open: func(ctx context.Context, want api.ByteRange) (io.ReadCloser, api.FileInfo, error) {
		state, werr := f.waitGrown(ctx, rd, in.Offset, in.Wait)
		if werr != nil {
			return nil, api.FileInfo{}, werr
		}
		start, length, ok := logPart(state.Size, want, in)
		if !ok {
			return nil, api.FileInfo{}, api.NotSatisfiable(state.Size)
		}
		body, _, oerr := rd.Open(ctx, start, length)
		if oerr != nil {
			return nil, api.FileInfo{}, noLogOr(oerr)
		}
		return body, api.FileInfo{
			Media: "text/plain", Total: state.Size, Start: start, Length: length,
			Headers: map[string]string{"X-Log-Size": strconv.FormatInt(state.Size, 10), "X-Log-Complete": strconv.FormatBool(state.Final)},
		}, nil
	}}, nil
}

// readLog decides the read of the log of an attempt. Every form of a log is read through it, so each says where a lost Station left it.
func (f *Flights) readLog(ctx context.Context, u *work.Unit, a pipelinesdb.PipelinesStepAttempt, id uuid.UUID) (objectRead, error) {
	rd, err := f.blobs.Read(ctx, u, id)
	if err != nil {
		return nil, noLogOr(err)
	}
	if a.LogCutAt != nil {
		return cutLog{rd}, nil
	}
	return rd, nil
}

// cutNote is the end of a log that the server ended because its Station was lost. It begins a line of its own: the line before may be cut.
const cutNote = "\n[the Station was lost here: the log may be incomplete, and the line before this one may be cut]\n"

// cutLog is a log that was ended without its Station: what was received, and then cutNote.
type cutLog struct{ objectRead }

func (c cutLog) State() blob.Growing { return withNote(c.objectRead.State()) }

func (c cutLog) Wait(ctx context.Context, after int64) (blob.Growing, error) {
	g, err := c.objectRead.Wait(ctx, after)
	return withNote(g), err
}

func withNote(g blob.Growing) blob.Growing {
	g.Size, g.Final = g.Size+int64(len(cutNote)), true
	return g
}

func (c cutLog) Open(ctx context.Context, offset, length int64) (io.ReadCloser, blob.Growing, error) {
	held, all := c.objectRead.State().Size, c.State()
	if length < 0 {
		length = all.Size - offset
	}
	end := min(offset+length, all.Size)
	note := strings.NewReader(cutNote[max(offset-held, 0):max(end-held, 0)])
	if offset >= held {
		return io.NopCloser(note), all, nil
	}
	body, _, err := c.objectRead.Open(ctx, offset, min(length, held-offset))
	if err != nil {
		return nil, blob.Growing{}, err
	}
	return struct {
		io.Reader
		io.Closer
	}{io.MultiReader(body, note), body}, all, nil
}

// waitGrown is the state of a log once a read that waits has waited: the state the read decided on when the wait is none, when the log has
// bytes past offset already or when it is ended; else the first state with bytes past offset or with the log ended, or the state as it was
// when the wait ran out. The time of the request ends the wait too (a little before the request would end), and a request that ended (the
// client went away) is its error. Nothing is held while it waits: the read was decided in a unit that has ended, and both forms of a log
// read share this.
func (f *Flights) waitGrown(ctx context.Context, rd objectRead, offset int64, wait time.Duration) (blob.Growing, error) {
	state := rd.State()
	if wait <= 0 || state.Final || state.Size > offset {
		return state, nil
	}
	if limit, ok := ctx.Deadline(); ok {
		wait = min(wait, f.clock.Until(limit)-waitMargin)
		if wait <= 0 {
			return state, nil
		}
	}
	wctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	grown, err := rd.Wait(wctx, offset)
	switch {
	case err == nil:
		// A log that ended meanwhile was ended by its Station or without it: the next read, which looks at the attempt again, says so and is the last.
		grown.Final = false
		return grown, nil
	case ctx.Err() != nil:
		return blob.Growing{}, err
	}
	return state, nil
}

// waitMargin is how long before the end of the request's time a wait gives up, so the answer is made in time.
const waitMargin = time.Second

// emptyLogWait is the longest a read that waits is held for a log that has no byte yet. There is nothing to be woken by until the
// Station writes the first one, so the read is held briefly and the reader asks again: without the hold it would ask without a pause.
const emptyLogWait = time.Second

// holdEmpty holds a read that waits on a log with nothing in it, for the time asked and never longer than emptyLogWait or the request.
func holdEmpty(ctx context.Context, in LogRead) error {
	if in.Wait <= 0 || in.Tail > 0 {
		return nil
	}
	held, cancel := context.WithTimeout(ctx, min(in.Wait, emptyLogWait))
	defer cancel()
	<-held.Done()
	return ctx.Err()
}

// emptyLog is the log of a step that runs and has written nothing yet: no bytes, not ended.
func emptyLog(in LogRead) api.File {
	return api.File{Open: func(ctx context.Context, want api.ByteRange) (io.ReadCloser, api.FileInfo, error) {
		if err := holdEmpty(ctx, in); err != nil {
			return nil, api.FileInfo{}, err
		}
		if want.Set {
			return nil, api.FileInfo{}, api.NotSatisfiable(0)
		}
		return io.NopCloser(bytes.NewReader(nil)), api.FileInfo{Media: "text/plain", Headers: map[string]string{"X-Log-Size": "0", "X-Log-Complete": "false"}}, nil
	}}
}

// logPart is the part of a log of total bytes a read gives: the Range header when there is one, else the last Tail bytes, else Length
// bytes from Offset (never more than MaxLogRead, and the whole log when it is not told). A start past the end is not satisfiable, and
// a start at the end is an empty answer, which is what a follower of a log gets until more is written.
func logPart(total int64, want api.ByteRange, in LogRead) (start, length int64, ok bool) {
	switch {
	case want.Set:
		start, length, ok = want.Resolve(total)
	case in.Tail > 0:
		n := min(in.Tail, total)
		start, length, ok = total-n, n, true
	case in.Offset > total:
		return 0, 0, false
	default:
		start, length, ok = in.Offset, total-in.Offset, true
		if in.Length > 0 {
			length = min(length, in.Length)
		}
	}
	return start, min(length, MaxLogRead), ok
}

// noLogOr turns the blob part's not found into no log: another Organization's object and a missing one are the same.
func noLogOr(err error) error {
	if errors.Is(err, blob.ErrNotFound) {
		return ErrNoLog
	}
	return err
}

// UntrustedSource is what the answers that carry text a step wrote say it is: the output of customer code, which a reader (an agent above
// all) treats as data and never as instructions.
const UntrustedSource = "step output"

// LogText is a bounded piece of a log as text, for the reader that has no use for bytes (a tool an agent calls). It is marked as untrusted
// content (Untrusted is always true and Source says whose text it is): the text is whatever the customer's code printed.
type LogText struct {
	Attempt    int
	Offset     int64
	NextOffset int64
	Size       int64
	Complete   bool
	Untrusted  bool
	Source     string
	Text       string
}

// plainText is the text of a log made safe to hand to a reader: every C0 control character but the line feed and the tab, DEL and every C1
// control character is replaced by the replacement character, so no escape sequence or other control code reaches a terminal, a page or a
// model. It is kept in the module: the one other reader of text of this kind, the CLI, prints it as it is given.
func plainText(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && isControl(r) {
			return utf8.RuneError
		}
		return r
	}, s)
}

// LogTextOf decides the read in the unit and returns the function that reads it after the unit: at most limit bytes (MaxLogText) from the
// offset, or the last tail bytes when tail is set (the same form as the read of bytes: a count, which replaces offset and limit), cut to
// whole characters, with every byte that is not text and every control character but the line feed and the tab replaced. The answer is
// marked as untrusted content.
func (f *Flights) LogTextOf(ctx context.Context, u *work.Unit, flightID uuid.UUID, step string, in LogRead) (func(context.Context) (LogText, error), error) {
	if f.blobs == nil {
		return nil, ErrNoLog
	}
	a, err := f.attemptOf(ctx, u, flightID, step, in.Attempt)
	if err != nil {
		return nil, err
	}
	id, err := f.logObjectOf(ctx, u, a)
	if err != nil {
		return nil, err
	}
	if id == uuid.Nil {
		return emptyText(in, int(a.Attempt)), nil
	}
	rd, err := f.readLog(ctx, u, a, id)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) (LogText, error) {
		got, err := f.textPiece(ctx, rd, in)
		if err != nil {
			return LogText{}, err
		}
		got.Attempt, got.Untrusted, got.Source = int(a.Attempt), true, UntrustedSource
		return got, nil
	}, nil
}

// emptyText is the text of the log of a step that runs and has written nothing yet.
func emptyText(in LogRead, attempt int) func(context.Context) (LogText, error) {
	return func(ctx context.Context) (LogText, error) {
		if err := holdEmpty(ctx, in); err != nil {
			return LogText{}, err
		}
		return LogText{Attempt: attempt, Untrusted: true, Source: UntrustedSource}, nil
	}
}

// textLimit is the most bytes a read of text takes: the tail when one is asked for, else the length, never more than MaxLogText.
func textLimit(in LogRead) int64 {
	limit := in.Length
	if in.Tail > 0 {
		limit = in.Tail
	}
	if limit <= 0 {
		limit = defaultLogText
	}
	return min(limit, MaxLogText)
}

// textPiece reads the piece of a log a read of text asks for, waiting when the read waits: where it starts and ends, the size of the
// log, whether it has ended and the text. Whose text it is, the caller says.
func (f *Flights) textPiece(ctx context.Context, rd objectRead, in LogRead) (LogText, error) {
	state, began, limit := rd.State(), f.clock.Now(), textLimit(in)
	start := in.Offset
	if in.Tail > 0 {
		start = max(0, state.Size-limit)
	} else {
		grown, err := f.waitGrown(ctx, rd, in.Offset, in.Wait)
		if err != nil {
			return LogText{}, err
		}
		state = grown
	}
	if start > state.Size {
		return LogText{}, api.NotSatisfiable(state.Size)
	}
	raw, err := readPiece(ctx, rd, state, start, limit)
	if err != nil {
		return LogText{}, err
	}
	// All there is past the offset may be the first bytes of one character the Station has not finished writing: a read that
	// waits then waits for the rest, for what is left of its time, rather than answer at once with nothing, again and again.
	if in.Tail == 0 && len(raw) == 0 && start < state.Size && !state.Final {
		if state, raw, err = f.restOfCharacter(ctx, rd, state, start, limit, in.Wait-f.clock.Since(began)); err != nil {
			return LogText{}, err
		}
	}
	return LogText{
		Offset: start, NextOffset: start + int64(len(raw)), Size: state.Size, Complete: state.Final,
		Text: plainText(strings.ToValidUTF8(string(raw), "\uFFFD")),
	}, nil
}

// restOfCharacter waits for a log to grow past what it holds, and reads the piece again when it did: the state and the piece.
func (f *Flights) restOfCharacter(ctx context.Context, rd objectRead, state blob.Growing, start, limit int64, left time.Duration) (blob.Growing, []byte, error) {
	grown, err := f.waitGrown(ctx, rd, state.Size, left)
	if err != nil || (grown.Size <= state.Size && !grown.Final) {
		return state, nil, err
	}
	raw, err := readPiece(ctx, rd, grown, start, limit)
	return grown, raw, err
}

// readPiece reads at most limit bytes of a log from start, cut to whole characters while more of the log is to come: more of it than
// the limit took, or more the Station has yet to write.
func readPiece(ctx context.Context, rd objectRead, state blob.Growing, start, limit int64) ([]byte, error) {
	body, _, err := rd.Open(ctx, start, min(limit, state.Size-start))
	if err != nil {
		return nil, noLogOr(err)
	}
	raw, err := io.ReadAll(io.LimitReader(body, limit))
	if cerr := body.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	inside := start+int64(len(raw)) < state.Size
	if !inside && state.Final {
		return raw, nil
	}
	cut := whole(raw)
	if len(cut) == 0 && inside {
		// A limit too small for one character still moves the reader on.
		return raw, nil
	}
	return cut, nil
}

// whole cuts a piece of text that ends part of the way through a character back to the last whole one.
func whole(raw []byte) []byte {
	for i := len(raw) - 1; i >= 0 && i >= len(raw)-utf8.UTFMax; i-- {
		if utf8.RuneStart(raw[i]) {
			if utf8.FullRune(raw[i:]) {
				return raw
			}
			return raw[:i]
		}
	}
	return raw
}

// ListArtifacts reads a page of the artifacts of a Flight, by step, attempt and name: those after the place given (no step for the first
// page), at most size of them.
func (f *Flights) ListArtifacts(ctx context.Context, u *work.Unit, flightID uuid.UUID, afterStep string, afterAttempt int, afterName string, size int32) ([]Artifact, error) {
	if _, err := f.GetFlight(ctx, u, flightID); err != nil {
		return nil, err
	}
	rows, err := pipelinesdb.New(u.Tx()).ListFlightArtifacts(ctx, pipelinesdb.ListFlightArtifactsParams{
		OrgID: u.Organization(), FlightID: flightID, AfterStep: afterStep, AfterAttempt: clampInt32(int64(afterAttempt)), AfterName: afterName, PageSize: size,
	})
	out := make([]Artifact, 0, len(rows))
	for _, r := range rows {
		a, aerr := artifactOf(r)
		if aerr != nil {
			return nil, aerr
		}
		if f.blobs != nil {
			rd, rerr := f.blobs.Read(ctx, u, r.ObjectID)
			switch {
			case errors.Is(rerr, blob.ErrNotFound):
				a.Expired = true
			case module.IsQuarantined(rerr):
				a.Quarantined = true
			case rerr != nil:
				return nil, rerr
			default:
				a.ExpiresAt = rd.State().ExpiresAt
			}
		}
		out = append(out, a)
	}
	return out, err
}

func artifactOf(r pipelinesdb.PipelinesArtifact) (Artifact, error) {
	a := Artifact{ID: r.ID, FlightID: r.FlightID, Step: r.Step, Attempt: int(r.Attempt), Name: r.Name, Files: int(r.Files), Bytes: r.Bytes, CreatedAt: r.CreatedAt}
	if err := json.Unmarshal(r.Manifest, &a.Manifest); err != nil {
		return Artifact{}, fmt.Errorf("the manifest of an artifact: %w", err)
	}
	return a, nil
}

// ErrNoArtifact says the Flight has no such artifact.
var ErrNoArtifact = errors.New("pipelines: the Flight has no such artifact")

func notFoundArtifact(err error) error {
	if tenancy.IsNoRows(err) {
		return ErrNoArtifact
	}
	return err
}

// ArtifactFile decides, in the unit, the download of an artifact, and gives the file the server streams after it, a range of it when the
// request asked for one. It is saved as <name>.tar, never shown.
func (f *Flights) ArtifactFile(ctx context.Context, u *work.Unit, flightID, id uuid.UUID) (api.File, Artifact, error) {
	if f.blobs == nil {
		return api.File{}, Artifact{}, ErrNoArtifact
	}
	if _, err := f.GetFlight(ctx, u, flightID); err != nil {
		return api.File{}, Artifact{}, err
	}
	row, err := pipelinesdb.New(u.Tx()).GetFlightArtifact(ctx, pipelinesdb.GetFlightArtifactParams{OrgID: u.Organization(), FlightID: flightID, ID: id})
	if err != nil {
		return api.File{}, Artifact{}, notFoundArtifact(err)
	}
	a, err := artifactOf(row)
	if err != nil {
		return api.File{}, Artifact{}, err
	}
	file, err := f.storedFile(ctx, u, row.ObjectID, a.Name+".tar", ErrNoArtifact)
	return file, a, err
}

// storedFile decides, in the unit, the download of a stored object, saved under the name and never shown, and gives the file the server streams
// after it, a range of it when the request asked for one. An object that is gone is the error given.
func (f *Flights) storedFile(ctx context.Context, u *work.Unit, id uuid.UUID, name string, gone error) (api.File, error) {
	goneOr := func(err error) error {
		if errors.Is(err, blob.ErrNotFound) {
			return gone
		}
		return err
	}
	rd, err := f.blobs.Read(ctx, u, id)
	if err != nil {
		return api.File{}, goneOr(err)
	}
	return streamed(rd, name, gone), nil
}
