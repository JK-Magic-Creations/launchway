package role

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
)

// The marker is the root's own identity: a small file the server's start compares with the database's record of the root (see
// kernel/data/storageid). It is written once, with the file and the directory flushed, and replaced only by an operator's adopt.
const (
	markerFile = ".storage-id"
	markerMax  = 4096
	// occupiedScan bounds how many directories Occupied opens: it asks whether one repository exists, and a root with more than this
	// many empty directories before the first repository is taken to be occupied.
	occupiedScan = 4096
)

// ErrMarkerExists is a marker written over a marker.
var ErrMarkerExists = errors.New("role: the root already has a marker")

// ReadMarker returns the bytes of the root's marker, and false when it has none.
func (s *Storage) ReadMarker() ([]byte, bool, error) {
	f, err := s.dirs.Open(markerFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("role: read the root's marker: %w", err)
	}
	b, rerr := io.ReadAll(io.LimitReader(f, markerMax+1))
	if cerr := f.Close(); rerr == nil {
		rerr = cerr
	}
	switch {
	case rerr != nil:
		return nil, false, fmt.Errorf("role: read the root's marker: %w", rerr)
	case len(b) > markerMax:
		return nil, false, fmt.Errorf("role: the root's marker is longer than %d bytes", markerMax)
	}
	return b, true, nil
}

// WriteMarker writes the marker of a root that has none.
func (s *Storage) WriteMarker(content []byte) error {
	if _, ok, err := s.ReadMarker(); err != nil || ok {
		if err == nil {
			err = ErrMarkerExists
		}
		return err
	}
	return s.putMarker(content)
}

// ReplaceMarker writes the marker over the one the root has: only an operator's adopt does this.
func (s *Storage) ReplaceMarker(content []byte) error { return s.putMarker(content) }

// putMarker writes the file whole beside the marker, flushes it, renames it over the marker and flushes the directory, so the root
// holds the old marker or the new one and never half of one.
func (s *Storage) putMarker(content []byte) error {
	if len(content) == 0 || len(content) > markerMax {
		return fmt.Errorf("role: a marker is 1 to %d bytes", markerMax)
	}
	tmp := markerFile + ".tmp"
	f, err := s.dirs.OpenFile(tmp, osCreate, 0o600)
	if err != nil {
		return fmt.Errorf("role: write the root's marker: %w", err)
	}
	_, werr := f.Write(content)
	if err = errors.Join(werr, s.syncFile(f, tmp), f.Close()); err != nil {
		return fmt.Errorf("role: write the root's marker: %w", err)
	}
	if err = s.dirs.Rename(tmp, markerFile); err != nil {
		return fmt.Errorf("role: write the root's marker: %w", err)
	}
	return s.syncPath(".")
}

// Occupied says whether the root holds a repository: a directory of a repository under an Organization. It reads at most
// occupiedScan directories, and a root with more empty ones than that is taken to be occupied, so its cost never depends on the
// number of repositories.
func (s *Storage) Occupied() (bool, error) {
	budget := occupiedScan
	orgs, err := s.readDir("repositories", budget)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, org := range orgs {
		shards, serr := s.readDir("repositories/"+org, budget)
		if serr != nil {
			return false, serr
		}
		for _, shard := range shards {
			if budget--; budget <= 0 {
				return true, nil
			}
			repos, rerr := s.readDir("repositories/"+org+"/"+shard, 1)
			if rerr != nil {
				return false, rerr
			}
			if len(repos) > 0 {
				return true, nil
			}
		}
		if budget--; budget <= 0 {
			return true, nil
		}
	}
	return len(orgs) >= occupiedScan, nil
}
