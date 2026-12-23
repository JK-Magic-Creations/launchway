package role

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// Commit reads one commit: its message, parents, whether it is signed, and the files it changed (against its first parent, or against
// nothing for a first commit), up to the bound of the read. With a path it gives, besides, the patch of that one file, cut at its bound.
func (s *Server) Commit(ctx context.Context, c gitview.Caller, rev, p string) (gitview.Commit, error) {
	p, err := gitview.CleanPath(p)
	if err != nil {
		return gitview.Commit{}, err
	}
	var out gitview.Commit
	err = s.read(ctx, c, func(ctx context.Context, r reader) (err error) {
		out, err = r.commitDetail(ctx, rev, p)
		return err
	})
	return out, err
}

func (r reader) commitDetail(ctx context.Context, rev, p string) (gitview.Commit, error) {
	id, err := r.commit(ctx, rev)
	if err != nil {
		return gitview.Commit{}, err
	}
	raw, err := r.run(ctx, "", "log", "-1", "-z", "--format=%H%x00%P%x00%aI%x00%cI%x00%an%x00%cn%x00%s%x00%B", id, "--")
	if err != nil {
		return gitview.Commit{}, err
	}
	recs, err := splitRecords(raw, logFields+1, false)
	if err != nil || len(recs) != 1 {
		return gitview.Commit{}, gitview.Missing("there is no commit %q", rev)
	}
	entry, err := entryOfFields(recs[0][:logFields])
	if err != nil {
		return gitview.Commit{}, err
	}
	out := gitview.Commit{CommitEntry: entry, Message: strings.TrimRight(recs[0][logFields], "\n")}
	out.Signature = r.signature(ctx, id)
	base := ""
	if len(out.Parents) > 0 {
		base = out.Parents[0]
	}
	out.Files, out.FilesTruncated, err = r.changes(ctx, base, id, "")
	for _, fc := range out.Files {
		out.Additions += fc.Additions
		out.Deletions += fc.Deletions
	}
	if err == nil && p != "" {
		out.Patch, err = r.patch(ctx, base, id, p, out.Files)
	}
	if err == nil {
		err = fits(out, r.lim.MaxAnswer)
	}
	return out, err
}

// signature says whether the commit carries a signature and of what kind, reading its header only. It does not check it.
func (r reader) signature(ctx context.Context, id string) gitview.Signature {
	raw, _, err := r.runCut(ctx, 64<<10, "", "cat-file", "commit", "--end-of-options", id)
	if err != nil {
		return gitview.Signature{}
	}
	head, _, _ := strings.Cut(string(raw), "\n\n")
	_, sig, ok := strings.Cut(head, "\ngpgsig ")
	if !ok {
		return gitview.Signature{}
	}
	kind := "openpgp"
	switch {
	case strings.Contains(sig, "BEGIN SSH SIGNATURE"):
		kind = "ssh"
	case strings.Contains(sig, "BEGIN SIGNED MESSAGE"):
		kind = "x509"
	}
	return gitview.Signature{Present: true, Kind: kind}
}

// changes lists the files that changed from base to head, with their line counts, up to the bound of the read. An empty base is
// nothing, so a first commit lists every file it holds. When path is set only that file is listed (with the path it had, for a rename).
func (r reader) changes(ctx context.Context, base, head, path string) (files []gitview.FileChange, truncated bool, err error) {
	args := func(mode string) []string {
		a := []string{"diff-tree", "-r", "-z", "-M", mode}
		if base == "" {
			a = append(a, "--root", "--no-commit-id", "--end-of-options", head)
		} else {
			a = append(a, "--end-of-options", base, head)
		}
		if path != "" {
			a = append(a, "--", path)
		}
		return a
	}
	stat, cutStat, err := r.runCut(ctx, r.lim.MaxOutput, "", args("--numstat")...)
	if err != nil {
		return nil, false, err
	}
	status, cutStatus, err := r.runCut(ctx, r.lim.MaxOutput, "", args("--raw")...)
	if err != nil {
		return nil, false, err
	}
	files, truncated = mergeChanges(parseNumstat(stat), parseRaw(status), r.lim.MaxFiles)
	return files, truncated || cutStat || cutStatus, nil
}

// atoi is a number of lines Git wrote, or 0 for text that is not one.
func atoi(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

type statLine struct {
	add, del   int
	binary     bool
	path, oldp string
}

// parseNumstat reads `--numstat -z`: "adds\tdels\tpath\0", and for a rename "adds\tdels\t\0old\0new\0".
func parseNumstat(raw []byte) []statLine {
	var out []statLine
	parts := strings.Split(string(raw), "\x00")
	for i := 0; i < len(parts); i++ {
		head := parts[i]
		f := strings.SplitN(head, "\t", 3)
		if len(f) < 3 {
			continue
		}
		line := statLine{path: f[2]}
		if f[0] == "-" {
			line.binary = true
		} else {
			line.add, line.del = atoi(f[0]), atoi(f[1])
		}
		if f[2] == "" && i+2 < len(parts) {
			line.oldp, line.path = parts[i+1], parts[i+2]
			i += 2
		}
		out = append(out, line)
	}
	return out
}

type statusLine struct{ status, path, oldp, change string }

// parseRaw reads `--raw -z`: ":oldmode newmode oldid newid M\0path\0", and for a rename "... R100\0old\0new\0".
func parseRaw(raw []byte) []statusLine {
	var out []statusLine
	parts := strings.Split(string(raw), "\x00")
	for i := 0; i < len(parts); i++ {
		head := strings.Fields(strings.TrimPrefix(parts[i], ":"))
		if len(head) != 5 {
			continue
		}
		code, versions := head[4], strings.Join(head[:4], " ")
		switch code[0] {
		case 'R', 'C':
			if i+2 < len(parts) {
				out = append(out, statusLine{status: code[:1], oldp: parts[i+1], path: parts[i+2], change: changeID(versions, parts[i+1])})
				i += 2
			}
		default:
			if i+1 < len(parts) {
				out = append(out, statusLine{status: code[:1], path: parts[i+1], change: changeID(versions, "")})
				i++
			}
		}
	}
	return out
}

func changeID(versions, oldPath string) string {
	sum := sha256.Sum256([]byte(versions + "\x00" + oldPath))
	return hex.EncodeToString(sum[:])
}

// mergeChanges puts the line counts with the status of each path, in the order Git gave them, and stops at the bound.
func mergeChanges(stat []statLine, status []statusLine, limit int) ([]gitview.FileChange, bool) {
	counts := make(map[string]statLine, len(stat))
	for _, s := range stat {
		counts[s.path] = s
	}
	out := make([]gitview.FileChange, 0, min(len(status), limit))
	for _, st := range status {
		if len(out) >= limit {
			return out, true
		}
		s := counts[st.path]
		out = append(out, gitview.FileChange{Path: st.path, OldPath: st.oldp, Status: st.status, Additions: s.add, Deletions: s.del, Binary: s.binary, ChangeID: st.change})
	}
	return out, false
}

// Tree lists the entries of a directory at a ref, directories first, up to the bound of the read. With WithLast each entry carries the
// newest commit that changed it, found by walking the history of the directory in growing rounds up to a bound of commits and of time;
// an entry not found within it has none, and the answer says so. What is found for a directory at a commit never changes, so it is
// kept by commit and directory in a bounded cache of the server and read again at no cost.
func (s *Server) Tree(ctx context.Context, c gitview.Caller, q gitview.TreeQuery) (gitview.Tree, error) {
	p, err := gitview.CleanPath(q.Path)
	if err != nil {
		return gitview.Tree{}, err
	}
	var out gitview.Tree
	err = s.read(ctx, c, func(ctx context.Context, r reader) error {
		commit, cerr := r.commit(ctx, q.Rev)
		if cerr != nil {
			return cerr
		}
		out, err = r.tree(ctx, commit, p)
		if err != nil {
			return err
		}
		if !q.WithLast || len(out.Entries) == 0 {
			return fits(out, r.lim.MaxAnswer)
		}
		r.addLast(ctx, &out, commit, p)
		if fits(out, r.lim.MaxAnswer) != nil {
			// The last commits make the answer too large: give the directory without them, and say they were left out.
			for i := range out.Entries {
				out.Entries[i].Last = nil
			}
			out.LastBounded = true
		}
		return fits(out, r.lim.MaxAnswer)
	})
	return out, err
}

func (r reader) tree(ctx context.Context, commit, p string) (gitview.Tree, error) {
	spec := commit + "^{tree}"
	if p != "" {
		spec = commit + ":" + p
	}
	kind, err := r.run(ctx, "", "cat-file", "-t", "--end-of-options", spec)
	if err != nil {
		return gitview.Tree{}, gitview.NoPath(p)
	}
	if strings.TrimSpace(string(kind)) != "tree" {
		return gitview.Tree{}, gitview.Invalid("%q is a file, not a directory", p)
	}
	id, err := r.run(ctx, "", "rev-parse", "--verify", "--end-of-options", spec)
	if err != nil {
		return gitview.Tree{}, err
	}
	raw, cut, err := r.runCut(ctx, r.lim.MaxOutput, "", "ls-tree", "-z", "-l", "--end-of-options", strings.TrimSpace(string(id)))
	if err != nil {
		return gitview.Tree{}, err
	}
	entries, over := parseTree(raw, p, r.lim.MaxTreeEntries)
	return gitview.Tree{Commit: commit, Path: p, ID: strings.TrimSpace(string(id)), Entries: entries, Truncated: cut || over}, nil
}

// parseTree reads `ls-tree -z -l`: "mode type id size\tname\0".
func parseTree(raw []byte, dir string, limit int) ([]gitview.TreeEntry, bool) {
	out := []gitview.TreeEntry{}
	for _, rec := range strings.Split(string(raw), "\x00") {
		meta, name, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) < 4 {
			continue
		}
		if len(out) >= limit {
			return sortTree(out), true
		}
		e := gitview.TreeEntry{Name: name, Path: name, Mode: f[0], ID: f[2]}
		if dir != "" {
			e.Path = dir + "/" + name
		}
		switch {
		case f[1] == "tree":
			e.Kind = "dir"
		case f[1] == "commit":
			e.Kind = "submodule"
		case f[0] == "120000":
			e.Kind = "symlink"
		default:
			e.Kind = "file"
		}
		if n, err := strconv.ParseInt(f[3], 10, 64); err == nil && e.Kind != "dir" {
			e.Size = n
		}
		out = append(out, e)
	}
	return sortTree(out), false
}

// sortTree puts directories first, then each kind by name.
func sortTree(es []gitview.TreeEntry) []gitview.TreeEntry {
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i].Kind == "dir", es[j].Kind == "dir"
		if a != b {
			return a
		}
		return es[i].Name < es[j].Name
	})
	return es
}

// lastKey names what the last-commit cache holds: for a directory at a commit of a repository.
type lastKey struct {
	repo        string
	commit, dir string
}

type lastVal struct {
	found   map[string]gitview.CommitSummary
	bounded bool
}

// size is what the value holds, counted in the bytes of its text and a fixed share for each entry.
func (v lastVal) size() int64 {
	n := int64(64)
	for name, c := range v.found {
		n += int64(len(name)+len(c.ID)+len(c.Subject)+len(c.Author)) + 96
	}
	return n
}

// lastCache is the cache of the last commit of the entries of a directory, bounded in entries and in bytes (the oldest goes first), and
// the short memory of which commit ids a ref reaches.
type lastCache struct {
	mu      sync.Mutex
	m       map[lastKey]lastVal
	order   []lastKey
	bytes   int64
	reached map[lastKey]time.Time
	rorder  []lastKey
}

const (
	lastCacheSize    = 512
	lastCacheBytes   = 8 << 20
	reachedCacheSize = 4096
	reachedFor       = time.Minute
)

func newLastCache() *lastCache {
	return &lastCache{m: map[lastKey]lastVal{}, reached: map[lastKey]time.Time{}}
}

func (c *lastCache) get(k lastKey) (lastVal, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[k]
	return v, ok
}

func (c *lastCache) put(k lastKey, v lastVal) {
	size := v.size()
	if size > lastCacheBytes/4 {
		return // one directory never takes a quarter of the cache
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.m[k]; ok {
		c.bytes -= old.size()
	} else {
		c.order = append(c.order, k)
	}
	c.m[k] = v
	c.bytes += size
	for len(c.order) > 0 && (len(c.order) > lastCacheSize || c.bytes > lastCacheBytes) {
		old := c.order[0]
		c.order = c.order[1:]
		c.bytes -= c.m[old].size()
		delete(c.m, old)
	}
}

// forgetRepo drops what is known of a repository: the commits found reached by a ref and the last commits of its directories. A push
// can move or remove any ref, so what a ref reached a moment ago may be reached no longer, and a commit scrubbed out of every ref must not
// stay readable by its id for the minute the answer was kept.
func (c *lastCache) forgetRepo(repo string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rorder = slices.DeleteFunc(c.rorder, func(k lastKey) bool { return k.repo == repo })
	for k := range c.reached {
		if k.repo == repo {
			delete(c.reached, k)
		}
	}
	c.order = slices.DeleteFunc(c.order, func(k lastKey) bool {
		if k.repo != repo {
			return false
		}
		c.bytes -= c.m[k].size()
		delete(c.m, k)
		return true
	})
}

// reachedAt says a commit was found reached by a ref within the last reachedFor.
func (c *lastCache) reachedAt(k lastKey, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	at, ok := c.reached[k]
	return ok && now.Sub(at) < reachedFor
}

func (c *lastCache) reachedPut(k lastKey, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.reached[k]; !ok {
		c.rorder = append(c.rorder, k)
		if len(c.rorder) > reachedCacheSize {
			delete(c.reached, c.rorder[0])
			c.rorder = c.rorder[1:]
		}
	}
	c.reached[k] = now
}

// lastRounds are the sizes of the rounds of the walk that finds the last commits, each a Git process.
func lastRounds() []int { return []int{50, 200, 750, 3000} }

// addLast sets the last commit of each entry, from the cache or by walking the directory's history within the bounds.
func (r reader) addLast(ctx context.Context, t *gitview.Tree, commit, dir string) {
	key := lastKey{repo: r.org.String() + "/" + r.repo.String(), commit: commit, dir: dir}
	v, ok := r.s.lasts.get(key)
	if !ok {
		names := make([]string, len(t.Entries))
		for i, e := range t.Entries {
			names[i] = e.Name
		}
		found, bounded, complete := r.lastCommits(ctx, commit, dir, names)
		v = lastVal{found: found, bounded: bounded}
		if complete {
			r.s.lasts.put(key, v)
		}
	}
	for i := range t.Entries {
		if c, ok := v.found[t.Entries[i].Name]; ok {
			c := c
			t.Entries[i].Last = &c
		}
	}
	t.LastBounded = v.bounded
}

// lastCommits finds, for each name in dir, the newest commit (merges aside) that changed it or something under it. bounded is true when
// some names were not found at the bounds; complete says the walk was not cut by the caller's context, so its answer may be kept.
func (r reader) lastCommits(ctx context.Context, commit, dir string, names []string) (found map[string]gitview.CommitSummary, bounded, complete bool) {
	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[n] = true
	}
	found = map[string]gitview.CommitSummary{}
	ctx, cancel := context.WithTimeout(ctx, r.lim.LastBudget)
	defer cancel()
	skip, seen := 0, 0
	pathspec := dir
	if pathspec == "" {
		pathspec = "."
	}
	for _, round := range lastRounds() {
		if seen >= r.lim.LastWalk || len(found) == len(want) {
			break
		}
		n := min(round, r.lim.LastWalk-seen)
		raw, err := r.run(ctx, "", "log", "-z", "--no-merges", "--no-renames", "--raw", "-n", strconv.Itoa(n), "--skip="+strconv.Itoa(skip),
			"--format=%H%x00%an%x00%aI%x00%s", commit, "--", pathspec)
		if err != nil {
			return found, len(found) < len(want), ctx.Err() == nil
		}
		count, cerr := collectLast(string(raw), dir, want, found)
		if cerr != nil {
			return found, len(found) < len(want), false
		}
		seen += count
		skip += n
		if count < n {
			return found, false, true // the history ended
		}
	}
	return found, len(found) < len(want), true
}

// rawMeta is the head of an entry of `git log --raw -z`: ":mode mode id id status", which a commit's id never looks like.
var rawMeta = regexp.MustCompile(`^\n?:[0-7]{6} [0-7]{6} [0-9a-f]+ [0-9a-f]+ [A-Z][0-9]*$`)

// collectLast reads one round of the walk and records, for each wanted name not yet found, the commit that changed it. The output is
// read by position: a commit is four fields (id, author, time, subject) and then, for each file it changed, a head and one path, so
// nothing a subject, a name or a path holds can end a record or start another. It says how many commits it read.
func collectLast(raw, dir string, want map[string]bool, found map[string]gitview.CommitSummary) (int, error) {
	toks := strings.Split(raw, "\x00")
	count := 0
	var cs gitview.CommitSummary
	for i := 0; i < len(toks); {
		tok := toks[i]
		switch {
		case tok == "":
			i++
		case rawMeta.MatchString(tok):
			if i+1 >= len(toks) {
				return count, nil // cut inside an entry
			}
			noteLast(cs, toks[i+1], dir, want, found)
			i += 2
		default:
			if i+3 >= len(toks) {
				return count, nil // cut inside a header
			}
			if gitview.CheckCommitID(tok) != nil {
				return count, errRecord
			}
			cs = gitview.CommitSummary{ID: tok, Author: clip(toks[i+1]), AuthoredAt: parseTime(toks[i+2]), Subject: clip(toks[i+3])}
			count++
			i += 4
		}
	}
	return count, nil
}

// noteLast records the commit for the first name of a path that is wanted and not yet found.
func noteLast(cs gitview.CommitSummary, name, dir string, want map[string]bool, found map[string]gitview.CommitSummary) {
	if dir != "" {
		name = strings.TrimPrefix(name, dir+"/")
	}
	first, _, _ := strings.Cut(name, "/")
	if _, done := found[first]; want[first] && !done {
		found[strings.Clone(first)] = cs
	}
}

// Blob reads a file at a ref: the text of a text file up to the bound of the read, the bytes (as base64) of a binary file up to the
// same bound, and for a larger file the size and the first part of the text, with truncated set. A symbolic link gives its target, and a
// submodule its commit id.
func (s *Server) Blob(ctx context.Context, c gitview.Caller, rev, p string) (gitview.Blob, error) {
	p, err := gitview.CleanPath(p)
	if err != nil || p == "" {
		return gitview.Blob{}, gitview.Invalid("a file is read by the path of the file")
	}
	var out gitview.Blob
	err = s.read(ctx, c, func(ctx context.Context, r reader) error {
		commit, cerr := r.commit(ctx, rev)
		if cerr != nil {
			return cerr
		}
		if out, err = r.blob(ctx, commit, p); err != nil {
			return err
		}
		return fits(out, r.lim.MaxAnswer)
	})
	return out, err
}

// Raw reads the bytes of one file as the repository holds them, up to the bound of a download. A symbolic link's bytes are the path
// it names.
func (s *Server) Raw(ctx context.Context, c gitview.Caller, rev, p string) ([]byte, error) {
	p, err := gitview.CleanPath(p)
	if err != nil || p == "" {
		return nil, gitview.Invalid("a file is read by the path of the file")
	}
	var out []byte
	err = s.read(ctx, c, func(ctx context.Context, r reader) error {
		commit, cerr := r.commit(ctx, rev)
		if cerr != nil {
			return cerr
		}
		_, kind, id, size, cerr := r.entryOf(ctx, commit, p)
		if cerr != nil {
			return cerr
		}
		if kind != "blob" {
			return gitview.Invalid("%q is not a file", p)
		}
		if size > r.lim.MaxRaw {
			return gitview.ErrTooLarge
		}
		var cut bool
		out, cut, err = r.runCut(ctx, r.lim.MaxRaw, "", "cat-file", "blob", "--end-of-options", id)
		if err == nil && cut {
			err = gitview.ErrTooLarge
		}
		return err
	})
	return out, err
}

// entryOf reads the one tree entry at a path of a commit: its mode, type, id and size.
func (r reader) entryOf(ctx context.Context, commit, p string) (mode, kind, id string, size int64, err error) {
	raw, err := r.run(ctx, "", "ls-tree", "-z", "-l", "--end-of-options", commit, "--", p)
	if err != nil {
		return "", "", "", 0, err
	}
	for _, rec := range strings.Split(string(raw), "\x00") {
		meta, name, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if ok && len(f) >= 4 && name == p {
			n, perr := strconv.ParseInt(f[3], 10, 64)
			if perr != nil {
				n = 0
			}
			return f[0], f[1], f[2], n, nil
		}
	}
	return "", "", "", 0, gitview.NoPath(p)
}

func (r reader) blob(ctx context.Context, commit, p string) (gitview.Blob, error) {
	mode, kind, id, size, err := r.entryOf(ctx, commit, p)
	if err != nil {
		return gitview.Blob{}, err
	}
	out := gitview.Blob{Commit: commit, Path: p, ID: id, Mode: mode, Size: size, Kind: "file"}
	switch {
	case kind == "tree":
		return gitview.Blob{}, gitview.Invalid("%q is a directory, not a file", p)
	case kind == "commit":
		out.Kind, out.Size = "submodule", 0
		return out, nil
	case mode == "120000":
		out.Kind = "symlink"
	}
	raw, _, err := r.runCut(ctx, r.lim.MaxBlob, "", "cat-file", "blob", "--end-of-options", id)
	if err != nil {
		return gitview.Blob{}, err
	}
	out.Truncated = size > int64(len(raw))
	out.Binary = bytes.IndexByte(raw[:min(len(raw), 8000)], 0) >= 0
	switch {
	case out.Binary && out.Truncated:
		// A binary file over the bound has no content: a cut of it is no use, and it is not the file.
	case out.Binary || !utf8.Valid(trimToRune(raw, out.Truncated)):
		out.Binary, out.Encoding, out.Content = true, "base64", base64.StdEncoding.EncodeToString(raw)
		if out.Truncated {
			out.Encoding, out.Content = "", ""
		}
	default:
		out.Encoding, out.Content = "utf8", string(trimToRune(raw, out.Truncated))
	}
	return out, nil
}

// trimToRune drops the end of a cut text that stops inside a character.
func trimToRune(b []byte, cut bool) []byte {
	if !cut {
		return b
	}
	for i := 0; i < 4 && len(b) > 0 && !utf8.Valid(b); i++ {
		b = b[:len(b)-1]
	}
	return b
}
